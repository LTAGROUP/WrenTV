package tracking

import (
	"context"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// linkedSimkl is a user with Simkl linked and read once.
func linkedSimkl(t *testing.T) (*Service, *fakeSimkl, *db.DB, *db.User, map[string]*db.Item) {
	s, f, d, u, items := setup(t)
	link(t, d, u, db.Simkl)
	s.syncSimkl(context.Background(), u.ID, 0)
	if got := f.took(); got != "activities, all, playback" {
		t.Fatalf("the first read was %s", got)
	}
	return s, f, d, u, items
}

// Simkl is asked for its activity first, then only for what changed.
func TestSimklReadsOnlyChanges(t *testing.T) {
	s, f, d, u, items := linkedSimkl(t)
	ctx := context.Background()
	s.syncSimkl(ctx, u.ID, 0)
	if got := f.took(); got != "activities" {
		t.Fatalf("with nothing new it read %s", got)
	}
	// A restart forgets nothing.
	s2 := New(d, s.Simkl, nil, nil)
	s2.syncSimkl(ctx, u.ID, 0)
	if got := f.took(); got != "activities" {
		t.Fatalf("after a restart it read %s", got)
	}

	f.mu.Lock()
	f.activity, f.paused = "2024-05-03T00:00:00Z", "2024-04-01T00:00:00Z"
	f.delta = `{"movies":[{"status":"plantowatch","added_to_watchlist_at":"2024-05-03T00:00:00Z","movie":{"title":"Later","ids":{"simkl":3,"tmdb":"33"}}}],
		"shows":[{"status":"watching","show":{"title":"Severance","year":2022,"ids":{"imdb":"tt11280740"}},"seasons":[{"number":1,"episodes":[{"number":2,"watched_at":"2024-05-03T00:00:00Z"}]}]}]}`
	f.mu.Unlock()
	s.syncSimkl(ctx, u.ID, 0)
	if got := f.took(); got != "activities, items 2024-04-01T00:00:00Zfull" {
		t.Fatalf("after a change it read %s", got)
	}
	if ws, _ := d.GetWatchState(ctx, u.ID, items["e2"].ID); ws == nil || !ws.Watched {
		t.Fatalf("e2 %+v", ws)
	}
	// The rest of the lists are still known, without asking.
	for status, want := range map[string]int{"plantowatch": 1, "completed": 3, "watching": 1} {
		if l, err := s.SimklWatchlist(ctx, u.ID, status); err != nil || len(l) != want {
			t.Errorf("%s: %+v %v", status, l, err)
		}
	}
	if got := f.took(); got != "" {
		t.Fatalf("a collection read %s", got)
	}

	// Removals are found by what's left.
	f.mu.Lock()
	f.removed, f.ids = "2024-05-04T00:00:00Z", `{"movies":[{"movie":{"ids":{"simkl":1}}}]}`
	f.mu.Unlock()
	s.syncSimkl(ctx, u.ID, 0)
	if got := f.took(); got != "activities, items simkl_ids_only" {
		t.Fatalf("after a removal it read %s", got)
	}
	if l, _ := s.SimklWatchlist(ctx, u.ID, "plantowatch"); len(l) != 0 {
		t.Fatalf("still listed: %+v", l)
	}
}

func TestSimklAllGoneTwice(t *testing.T) {
	s, f, _, u, _ := linkedSimkl(t)
	ctx := context.Background()
	f.mu.Lock()
	f.removed, f.ids = "2024-05-04T00:00:00Z", `{}`
	f.mu.Unlock()
	for i, want := range []int{3, 0} {
		s.syncSimkl(ctx, u.ID, 0)
		if l, _ := s.SimklWatchlist(ctx, u.ID, "completed"); len(l) != want {
			t.Fatalf("read %d: %+v", i, l)
		}
	}
}

func TestSimklChecksOnVisits(t *testing.T) {
	s, f, _, u, _ := linkedSimkl(t)
	now := time.Now()
	s.mu.Lock()
	s.now = func() time.Time { return now }
	s.mu.Unlock()
	// The first read was moments ago.
	s.Visited(u.ID)
	waitFor(t, func() bool { return idle(s) })
	time.Sleep(50 * time.Millisecond)
	if got := f.took(); got != "" {
		t.Fatalf("read %s right after another", got)
	}
	now = now.Add(visitGap + time.Second)
	s.Visited(u.ID)
	s.Visited(u.ID)
	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.reads) > 0
	})
	time.Sleep(50 * time.Millisecond)
	if got := f.took(); got != "activities" {
		t.Fatalf("read %s", got)
	}
	// The timer leaves Simkl alone.
	s.syncOne(context.Background(), s.tracker(db.Simkl), u.ID)
	if got := f.took(); got != "" {
		t.Fatalf("the timer read %s", got)
	}
}

// Linking again may be to another account.
func TestSimklForgetsOldAccount(t *testing.T) {
	s, f, d, u, _ := linkedSimkl(t)
	link(t, d, u, db.Simkl)
	s.syncSimkl(context.Background(), u.ID, visitGap)
	if got := f.took(); got != "activities, all, playback" {
		t.Fatalf("read %s", got)
	}
}
