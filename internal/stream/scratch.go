package stream

import (
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// scratchGrace keeps a folder just made: its session may not be listed yet.
const scratchGrace = time.Minute

// Scratch is what transcoding has on disk: the session folders only, as the
// scratch folder may hold other things of the owner's.
func (m *Manager) Scratch() (dir string, bytes int64, files int) {
	entries, _ := os.ReadDir(m.cfg.ScratchDir)
	for _, e := range entries {
		if e.IsDir() && sessionName.MatchString(e.Name()) {
			b, n := treeSize(filepath.Join(m.cfg.ScratchDir, e.Name()))
			bytes, files = bytes+b, files+n
		}
	}
	return m.cfg.ScratchDir, bytes, files
}

// ClearScratch removes what finished sessions left behind. Anyone watching
// keeps theirs.
func (m *Manager) ClearScratch() (freed int64, n int) {
	entries, _ := os.ReadDir(m.cfg.ScratchDir)
	for _, e := range entries {
		if !e.IsDir() || !sessionName.MatchString(e.Name()) || m.has(e.Name()) {
			continue
		}
		if info, err := e.Info(); err != nil || time.Since(info.ModTime()) < scratchGrace {
			continue
		}
		dir := filepath.Join(m.cfg.ScratchDir, e.Name())
		b, files := treeSize(dir)
		if os.RemoveAll(dir) == nil {
			freed, n = freed+b, n+files
		}
	}
	return freed, n
}

func treeSize(dir string) (bytes int64, files int) {
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				bytes, files = bytes+info.Size(), files+1
			}
		}
		return nil
	})
	return bytes, files
}
