package streaming

import (
	"os"
	"runtime/debug"
)

// memoryCap is the most the server aims to use when the owner sets nothing.
const memoryCap = 2 << 30

// softLimit is the memory the server should try to stay under: what the
// owner set, else half the machine's (or the container's) up to 2 GB. 0 sets
// none.
func softLimit(setMB int, total, limit uint64) int64 {
	if setMB > 0 {
		return int64(setMB) << 20
	}
	have := total
	if limit > 0 && (have == 0 || limit < have) {
		have = limit
	}
	return int64(min(have/2, memoryCap))
}

// SetMemoryLimit asks the Go runtime to collect harder as the server nears
// its share of memory, so caches don't get it killed on a small machine.
// GOMEMLIMIT, when set, is left in charge.
func SetMemoryLimit(setMB int, total, limit uint64) {
	if os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	if n := softLimit(setMB, total, limit); n > 0 {
		debug.SetMemoryLimit(n)
	}
}
