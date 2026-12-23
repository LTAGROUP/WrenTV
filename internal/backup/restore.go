package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// A restore is staged while the server runs and applied at the next start,
// before the database is opened. What it replaces is kept, for undoing.
const (
	pendingDir = "restore-pending"
	beforeDir  = "before-restore"
	readyFile  = "ready" // the staged files are complete
	movedFile  = "moved" // the old files are out of the way
)

// The files a restore replaces: the write-ahead log belongs to the database.
var replaced = []string{dbName, dbName + "-wal", dbName + "-shm", configName}

// Status says what a restore is waiting to do and whether one can be undone.
type Status struct {
	Pending bool `json:"pending"`
	CanUndo bool `json:"canUndo"`
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s *Service) Status() Status {
	return Status{Pending: exists(filepath.Join(s.DataDir, pendingDir, readyFile)), CanUndo: exists(filepath.Join(s.DataDir, beforeDir, dbName))}
}

// Stage checks a backup and sets it up to replace the current database and
// settings at the next start.
func (s *Service) Stage(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, err := s.Path(name)
	if err != nil {
		return err
	}
	dir := filepath.Join(s.DataDir, pendingDir)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := s.fits(path, s.DataDir); err != nil {
		return err
	}
	_, err = extract(ctx, path, dir)
	if err == nil {
		err = tryOpen(dir)
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	_ = os.Remove(filepath.Join(dir, manifestName))
	return os.WriteFile(filepath.Join(dir, readyFile), nil, 0o600)
}

// Undo stages what the last restore replaced.
func (s *Service) Undo(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := filepath.Join(s.DataDir, beforeDir)
	if !exists(filepath.Join(before, dbName)) {
		return errors.New("there is no restore to undo")
	}
	dir := filepath.Join(s.DataDir, pendingDir)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// VACUUM INTO takes in whatever is still in the write-ahead log.
	q, err := sql.Open("sqlite", "file:"+filepath.Join(before, dbName))
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `VACUUM INTO ?`, filepath.Join(dir, dbName))
	q.Close()
	if err == nil {
		err = checkDB(ctx, filepath.Join(dir, dbName))
	}
	if err == nil {
		if src := filepath.Join(before, configName); exists(src) {
			err = copyFile(src, filepath.Join(dir, configName))
		}
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("the files from before the restore can't be used: %w", err)
	}
	return os.WriteFile(filepath.Join(dir, readyFile), nil, 0o600)
}

// Cancel drops a staged restore.
func (s *Service) Cancel() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return os.RemoveAll(filepath.Join(s.DataDir, pendingDir))
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// ApplyPending swaps in a staged restore. It runs before the database is
// opened and the settings are read, and picks up where it left off if the
// server stopped partway. It reports whether anything was restored.
func ApplyPending(dataDir string) (bool, error) {
	dir := filepath.Join(dataDir, pendingDir)
	if !exists(filepath.Join(dir, readyFile)) {
		return false, os.RemoveAll(dir) // nothing, or a staging that never finished
	}
	before, next := filepath.Join(dataDir, beforeDir), filepath.Join(dataDir, beforeDir+".new")
	// Stopped between moving the old files aside and noting it: they are
	// already in before, which must not be cleared a second time.
	moved := exists(filepath.Join(before, dbName)) && !exists(next) && !exists(filepath.Join(dataDir, dbName))
	if !exists(filepath.Join(dir, movedFile)) && moved {
		if err := os.WriteFile(filepath.Join(dir, movedFile), nil, 0o600); err != nil {
			return false, err
		}
	} else if !exists(filepath.Join(dir, movedFile)) {
		if err := os.MkdirAll(next, 0o700); err != nil {
			return false, err
		}
		for _, f := range replaced {
			// The settings stay when the backup brings none.
			if f == configName && !exists(filepath.Join(dir, configName)) {
				continue
			}
			if err := os.Rename(filepath.Join(dataDir, f), filepath.Join(next, f)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return false, fmt.Errorf("moving the current %s aside: %w", f, err)
			}
		}
		if err := os.RemoveAll(before); err != nil {
			return false, err
		}
		if err := os.Rename(next, before); err != nil {
			return false, err
		}
		if err := os.WriteFile(filepath.Join(dir, movedFile), nil, 0o600); err != nil {
			return false, err
		}
	} else if exists(next) {
		return false, errors.New("a restore is half done: look in " + next)
	}
	if err := keepListen(filepath.Join(before, configName), filepath.Join(dir, configName)); err != nil {
		return false, err
	}
	for _, f := range []string{dbName, configName} {
		if err := os.Rename(filepath.Join(dir, f), filepath.Join(dataDir, f)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("putting the restored %s in place: %w", f, err)
		}
	}
	return true, os.RemoveAll(dir)
}

// tryOpen opens a copy of the staged database the way the next start will,
// upgrades included: one that fails there would leave no server to undo it.
func tryOpen(dir string) error {
	try := filepath.Join(dir, "try")
	defer os.RemoveAll(try)
	if err := os.MkdirAll(try, 0o700); err != nil {
		return err
	}
	if err := copyFile(filepath.Join(dir, dbName), filepath.Join(try, dbName)); err != nil {
		return err
	}
	d, err := db.Open(try)
	if err != nil {
		return fmt.Errorf("the database in the backup can't be used: %w", err)
	}
	return d.Close()
}

// keepListen gives the settings being restored the address this machine
// listens on. One from another machine could stop the server from starting.
func keepListen(current, restored string) error {
	read := func(path string) (doc yaml.Node, value *yaml.Node, ok bool) {
		b, err := os.ReadFile(path)
		if err != nil || yaml.Unmarshal(b, &doc) != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
			return doc, nil, false
		}
		m := doc.Content[0].Content
		for i := 0; i+1 < len(m); i += 2 {
			if m[i].Value == "listen" {
				return doc, m[i+1], true
			}
		}
		return doc, nil, true
	}
	_, now, ok := read(current)
	doc, then, ok2 := read(restored)
	if !ok || !ok2 || now == nil || (then != nil && then.Value == now.Value) {
		return nil
	}
	if then != nil {
		*then = *now
	} else {
		m := doc.Content[0]
		m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "listen"}, now)
	}
	b, err := yaml.Marshal(&doc)
	if err != nil {
		return err
	}
	return os.WriteFile(restored, b, 0o600)
}
