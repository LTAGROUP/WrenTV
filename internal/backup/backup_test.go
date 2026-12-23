package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
)

func setup(t *testing.T) (*Service, string) {
	dir := t.TempDir()
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if err := os.WriteFile(filepath.Join(dir, configName), []byte("server_name: first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	s := &Service{DataDir: dir, DB: d, Version: "1.0", Cfg: func() config.BackupConfig { return config.BackupConfig{Keep: 2} },
		now: func() time.Time { clock = clock.Add(time.Second); return clock }}
	return s, dir
}

func userCount(t *testing.T, dir string) int {
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	n, err := d.CountUsers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func settings(dir string) string {
	b, _ := os.ReadFile(filepath.Join(dir, configName))
	return string(b)
}

func TestRestoreRoundTripAndUndo(t *testing.T) {
	ctx := context.Background()
	s, dir := setup(t)
	info, err := s.Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(s.Dir(), info.Name))
	if err != nil || st.Mode().Perm() != 0o600 || info.Version != "1.0" {
		t.Fatal(st.Mode(), info, err)
	}
	// Change both after the backup.
	if err := s.DB.CreateUser(ctx, &db.User{Username: "later"}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, configName), []byte("server_name: second\n"), 0o600)
	if err := s.Stage(ctx, info.Name); err != nil {
		t.Fatal(err)
	}
	if !s.Status().Pending {
		t.Fatal("not pending")
	}
	s.DB.Close()
	applied, err := ApplyPending(dir)
	if err != nil || !applied {
		t.Fatal(applied, err)
	}
	if userCount(t, dir) != 0 || settings(dir) != "server_name: first\n" {
		t.Fatal("not restored")
	}
	if applied, err := ApplyPending(dir); applied || err != nil {
		t.Fatal("applied twice", err)
	}
	if !s.Status().CanUndo {
		t.Fatal("no undo")
	}
	if err := s.Undo(ctx); err != nil {
		t.Fatal(err)
	}
	if applied, err := ApplyPending(dir); err != nil || !applied {
		t.Fatal(applied, err)
	}
	if userCount(t, dir) != 1 || settings(dir) != "server_name: second\n" {
		t.Fatal("not undone")
	}
}

func makeZip(t *testing.T, files map[string]string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, body := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	z.Close()
	return b.Bytes()
}

func TestUploadRefusesBadFiles(t *testing.T) {
	s, dir := setup(t)
	for name, data := range map[string][]byte{
		"not a zip":   []byte("hello"),
		"zip slip":    makeZip(t, map[string]string{"../evil": "x", dbName: "x", manifestName: "{}"}),
		"absolute":    makeZip(t, map[string]string{"/tmp/evil": "x"}),
		"extra file":  makeZip(t, map[string]string{dbName: "x", manifestName: "{}", "run.sh": "x"}),
		"bad db":      makeZip(t, map[string]string{dbName: "not a database", manifestName: "{}"}),
		"no manifest": makeZip(t, map[string]string{dbName: "x"}),
	} {
		if _, err := s.Upload(context.Background(), bytes.NewReader(data)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "evil")); err == nil {
		t.Fatal("a file escaped")
	}
	if all, _ := s.List(); len(all) != 0 {
		t.Fatal(all)
	}
	if left, _ := os.ReadDir(s.Dir()); len(left) != 0 {
		t.Fatal("work files left behind", left)
	}
}

func TestUploadKeepAndNames(t *testing.T) {
	ctx := context.Background()
	s, _ := setup(t)
	first, err := s.Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(s.Dir(), first.Name))
	up, err := s.Upload(ctx, bytes.NewReader(data))
	if err != nil || !up.Uploaded {
		t.Fatal(up, err)
	}
	for range 3 {
		if _, err := s.Create(ctx); err != nil {
			t.Fatal(err)
		}
	}
	all, _ := s.List()
	own := 0
	for _, i := range all {
		if !i.Uploaded {
			own++
		}
	}
	if own != 2 || len(all) != 3 {
		t.Fatalf("%+v", all)
	}
	for _, bad := range []string{"../wrentv.db", "wrentv.db", "", first.Name} {
		if _, err := s.Path(bad); err == nil {
			t.Errorf("Path(%q) found something", bad)
		}
	}
	if _, ok := s.Last(); !ok {
		t.Fatal("no last")
	}
	if err := s.Delete(up.Name); err != nil {
		t.Fatal(err)
	}
}

func TestNoRoomIsRefused(t *testing.T) {
	s, _ := setup(t)
	s.Room = func(string, int64) bool { return false }
	if _, err := s.Create(context.Background()); err != ErrNoRoom {
		t.Fatal(err)
	}
}

// Stopping between moving the old files aside and noting it must not cost
// the only copy of them.
func TestInterruptedRestoreKeepsTheOldDatabase(t *testing.T) {
	ctx := context.Background()
	s, dir := setup(t)
	info, err := s.Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DB.CreateUser(ctx, &db.User{Username: "later"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Stage(ctx, info.Name); err != nil {
		t.Fatal(err)
	}
	s.DB.Close()
	// As the server leaves things when it dies right there.
	before := filepath.Join(dir, beforeDir)
	if err := os.MkdirAll(before, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range replaced {
		_ = os.Rename(filepath.Join(dir, f), filepath.Join(before, f))
	}
	if applied, err := ApplyPending(dir); err != nil || !applied {
		t.Fatal(applied, err)
	}
	if userCount(t, dir) != 0 || userCount(t, before) != 1 || !s.Status().CanUndo {
		t.Fatal("the database from before the restore is gone")
	}
}

func TestRestoreKeepsThisMachinesAddress(t *testing.T) {
	ctx := context.Background()
	s, dir := setup(t)
	write := func(v string) {
		if err := os.WriteFile(filepath.Join(dir, configName), []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("server_name: old\nlisten: 203.0.113.7:1\n")
	info, err := s.Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	write("server_name: new\nlisten: \":32500\"\n")
	if err := s.Stage(ctx, info.Name); err != nil {
		t.Fatal(err)
	}
	s.DB.Close()
	if _, err := ApplyPending(dir); err != nil {
		t.Fatal(err)
	}
	if got := settings(dir); !strings.Contains(got, "server_name: old") || !strings.Contains(got, ":32500") || strings.Contains(got, "203.0.113.7") {
		t.Fatal(got)
	}
}

// A database that passes the damage check but can't be upgraded is refused
// before it replaces anything.
func TestStageRefusesADatabaseTheServerCantOpen(t *testing.T) {
	ctx := context.Background()
	s, _ := setup(t)
	bad := filepath.Join(t.TempDir(), "bad.db")
	q, err := sql.Open("sqlite", "file:"+bad)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Exec(`CREATE TABLE schema_version (v INTEGER); INSERT INTO schema_version VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	q.Close()
	b, _ := os.ReadFile(bad)
	info, err := s.Upload(ctx, bytes.NewReader(makeZip(t, map[string]string{dbName: string(b), manifestName: `{"schema":1}`})))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Stage(ctx, info.Name); err == nil || s.Status().Pending {
		t.Fatal("staged a database that can't be opened", err)
	}
	s.Room = func(string, int64) bool { return false }
	if err := s.Stage(ctx, info.Name); err != ErrNoRoom {
		t.Fatal(err)
	}
}
