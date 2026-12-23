// Package backup copies the database and settings into dated zip files,
// checks each one, and puts one back when asked.
package backup

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/ops"
)

// The only files a backup holds. Anything else in an uploaded zip is refused.
const (
	dbName       = "wrentv.db"
	configName   = "wrentv.yaml"
	manifestName = "manifest.json"
)

// Upper sizes, so a crafted zip can't fill the disk.
const (
	MaxUpload  = 4 << 30
	maxDB      = 16 << 30
	maxConfig  = 4 << 20
	maxEntries = 8
)

var (
	nameRe = regexp.MustCompile(`^wrentv-backup-\d{8}-\d{6}(-\d+)?(-upload)?\.zip$`)

	ErrNotFound = errors.New("no such backup")
	ErrNoRoom   = errors.New("not enough free disk space for a backup")
)

// Info is one saved backup.
type Info struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	At       int64  `json:"at"`
	Version  string `json:"version,omitempty"`
	Uploaded bool   `json:"uploaded,omitempty"`
}

type manifest struct {
	Version string `json:"version"`
	Created int64  `json:"created"`
	Schema  int    `json:"schema"`
}

// Service makes and restores backups.
type Service struct {
	DataDir string
	Version string
	DB      *db.DB
	Cfg     func() config.BackupConfig
	// Room reports whether size more bytes fit under dir. Nil always fits.
	Room   func(dir string, size int64) bool
	Events *ops.Log

	mu  sync.Mutex // one create, restore or delete at a time
	now func() time.Time
}

func (s *Service) time() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// Dir is where backups are kept.
func (s *Service) Dir() string {
	if d := s.Cfg().Dir; d != "" {
		return d
	}
	return filepath.Join(s.DataDir, "backups")
}

func (s *Service) newName(suffix string) string {
	base := "wrentv-backup-" + s.time().Format("20060102-150405")
	name := base + suffix + ".zip"
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(s.Dir(), name)); errors.Is(err, fs.ErrNotExist) {
			return name
		}
		name = fmt.Sprintf("%s-%d%s.zip", base, i, suffix)
	}
}

// Create writes a backup, checks it, and drops those beyond the number to
// keep. A failure is recorded as a problem.
func (s *Service) Create(ctx context.Context) (Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := s.create(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.Events.Record(ops.Event{Level: ops.Error, Area: ops.Backup, Kind: ops.BackupFailed, Message: "The backup failed: " + err.Error(),
				Fix: "Check the free space and permissions of the backup folder, then run it again.", Link: "/maintenance"})
		}
		return Info{}, err
	}
	s.Events.Record(ops.Event{Area: ops.Backup, Kind: ops.BackupDone, Resolves: ops.BackupFailed, Message: "Backup saved: " + info.Name})
	s.prune()
	return info, nil
}

func (s *Service) create(ctx context.Context) (Info, error) {
	dir := s.Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Info{}, fmt.Errorf("can't make the backup folder: %w", err)
	}
	var size int64
	for _, f := range []string{dbName, dbName + "-wal"} {
		if st, err := os.Stat(filepath.Join(s.DataDir, f)); err == nil {
			size += st.Size()
		}
	}
	// The copy and the zip exist side by side for a moment.
	if s.Room != nil && !s.Room(dir, 2*size) {
		return Info{}, ErrNoRoom
	}
	work, err := os.MkdirTemp(dir, ".work-")
	if err != nil {
		return Info{}, err
	}
	defer os.RemoveAll(work)
	copyPath := filepath.Join(work, dbName)
	if _, err := s.DB.ExecContext(ctx, `VACUUM INTO ?`, copyPath); err != nil {
		return Info{}, fmt.Errorf("copying the database: %w", err)
	}
	m, _ := json.Marshal(manifest{Version: s.Version, Created: s.time().Unix(), Schema: db.SchemaVersion()})
	tmp := filepath.Join(work, "backup.zip")
	files := []entry{{dbName, copyPath}, {configName, filepath.Join(s.DataDir, configName)}}
	if err := writeZip(tmp, m, files); err != nil {
		return Info{}, fmt.Errorf("writing the backup: %w", err)
	}
	// Read it back: a backup that can't be opened is worse than none.
	check := filepath.Join(work, "check")
	if _, err := extract(ctx, tmp, check); err != nil {
		return Info{}, fmt.Errorf("the new backup didn't pass its check: %w", err)
	}
	name := s.newName("")
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		return Info{}, err
	}
	return s.info(name)
}

