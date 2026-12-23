package usenet

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// MemBytes is how much of memory the articles kept take up now.
func (c *Cache) MemBytes() int64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mem.size
}

// Clear forgets every article kept in memory and on disk. Streams playing
// fetch what they need again.
func (c *Cache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mem = newLRU(c.mem.max)
	if c.disk != nil {
		c.disk = newLRU(c.disk.max)
		RemoveArticles(c.dir)
	}
}

// RemoveArticles deletes the article files under dir, and nothing else that
// may be there. It reports the bytes freed and how many went.
func RemoveArticles(dir string) (freed int64, n int) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || len(strings.TrimSuffix(d.Name(), ".tmp")) != 64 {
			return nil
		}
		if info, err := d.Info(); err == nil && os.Remove(p) == nil {
			freed, n = freed+info.Size(), n+1
		}
		return nil
	})
	return freed, n
}
