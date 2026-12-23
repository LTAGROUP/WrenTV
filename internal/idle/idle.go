// Package idle holds background work back while somebody is watching.
package idle

import (
	"context"
	"time"
)

// Gate says whether heavy background work should wait. A nil *Gate never
// holds anything.
type Gate struct {
	// Watching reports whether anything is playing.
	Watching func() bool
	// Enabled is the owner's setting.
	Enabled func() bool
}

const checkEvery = 5 * time.Second

// Busy says whether background work should wait right now.
func (g *Gate) Busy() bool {
	return g != nil && g.Watching != nil && (g.Enabled == nil || g.Enabled()) && g.Watching()
}

// Wait returns once nothing is playing, after most (0: no limit) at the
// latest so work is late rather than never done, or with ctx's error.
func (g *Gate) Wait(ctx context.Context, most time.Duration) error {
	began := time.Now()
	for g.Busy() && (most <= 0 || time.Since(began) < most) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(checkEvery):
		}
	}
	return ctx.Err()
}