type entry struct{ name, path string }

func writeZip(dst string, manifest []byte, files []entry) (err error) {
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}()
	z := zip.NewWriter(f)
	w, err := z.Create(manifestName)
	if err != nil {
		return err
	}
	if _, err := w.Write(manifest); err != nil {
		return err
	}
	for _, e := range files {
		src, err := os.Open(e.path)
		if errors.Is(err, fs.ErrNotExist) && e.name == configName {
			continue
		} else if err != nil {
			return err
		}
		w, err := z.Create(e.name)
		if err == nil {
			_, err = io.Copy(w, src)
		}
		src.Close()
		if err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	return f.Sync()
}

// extract unpacks a backup into dir after checking that it holds only the
// known files and that the database in it is sound.
func extract(ctx context.Context, path, dir string) (manifest, error) {
	var m manifest
	z, err := zip.OpenReader(path)
	if err != nil {
		return m, errors.New("that file isn't a backup (not a readable zip)")
	}
	defer z.Close()
	if len(z.File) > maxEntries {
		return m, errors.New("that file isn't a Wren TV backup")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return m, err
	}
	seen := map[string]bool{}
	limits := map[string]int64{dbName: maxDB, configName: maxConfig, manifestName: 64 << 10}
	for _, f := range z.File {
		limit, known := limits[f.Name]
		if !known || seen[f.Name] || !f.Mode().IsRegular() {
			return m, fmt.Errorf("that file isn't a Wren TV backup (unexpected entry %q)", f.Name)
		}
		seen[f.Name] = true
		if f.UncompressedSize64 > uint64(limit) {
			return m, errors.New("a file in the backup is too large")
		}
		// No more than it says it holds, which is what there was room for.
		if err := unzip(f, filepath.Join(dir, f.Name), int64(f.UncompressedSize64)); err != nil {
			return m, err
		}
	}
	if !seen[dbName] || !seen[manifestName] {
		return m, errors.New("that file isn't a Wren TV backup (something is missing)")
	}
	b, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil || json.Unmarshal(b, &m) != nil {
		return m, errors.New("the backup's description can't be read")
	}
	if seen[configName] {
		var c config.Config
		b, err := os.ReadFile(filepath.Join(dir, configName))
		if err != nil || yaml.Unmarshal(b, &c) != nil {
			return m, errors.New("the settings file in the backup can't be read")
		}
	}
	return m, checkDB(ctx, filepath.Join(dir, dbName))
}

// fits refuses a backup whose contents, twice over (it's checked as a copy),
// wouldn't leave room on dir's disk.
func (s *Service) fits(path, dir string) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return errors.New("that file isn't a backup (not a readable zip)")
	}
	defer z.Close()
	var size uint64
	for _, f := range z.File {
		if f.UncompressedSize64 > maxDB {
			return errors.New("a file in the backup is too large")
		}
		size += f.UncompressedSize64
	}
	if s.Room != nil && !s.Room(dir, int64(min(size, maxDB*4))*2) {
		return ErrNoRoom
	}
	return nil
}

func unzip(f *zip.File, dst string, limit int64) error {
	r, err := f.Open()
	if err != nil {
		return errors.New("the backup is damaged")
	}
	defer r.Close()
	w, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(w, io.LimitReader(r, limit+1))
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		return fmt.Errorf("the backup is damaged: %w", err)
	case n > limit:
		return errors.New("a file in the backup is too large")
	}
	return nil
}

