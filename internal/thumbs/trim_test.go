package thumbs

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTrim(t *testing.T) {
	m := New(t.TempDir(), "")
	set := func(id string, age time.Duration) {
		dir := filepath.Join(m.Dir, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "00000.jpg"), make([]byte, 100), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(dir, at, at); err != nil {
			t.Fatal(err)
		}
	}
	has := func(id string) bool { _, err := os.Stat(filepath.Join(m.Dir, id)); return err == nil }
	set("oldest", 72*time.Hour)
	set("older", 48*time.Hour)
	set("new", time.Hour)

	if freed := m.Trim(300); freed != 0 {
		t.Fatalf("freed %d while within the limit", freed)
	}
	if freed := m.Trim(200); freed != 100 || has("oldest") || !has("older") || !has("new") {
		t.Fatalf("freed %d; the least recently used set should be the one to go", freed)
	}

	// Looking at a set keeps it, and marks it as recently used on disk.
	m.Nearest("older", 0)
	if m.Trim(0); !has("older") || has("new") {
		t.Fatal("a set being looked at should stay while the rest go")
	}
	if info, err := os.Stat(filepath.Join(m.Dir, "older")); err != nil || time.Since(info.ModTime()) > time.Minute {
		t.Fatal("looking at a set should mark it as recently used")
	}
}
