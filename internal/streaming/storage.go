package streaming

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/LTAGROUP/wrentv/internal/diskspace"
	"github.com/LTAGROUP/wrentv/internal/safe"
)

// What the server keeps on disk for streaming is bounded, and nothing is
// added once the disk is nearly full.

const defaultNZBMaxGB = 2

// roomAsked caches the disk question: it's put for every article cached.
type roomAsked struct {
	at atomic.Int64
	ok atomic.Bool
}

func (s *Service) hasRoom(size int64) bool {
	if now := time.Now().Unix(); s.room.at.Swap(now) != now {
		s.room.ok.Store(diskspace.Room(s.Cfg.Snapshot().Storage, s.Cfg.DataDir, size))
	}
	return s.room.ok.Load()
}

// keepNZB saves a post's NZB so plays don't fetch it again.
func (s *Service) keepNZB(path string, data []byte) {
	if !diskspace.Room(s.Cfg.Snapshot().Storage, s.Cfg.DataDir, int64(len(data))) {
		slog.Warn("disk nearly full: an NZB wasn't kept")
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			slog.Debug("nzb store", "err", err)
		}
	}
}

// PruneNZBs keeps the NZB store within its limit, dropping the longest
// unused first. One a stored stream plays from is never dropped.
func (s *Service) PruneNZBs(ctx context.Context) (freed int64, n int, err error) {
	gb := s.Cfg.Snapshot().Storage.NZBMaxGB
	if gb <= 0 {
		gb = defaultNZBMaxGB
	}
	return s.pruneNZBs(ctx, int64(gb*(1<<30)))
}

// pruneNZBs drops unused NZBs until the store is no bigger than limit.
func (s *Service) pruneNZBs(ctx context.Context, limit int64) (freed int64, n int, err error) {
	links, err := s.DB.StreamNZBs(ctx)
	if err != nil {
		return 0, 0, err
	}
	keep := map[string]bool{}
	for _, l := range links {
		keep[s.nzbPath(l)] = true
	}
	type file struct {
		path string
		size int64
		at   time.Time
	}
	var files []file
	var total int64
	dir := filepath.Join(s.Cfg.DataDir, "cache", "nzb")
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".nzb") {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
			if !keep[p] {
				files = append(files, file{p, info.Size(), info.ModTime()})
			}
		}
		return nil
	})
	slices.SortFunc(files, func(a, b file) int { return a.at.Compare(b.at) })
	for _, f := range files {
		if total <= limit || ctx.Err() != nil {
			break
		}
		if os.Remove(f.path) == nil {
			total, freed, n = total-f.size, freed+f.size, n+1
		}
	}
	return freed, n, ctx.Err()
}

const upkeepEvery = 24 * time.Hour

// upkeepLoop clears out what has expired, shortly after start and daily.
func (s *Service) upkeepLoop(ctx context.Context) {
	wait := time.After(time.Minute)
	for {
		select {
		case <-ctx.Done():
			return
		case <-wait:
		}
		wait = time.After(upkeepEvery)
		_ = safe.Call("stream upkeep", func() error {
			if freed, n, err := s.PruneNZBs(ctx); err != nil {
				slog.Warn("pruning NZBs", "err", err)
			} else if n > 0 {
				slog.Info("pruned NZBs", "files", n, "bytes", freed)
			}
			if err := s.DB.DeleteExpiredBadReleases(ctx); err != nil {
				slog.Warn("bad release list", "err", err)
			}
			return s.DB.PruneSourceUsage(ctx, time.Now().UTC().AddDate(0, 0, -90).Format("2006-01-02"))
		})
	}
}