// checkDB opens a copy without changing it and looks for damage.
func checkDB(ctx context.Context, path string) error {
	q, err := sql.Open("sqlite", "file:"+path+"?mode=ro&immutable=1")
	if err != nil {
		return err
	}
	defer q.Close()
	var result string
	if err := q.QueryRowContext(ctx, `PRAGMA quick_check(1)`).Scan(&result); err != nil || result != "ok" {
		return errors.New("the database in the backup is damaged")
	}
	var v int
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(MAX(v),0) FROM schema_version`).Scan(&v); err != nil || v == 0 {
		return errors.New("the database in the backup isn't a Wren TV database")
	}
	if v > db.SchemaVersion() {
		return errors.New("the backup was made by a newer version of Wren TV: update the server first")
	}
	return nil
}

func (s *Service) info(name string) (Info, error) {
	st, err := os.Stat(filepath.Join(s.Dir(), name))
	if err != nil {
		return Info{}, ErrNotFound
	}
	i := Info{Name: name, Size: st.Size(), At: st.ModTime().Unix(), Uploaded: strings.HasSuffix(name, "-upload.zip")}
	if z, err := zip.OpenReader(filepath.Join(s.Dir(), name)); err == nil {
		defer z.Close()
		if f, err := z.Open(manifestName); err == nil {
			var m manifest
			if json.NewDecoder(io.LimitReader(f, 64<<10)).Decode(&m) == nil {
				i.Version = m.Version
				if m.Created > 0 {
					i.At = m.Created
				}
			}
			f.Close()
		}
	}
	return i, nil
}

// List is every backup, the newest first.
func (s *Service) List() ([]Info, error) {
	entries, err := os.ReadDir(s.Dir())
	if errors.Is(err, fs.ErrNotExist) {
		return []Info{}, nil
	} else if err != nil {
		return nil, err
	}
	out := []Info{}
	for _, e := range entries {
		if e.IsDir() || !nameRe.MatchString(e.Name()) {
			continue
		}
		if i, err := s.info(e.Name()); err == nil {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b Info) int {
		if a.At != b.At {
			return int(b.At - a.At)
		}
		return strings.Compare(b.Name, a.Name)
	})
	return out, nil
}

// Last is when the server last made a backup of its own.
func (s *Service) Last() (time.Time, bool) {
	all, err := s.List()
	if err != nil {
		return time.Time{}, false
	}
	for _, i := range all {
		if !i.Uploaded {
			return time.Unix(i.At, 0), true
		}
	}
	return time.Time{}, false
}

// prune drops the oldest of the server's own backups beyond the number to
// keep. Uploaded ones are the owner's to delete.
func (s *Service) prune() {
	keep := max(s.Cfg().Keep, 1)
	all, err := s.List()
	if err != nil {
		return
	}
	n := 0
	for _, i := range all {
		if i.Uploaded {
			continue
		}
		if n++; n > keep {
			if err := os.Remove(filepath.Join(s.Dir(), i.Name)); err != nil {
				slog.Warn("couldn't remove an old backup", "err", err)
			}
		}
	}
}

// Path is where a named backup is, for downloading it.
func (s *Service) Path(name string) (string, error) {
	if !nameRe.MatchString(name) {
		return "", ErrNotFound
	}
	p := filepath.Join(s.Dir(), name)
	if st, err := os.Lstat(p); err != nil || !st.Mode().IsRegular() {
		return "", ErrNotFound
	}
	return p, nil
}

func (s *Service) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.Path(name)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// Upload saves a backup sent by the owner, once it has passed the same
// checks as one made here.
func (s *Service) Upload(ctx context.Context, r io.Reader) (Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := s.Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Info{}, err
	}
	work, err := os.MkdirTemp(dir, ".work-")
	if err != nil {
		return Info{}, err
	}
	defer os.RemoveAll(work)
	tmp := filepath.Join(work, "upload.zip")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return Info{}, err
	}
	n, err := io.Copy(f, io.LimitReader(r, MaxUpload+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		return Info{}, fmt.Errorf("the upload didn't finish: %w", err)
	case n > MaxUpload:
		return Info{}, errors.New("that file is too large to be a backup")
	}
	if err := s.fits(tmp, dir); err != nil {
		return Info{}, err
	}
	if _, err := extract(ctx, tmp, filepath.Join(work, "check")); err != nil {
		return Info{}, err
	}
	name := s.newName("-upload")
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		return Info{}, err
	}
	return s.info(name)
}
