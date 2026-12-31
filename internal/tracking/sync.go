package tracking

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// SyncEvery is how often linked trackers are checked for what their users
// watched or paused in other apps. Linking imports everything once; this
// keeps it current afterwards. Simkl allows no such timer: see Visited.
var SyncEvery = 10 * time.Minute

// historyEvery re-reads the whole watch history even when the tracker's
// activity time hasn't moved (or it gave none).
const historyEvery = 6 * time.Hour

// blindEvery is historyEvery for a tracker that has no activity time.
const blindEvery = time.Hour

// syncState is what the last sync saw of one account.
type syncState struct {
	activity string    // the tracker's last activity time
	paused   string    // the paused list, as pausedKey
	history  time.Time // when the history was last read
}

// syncLoop syncs every linked account a minute after start, then every
// SyncEvery.
func (s *Service) syncLoop(ctx context.Context) {
	wait := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = SyncEvery
		for _, id := range db.Trackers {
			t := s.tracker(id)
			if !t.on() {
				continue
			}
			users, err := s.DB.TrackerUsers(ctx, t.id())
			if err != nil {
				slog.Warn(t.id()+" sync", "err", err)
				continue
			}
			for _, u := range users {
				if t.id() != db.Simkl {
					s.syncOne(ctx, t, u)
				} else if s.listsLeft(linkKey(t.id(), u)) {
					s.syncWatchlist(ctx, t, u, unseenGap)
				}
			}
		}
	}
}

// syncOne brings in one account's changes: its paused titles when that
// list changed, and its watch history when the account's activity time
// moved. It skips an account whose import is already running.
func (s *Service) syncOne(ctx context.Context, t tracker, userID string) {
	rd, ok := t.(reader)
	if !ok {
		return
	}
	k := linkKey(t.id(), userID)
	s.mu.Lock()
	if s.imports[k] {
		s.mu.Unlock()
		return
	}
	s.imports[k] = true
	last := s.synced[k]
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.imports, k)
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	r, err := s.newRun(ctx, t, userID)
	if err != nil {
		return // unlinked meanwhile
	}
	next := last
	activity, err := rd.activity(ctx, r.call)
	if err != nil {
		slog.Warn(t.id()+" sync", "user", userID, "err", err)
		return
	}
	every := historyEvery
	if activity == "" {
		every = blindEvery
	}
	changed := r.unsent || activity != last.activity || s.now().Sub(last.history) >= every
	if changed {
		movies, episodes, err := r.history(ctx, rd)
		if err != nil {
			slog.Warn(t.id()+" sync", "user", userID, "err", err)
			return
		}
		next.activity, next.history = activity, s.now()
		if movies+episodes > 0 {
			slog.Info(t.id()+" sync", "user", userID, "movies", movies, "episodes", episodes)
		}
	}
	// A title watched there has left its watchlist, so this comes after the
	// history that says so.
	if s.listsDue(k, changed || activity == "") {
		s.syncWatchlist(ctx, t, userID, justRead)
	}
	// MDBList allows so many calls a day, and its activity covers pauses.
	if t.id() == db.MDBList && !changed {
		s.mu.Lock()
		s.synced[k] = next
		s.mu.Unlock()
		return
	}
	paused, err := rd.paused(ctx, r.call)
	if err != nil {
		slog.Warn(t.id()+" sync", "user", userID, "err", err)
	} else if key := pausedKey(paused); key != last.paused {
		if err := r.paused(ctx, paused); err != nil {
			slog.Warn(t.id()+" sync", "user", userID, "err", err)
		} else {
			next.paused = key
		}
	}
	s.mu.Lock()
	s.synced[k] = next
	s.mu.Unlock()
}

// pausedKey sums up a paused list, so an unchanged one is passed over.
func pausedKey(ps []pausedTitle) string {
	lines := make([]string, len(ps))
	for i, p := range ps {
		lines[i] = fmt.Sprintf("%v %d %s %d %d %.1f %d", p.movie, p.ref.tmdb, p.ref.imdb, p.season, p.number, p.percent, p.at)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}
