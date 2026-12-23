package thumbs

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// frameSet is one file's frames on disk.
type frameSet struct {
	id    string
	bytes int64
	used  time.Time // when last made or looked at
}

// Trim removes whole sets, least recently used first, until the frames fit in
// max bytes. A set being made or looked at stays: taking it would only have it
// cut again straight away. It reports the bytes freed.
func (m *Manager) Trim(max int64) int64 {
	sets, total := m.sets()
	slices.SortFunc(sets, func(a, b frameSet) int { return a.used.Compare(b.used) })
	var freed int64
	for _, s := range sets {
		if total-freed <= max {
			break
		}
		m.mu.Lock()
		keep := m.running[s.id] || time.Since(m.wanted[s.id]) < wantedFor
		m.mu.Unlock()
		if !keep && os.RemoveAll(filepath.Join(m.Dir, s.id)) == nil {
			freed += s.bytes
		}
	}
	return freed
}

// sets lists what is on disk and how big it all is.
func (m *Manager) sets() (out []frameSet, total int64) {
	entries, _ := os.ReadDir(m.Dir)
	for _, e := range entries {
		info, err := e.Info()
		if !e.IsDir() || err != nil {
			continue
		}
		s := frameSet{id: e.Name(), used: info.ModTime()}
		_ = filepath.WalkDir(filepath.Join(m.Dir, s.id), func(_ string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if fi, err := d.Info(); err == nil {
					s.bytes += fi.Size()
				}
			}
			return nil
		})
		total += s.bytes
		out = append(out, s)
	}
	return out, total
}
