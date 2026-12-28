package usenet

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// errDamaged is an article that came, but not as it was posted.
var errDamaged = errors.New("the article is damaged")

// Readable fetches n articles from the middle of a video. News servers can
// say they have an article (STAT) and then fail to send it, or send a
// damaged one, so a check that only asks lets some broken posts through. An
// error other than ErrMissing or damage says nothing about the post.
func (f *File) Readable(ctx context.Context, n int) (bool, error) {
	size := f.rawSize()
	bad := make(chan error, n)
	for i := range n {
		off := size * int64(i+1) / int64(n+1)
		go func() {
			sp, err := f.spans(off, 1)
			if err == nil && len(sp) > 0 {
				_, err = f.segment(ctx, sp[0].key)
			}
			bad <- err
		}()
	}
	var other error
	gone := false
	for range n {
		switch err := <-bad; {
		case errors.Is(err, ErrMissing), errors.Is(err, errDamaged):
			gone = true
		case err != nil:
			other = err
		}
	}
	if gone {
		return false, nil
	}
	return true, other
}

// missing lists which articles no server has. An error means some couldn't
// be asked about.
func (p *Pool) missing(ctx context.Context, ids []string) ([]string, error) {
	if p.Empty() {
		return nil, errors.New("no news server is set up")
	}
	left := ids
	for _, s := range p.servers {
		var gone []string
		err := s.with(ctx, func(c *conn) (err error) {
			gone, err = c.stats(left)
			return err
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.Host, err)
		}
		s.miss(gone...)
		if left = gone; len(left) == 0 {
			break
		}
	}
	return left, nil
}

const (
	sweepBatch = 50
	sweepPause = 150 * time.Millisecond
)

// Sweep asks about every article from off on, a few at a time so playback
// isn't slowed, and calls gone as soon as one is missing: another version
// can then be got ready before the viewer reaches the gap. It returns how
// many are missing; once there are more than can be filled it stops.
func (f *File) Sweep(ctx context.Context, off int64, gone func()) (int, error) {
	sp, err := f.spans(off, f.rawSize()-off)
	if err != nil {
		return 0, err
	}
	ctx = Background(ctx)
	found := 0
	for len(sp) > 0 {
		var ids []string
		for len(sp) > 0 && len(ids) < sweepBatch {
			k := sp[0].key
			sp = sp[1:]
			if segs := f.nzb.Files[f.lay.Files[k.file].Index].Segments; k.seg < len(segs) {
				ids = append(ids, segs[k.seg].ID)
			}
		}
		lost, err := f.pool.missing(ctx, ids)
		if err != nil {
			return found, err
		}
		if len(lost) > 0 {
			if found == 0 {
				slog.Info("usenet articles missing further on", "file", f.lay.Name)
				gone()
			}
			if found += len(lost); found > maxHoles {
				return found, nil
			}
		}
		select {
		case <-ctx.Done():
			return found, ctx.Err()
		case <-time.After(sweepPause):
		}
	}
	return found, nil
}
