// Package diskspace answers one question for everything that writes caches:
// is there still room on the disk?
package diskspace

import (
	"os"
	"path/filepath"

	"github.com/LTAGROUP/wrentv/internal/config"
)

// Free reports the free and total bytes of the disk holding path. A path
// that doesn't exist yet is measured by the folder it would be made in. ok
// is false when the disk can't be asked.
func Free(path string) (free, total int64, ok bool) {
	path, err := filepath.Abs(path)
	if err != nil {
		return 0, 0, false
	}
	for {
		if _, err := os.Stat(path); err == nil {
			break
		}
		parent := filepath.Dir(path)
		if parent == path {
			break
		}
		path = parent
	}
	return usage(path)
}

// Floor is how much of a disk of total bytes caches must leave free: the
// owner's MinFreeGB, else the smaller of 10 GB and 5% of the disk.
func Floor(c config.StorageConfig, total int64) int64 {
	if c.MinFreeGB > 0 {
		return int64(c.MinFreeGB * (1 << 30))
	}
	return min(10<<30, max(total, 0)/20)
}

// Room reports whether size more bytes can be written under path and still
// leave the floor free. A disk that can't be asked has room: not knowing
// shouldn't stop the server working.
func Room(c config.StorageConfig, path string, size int64) bool {
	free, total, ok := Free(path)
	return !ok || free-size >= Floor(c, total)
}
