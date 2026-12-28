package streaming

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/usenet"
)

// A remux reads its stream a segment at a time, and everything read ahead is
// dropped as each segment's ffmpeg closes. So while someone is watching, the
// next minute is kept coming into the article cache behind the segments, and
// the rest of the post is looked over for missing articles.

const (
	aheadSeconds = 60
	// sweepAfter leaves the start of a play, and plays that are only a
	// look, alone.
	sweepAfter = 20 * time.Second
	// Reads this short are headers and indexes, not the picture.
	aheadMinRead = 1 << 20
)

type readAheadState struct {
	mu     sync.Mutex
	most   int64 // how far ahead to keep; 0 until watched
	end    int64 // what's been read ahead to
	target int64
	wake   chan struct{}
	stop   context.CancelFunc
}

// Watch keeps a stream that's being watched well fed until it's closed.
// bytesPerSec is its average rate; trouble is called, once, when articles
// further on turn out to be missing.
func (s *usenetSource) Watch(bytesPerSec float64, trouble func()) {
	a := &s.ahead
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stop != nil {
		return
	}
	memMB := s.svc.cfg().UsenetCacheMB
	if memMB <= 0 {
		memMB = 256
	}
	most := int64(memMB) << 20 / 3
	if s.svc.cfg().UsenetDiskCacheGB >= 2 {
		most = max(most, 384<<20)
	}
	a.most = min(int64(bytesPerSec*aheadSeconds), most)
	a.wake = make(chan struct{}, 1)
	ctx, stop := context.WithCancel(context.Background())
	a.stop = stop
	safe.Go("usenet read ahead", func() { s.keepAhead(ctx) })
	safe.Go("usenet sweep", func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(sweepAfter):
		}
		a.mu.Lock()
		from := a.target
		a.mu.Unlock()
		t := time.Now()
		n, err := s.f.Sweep(ctx, max(from-a.most, 0), trouble)
		if ctx.Err() == nil {
			slog.Debug("usenet sweep", "file", s.name, "missing", n, "err", err, "took", time.Since(t).Round(time.Millisecond))
		}
	})
}

func (a *readAheadState) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stop != nil {
		a.stop()
	}
}

// read notes how far the player's reads have got.
func (a *readAheadState) read(start, n int64) {
	if n < aheadMinRead {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stop == nil || a.most <= 0 || start == 0 && n < 8*aheadMinRead {
		return
	}
	end := start + n
	if end > a.target || end < a.target-3*a.most {
		// Somewhere else in the file: start over from there. Audio and video
		// are read apart, a segment or two from each other.
		a.end, a.target = end, end+a.most
	} else {
		a.end, a.target = max(a.end, end), max(a.target, end+a.most)
	}
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

func (s *usenetSource) keepAhead(ctx context.Context) {
	// Behind everything a player is waiting on, and on few connections.
	bg := usenet.Background(ctx)
	const step = 8 << 20
	for {
		s.ahead.mu.Lock()
		from, to := s.ahead.end, min(s.ahead.target, s.f.Size())
		s.ahead.mu.Unlock()
		if from >= to {
			select {
			case <-ctx.Done():
				return
			case <-s.ahead.wake:
				continue
			}
		}
		n := min(step, to-from)
		if _, err := s.f.WriteRange(bg, io.Discard, from, n); err != nil {
			if ctx.Err() != nil {
				return
			}
			// The player's own read deals with it; try again further on.
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
		s.ahead.mu.Lock()
		if s.ahead.end == from { // not moved by a seek meanwhile
			s.ahead.end = from + n
		}
		s.ahead.mu.Unlock()
	}
}
