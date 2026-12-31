package tracking

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// memTracker is a tracker that keeps its watchlist in memory.
type memTracker struct {
	simklTracker // sign-in and history, unused here
	mu           sync.Mutex
	list         []listed
	other        []listed
	calls        []string
	// deaf drops what it's sent, like a tracker that doesn't know a title.
	deaf bool
}

func (m *memTracker) on() bool { return true }

func (m *memTracker) watchlist(context.Context, caller) ([]listed, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.list), nil
}

func (m *memTracker) elsewhere(context.Context, caller) ([]listed, error) { return m.other, nil }

func (m *memTracker) addListed(_ context.Context, _ caller, ts []db.TitleRef) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range ts {
		m.calls = append(m.calls, fmt.Sprintf("add %s %d", t.Kind, t.TMDBID))
		if !m.deaf {
			m.list = append(m.list, listed{kind: t.Kind, ref: extRef{tmdb: t.TMDBID, imdb: t.IMDBID}})
		}
	}
	return nil
}

func (m *memTracker) dropListed(_ context.Context, _ caller, ts []listed) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range ts {
		if t.started {
			continue
		}
		m.calls = append(m.calls, fmt.Sprintf("drop %s %d", t.kind, t.ref.tmdb))
		m.list = slices.DeleteFunc(m.list, func(l listed) bool { return l.kind == t.kind && l.ref.tmdb == t.ref.tmdb })
	}
	return nil
}

func (m *memTracker) took() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := strings.Join(m.calls, ", ")
	m.calls = nil
	return s
}

func (m *memTracker) has(tmdb int) bool {
	return slices.ContainsFunc(m.list, func(l listed) bool { return l.ref.tmdb == tmdb })
}

type listRig struct {
	t     *testing.T
	s     *Service
	d     *db.DB
	u     *db.User
	items map[string]*db.Item
	m     *memTracker
}

func newListRig(t *testing.T) *listRig {
	s, _, d, u, items := setup(t)
	if err := d.LinkTracker(context.Background(), db.Simkl, &db.TrackerAccount{UserID: u.ID, AccessToken: "tok"}); err != nil {
		t.Fatal(err)
	}
	return &listRig{t, s, d, u, items, &memTracker{simklTracker: simklTracker{s.Simkl}}}
}

func (r *listRig) sync() { r.s.syncWatchlist(context.Background(), r.m, r.u.ID, 0) }

func (r *listRig) set(item string, on bool) {
	r.t.Helper()
	if err := r.d.SetWatchlist(context.Background(), r.u.ID, r.items[item].ID, on); err != nil {
		r.t.Fatal(err)
	}
}

func (r *listRig) want(what, here string, there ...int) {
	r.t.Helper()
	l, err := r.d.WatchlistTitles(context.Background(), r.u.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	var got []string
	for _, x := range l {
		got = append(got, x.Title)
	}
	sort.Strings(got)
	if strings.Join(got, ",") != here {
		r.t.Fatalf("%s: here %v, want %q", what, got, here)
	}
	var ids []int
	for _, x := range r.m.list {
		ids = append(ids, x.ref.tmdb)
	}
	slices.Sort(ids)
	slices.Sort(there)
	if !slices.Equal(ids, there) {
		r.t.Fatalf("%s: there %v, want %v", what, ids, there)
	}
}

const heat, severance = 949, 95396

func TestWatchlistSyncBothWays(t *testing.T) {
	r := newListRig(t)
	r.set("movie", true)
	r.m.list = []listed{{kind: "show", ref: extRef{tmdb: severance}, at: 1700000000}}
	r.sync()
	r.want("first sync merges", "Heat,Severance", heat, severance)
	r.m.took()
	r.sync()
	if c := r.m.took(); c != "" {
		t.Fatalf("a sync with nothing new did %q", c)
	}

	r.set("movie", false)
	r.sync()
	r.want("removed here", "Severance", severance)

	r.m.list = nil
	r.sync()
	r.want("removed there", "")

	// Put back on the tracker after being removed here, it stays.
	r.m.list = []listed{{kind: "movie", ref: extRef{tmdb: heat}}}
	r.sync()
	r.want("added there again", "Heat", heat)
}

func TestWatchlistKeepsWhatWasWatched(t *testing.T) {
	r := newListRig(t)
	ctx := context.Background()
	r.set("show", true)
	r.sync()
	if _, err := r.d.ImportWatched(ctx, r.u.ID, map[string]int64{r.items["e1"].ID: 1}); err != nil {
		t.Fatal(err)
	}
	// Simkl moves a show that was started to Watching.
	r.m.other, r.m.list = r.m.list, nil
	r.m.took()
	r.sync()
	r.sync()
	r.want("started there", "Severance")
	if c := r.m.took(); c != "" {
		t.Fatalf("sent back to Plan to Watch: %q", c)
	}
	// Removing it here leaves what the tracker keeps of it alone.
	r.set("show", false)
	r.sync()
	r.want("removed here", "")
	if c := r.m.took(); c != "" {
		t.Fatalf("removed from the tracker: %q", c)
	}
}

func TestWatchlistNotSentFromAnotherList(t *testing.T) {
	r := newListRig(t)
	r.m.other = []listed{{kind: "movie", ref: extRef{tmdb: heat}}}
	r.set("movie", true)
	r.sync()
	r.sync()
	r.want("completed there", "Heat")
	if c := r.m.took(); c != "" {
		t.Fatalf("moved out of its list: %q", c)
	}
}

func TestWatchlistLeavesHistoryAlone(t *testing.T) {
	r := newListRig(t)
	r.set("show", true)
	r.sync()
	r.m.list[0].started = true
	r.set("show", false)
	r.sync()
	r.want("has history there", "", severance)
	r.sync()
	r.want("and isn't brought back", "", severance)
}

func TestWatchlistSurvivesTrackerTrouble(t *testing.T) {
	r := newListRig(t)
	ctx := context.Background()
	lib := r.items["movie"].LibraryID
	var ids []int
	for i := range 5 {
		it := &db.Item{LibraryID: lib, Kind: "movie", Title: fmt.Sprintf("M%d", i), TMDBID: 100 + i, MatchKey: fmt.Sprint("m", i)}
		if err := r.d.InsertItem(ctx, it); err != nil {
			t.Fatal(err)
		}
		if err := r.d.SetWatchlist(ctx, r.u.ID, it.ID, true); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, 100+i)
	}
	r.sync()
	r.sync() // seen there, so in step
	full := r.m.list
	r.m.list = nil
	r.sync()
	r.want("empty once", "M0,M1,M2,M3,M4")
	r.m.list = full
	r.sync()
	r.want("back again", "M0,M1,M2,M3,M4", ids...)
	r.m.list = nil
	r.sync()
	r.sync()
	r.want("empty twice", "")
}

