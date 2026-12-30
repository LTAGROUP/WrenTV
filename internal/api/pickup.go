package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/safe"
)

// After a restart, the playbacks that were going on are picked up before
// anything else is done: before their players ask, as each has only so much
// video in hand, and before library scans and the console take their share.

const (
	// Playbacks used this shortly before are picked up at once. Older ones
	// are when their player asks.
	pickUpSeen = 3 * time.Minute
	// Picked up at once at most, which leaves restoreSlots for players that
	// ask for one whose turn hasn't come.
	pickUpWorkers = 2
	// The longest other work is held for it.
	pickUpWait = 20 * time.Second
	// The longest a page of the console is.
	pickUpWaitPage = 3 * time.Second
)

// ExpectPickUp holds background work until PickUp is done. Call it before
// starting any.
func (s *Server) ExpectPickUp() { s.pb().picking.Store(true) }

// PickingUp says whether playbacks are still being picked up.
func (s *Server) PickingUp() bool { return s.pb().picking.Load() }

// AwaitPickUp returns once playbacks were picked up, or after most.
func (s *Server) AwaitPickUp(ctx context.Context, most time.Duration) {
	if !s.PickingUp() {
		return
	}
	t := time.NewTimer(most)
	defer t.Stop()
	select {
	case <-s.pb().picked:
	case <-t.C:
	case <-ctx.Done():
	}
}

// PickUp starts rebuilding the playbacks the last run left. It returns at
// once. Call it when everything a playback needs is there.
func (s *Server) PickUp(ctx context.Context) {
	st := s.pb()
	st.picking.Store(true)
	var over sync.Once
	end := func() { over.Do(func() { st.picking.Store(false); close(st.picked) }) }
	// A source that hangs doesn't hold the rest of the server for long.
	time.AfterFunc(pickUpWait, end)
	safe.Go("playback pick-up", func() {
		defer end()
		s.openRecords(ctx)
		began := time.Now()
		list, err := s.DB.SavedSessionsSince(ctx, began.Add(-pickUpSeen).Unix())
		if err != nil {
			slog.Warn("couldn't read the playbacks to pick up", "err", err)
			return
		}
		if len(list) == 0 {
			return
		}
		next := make(chan int)
		var wg sync.WaitGroup
		for range min(pickUpWorkers, len(list)) {
			wg.Add(1)
			safe.Go("playback pick-up", func() {
				defer wg.Done()
				for i := range next {
					var state savedState
					if json.Unmarshal([]byte(list[i].State), &state) != nil {
						continue
					}
					if done := s.startRestore(list[i].ID, state.IP); done != nil {
						<-done
					}
				}
			})
		}
	feed:
		for i := range list {
			select {
			case next <- i:
			case <-st.stop:
				break feed
			case <-ctx.Done():
				break feed
			}
		}
		close(next)
		wg.Wait()
		back := 0
		for _, x := range list {
			if s.Streams.Get(x.ID) != nil {
				back++
			}
		}
		slog.Info("playbacks picked up after a restart", "of", len(list), "back", back, "took", time.Since(began).Round(time.Millisecond))
	})
}

// afterPickUp has the console wait its turn.
func (s *Server) afterPickUp(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.AwaitPickUp(r.Context(), pickUpWaitPage)
		next.ServeHTTP(w, r)
	})
}
