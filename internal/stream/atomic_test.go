package stream

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Two segments finishing together both write the init.
func TestWriteAtomicTogether(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "init.mp4")
	want := bytes.Repeat([]byte("moov"), 64<<10)
	for range 20 {
		start := make(chan struct{})
		var wg sync.WaitGroup
		for range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if err := writeAtomic(path, want); err != nil {
					t.Error(err)
				}
			}()
		}
		close(start)
		wg.Wait()
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
		t.Errorf("%d bytes, %v", len(got), err)
	}
	onlyFile(t, dir, "init.mp4")
}

func TestWriteAtomicCleansUpAfterFailing(t *testing.T) {
	dir := t.TempDir()
	// A folder in the way makes the rename fail.
	path := filepath.Join(dir, "init.mp4")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(path, []byte("x")); err == nil {
		t.Fatal("no error")
	}
	onlyFile(t, dir, "init.mp4")
}

func onlyFile(t *testing.T, dir, name string) {
	t.Helper()
	all, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].Name() != name {
		t.Errorf("left behind: %v", all)
	}
}