func TestWatchlistTitleGoneWithItsLibrary(t *testing.T) {
	r := newListRig(t)
	ctx := context.Background()
	r.set("movie", true)
	r.sync()
	r.sync()
	if _, err := r.d.ExecContext(ctx, `DELETE FROM items WHERE id=?`, r.items["movie"].ID); err != nil {
		t.Fatal(err)
	}
	r.sync()
	r.want("library deleted", "", heat)
	// With streaming on, it comes back as a streaming title.
	r.s.AddTitle = func(ctx context.Context, _, kind string, tmdb int) (*db.Item, error) {
		it := &db.Item{LibraryID: r.items["show"].LibraryID, Kind: kind, Title: "Heat", TMDBID: tmdb, MatchKey: "again"}
		return it, r.d.InsertItem(ctx, it)
	}
	r.sync()
	r.want("streamed", "Heat", heat)
}

func TestWatchlistUnknownTitleStays(t *testing.T) {
	r := newListRig(t)
	r.m.deaf = true
	r.set("movie", true)
	for range 3 {
		r.sync()
	}
	r.want("the tracker doesn't know it", "Heat")
	if c := r.m.took(); c != "add movie 949" {
		t.Fatalf("sent %q", c)
	}
}

func TestWatchlistSyncOff(t *testing.T) {
	r := newListRig(t)
	ctx := context.Background()
	r.set("movie", true)
	r.sync()
	r.sync()
	if err := r.d.SetTrackerWatchlist(ctx, db.Simkl, r.u.ID, false); err != nil {
		t.Fatal(err)
	}
	r.m.list = nil
	r.sync()
	r.want("off", "Heat")
	if err := r.d.SetTrackerWatchlist(ctx, db.Simkl, r.u.ID, true); err != nil {
		t.Fatal(err)
	}
	r.sync()
	r.want("on again merges", "Heat", heat)
}

func TestWatchlistOnlyLibrariesTheySee(t *testing.T) {
	r := newListRig(t)
	r.s.CanSee = func(context.Context, string) (func(string) bool, error) {
		return func(string) bool { return false }, nil
	}
	r.m.list = []listed{{kind: "movie", ref: extRef{tmdb: heat}}}
	r.sync()
	r.want("no access", "", heat)
}

func TestWatchlistChangeReachesTracker(t *testing.T) {
	old := listPause
	listPause = 10 * time.Millisecond
	t.Cleanup(func() { listPause = old })
	r := newListRig(t)
	r.set("movie", true)
	r.s.WatchlistChanged(r.u.ID)
	k := linkKey(db.Simkl, r.u.ID)
	waitFor(t, func() bool {
		st, _ := r.d.WatchlistSync(context.Background(), db.Simkl, r.u.ID)
		r.s.mu.Lock()
		defer r.s.mu.Unlock()
		return len(st) == 1 && !r.s.lists[k].running
	})
}
