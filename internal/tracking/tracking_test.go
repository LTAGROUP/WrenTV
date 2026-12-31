package tracking

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/simkl"
)

type call struct {
	Path, Query string
	Body        map[string]any
}

type fakeSimkl struct {
	mu       sync.Mutex
	calls    []call
	polls    int
	approved bool
	// playback replaces the paused list; activity is /sync/activities'
	// time; histories counts reads of the watch history.
	playback  string
	activity  string
	histories int
	// paused and removed are its times for those; delta is what a read of
	// changes gives, ids every title's ID, and reads what was read, in order.
	paused, removed, delta, ids string
	reads                       []string
}

func (f *fakeSimkl) took() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := strings.Join(f.reads, ", ")
	f.reads = nil
	return s
}

func (f *fakeSimkl) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		c := call{Path: r.URL.Path, Query: r.URL.RawQuery}
		_ = json.Unmarshal(b, &c.Body)
		if r.URL.Path != "/oauth2/token" && r.URL.Path != "/oauth2/device" && r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/oauth2/device":
			json.NewEncoder(w).Encode(map[string]any{"device_code": "dc", "user_code": "ABCD-EFGH",
				"verification_uri": "https://simkl.com/pin", "verification_uri_complete": "https://simkl.com/pin?user_code=ABCD-EFGH",
				"expires_in": 900, "interval": 0})
			return
		case "/oauth2/token":
			f.polls++
			if f.polls < 2 {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":"authorization_pending"}`)
				return
			}
			io.WriteString(w, `{"access_token":"tok","refresh_token":"rt","expires_in":604800}`)
			return
		case "/users/settings":
			io.WriteString(w, `{"user":{"name":"sam"}}`)
			return
		case "/sync/activities":
			f.reads = append(f.reads, "activities")
			at := cmp.Or(f.activity, "2024-04-01T00:00:00Z")
			lists := map[string]string{"all": at, "watching": at, "playback": cmp.Or(f.paused, at), "removed_from_list": f.removed}
			json.NewEncoder(w).Encode(map[string]any{"all": max(at, f.paused, f.removed), "tv_shows": lists})
			return
		case "/sync/all-items":
			f.reads = append(f.reads, "items "+r.URL.Query().Get("date_from")+r.URL.Query().Get("extended"))
			if r.URL.Query().Get("date_from") == "" {
				io.WriteString(w, f.ids)
				return
			}
			io.WriteString(w, cmp.Or(f.delta, "{}"))
			return
		case "/sync/all-items/movies":
			f.reads = append(f.reads, "all")
			f.histories++
			io.WriteString(w, `{"movies":[{"status":"completed","last_watched_at":"2024-01-02T03:04:05Z","movie":{"title":"Heat","year":1995,"ids":{"simkl":1,"tmdb":"949"}}},
				{"status":"completed","movie":{"title":"Not Here","year":2001,"ids":{"tmdb":"5"}}}]}`)
			return
		case "/sync/all-items/shows":
			io.WriteString(w, `{"shows":[{"status":"watching","show":{"title":"Severance","year":2022,"ids":{"imdb":"tt11280740"}},
				"seasons":[{"number":1,"episodes":[{"number":1,"watched_at":"2024-02-01T00:00:00Z"},{"number":2}]}]},
				{"status":"completed","last_watched_at":"2024-04-01T00:00:00Z","show":{"title":"Elsewhere","year":2010,"ids":{"tmdb":"777"}},
				"seasons":[{"number":1,"episodes":[{"number":1,"watched_at":"2024-03-30T00:00:00Z"},{"number":2,"watched_at":"2024-04-01T00:00:00Z"}]}]}]}`)
			return
		case "/sync/all-items/anime":
			io.WriteString(w, `{}`)
			return
		case "/sync/playback":
			f.reads = append(f.reads, "playback")
			if f.playback != "" {
				io.WriteString(w, f.playback)
				return
			}
			io.WriteString(w, `[{"progress":40,"paused_at":"2024-03-01T00:00:00Z","type":"episode","episode":{"season":1,"episode":3},
				"show":{"title":"Severance","year":2022,"ids":{"imdb":"tt11280740"}}},
				{"progress":25,"paused_at":"2024-03-02T00:00:00Z","type":"movie","movie":{"title":"Not Here","year":2001,"ids":{"tmdb":"5"}}},
				{"progress":50,"paused_at":"2024-03-03T00:00:00Z","type":"episode","episode":{"season":2,"episode":4},
				"show":{"title":"Far Away","year":2015,"ids":{"tmdb":"888"}}}]`)
			return
		}
		f.calls = append(f.calls, c)
		io.WriteString(w, `{}`)
	}
}

func (f *fakeSimkl) got() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]call(nil), f.calls...)
}

func setup(t *testing.T) (*Service, *fakeSimkl, *db.DB, *db.User, map[string]*db.Item) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	u := &db.User{Username: "a", DisplayName: "Alex"}
	if err := d.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	lib := &db.Library{Name: "All", Type: "movies"}
	if err := d.CreateLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	items := map[string]*db.Item{
		"movie": {LibraryID: lib.ID, Kind: "movie", Title: "Heat", Year: 1995, TMDBID: 949, MatchKey: "heat"},
		"show":  {LibraryID: lib.ID, Kind: "show", Title: "Severance", Year: 2022, TMDBID: 95396, IMDBID: "tt11280740", MatchKey: "sev"},
	}
	for _, k := range []string{"movie", "show"} {
		if err := d.InsertItem(ctx, items[k]); err != nil {
			t.Fatal(err)
		}
	}
	for i, k := range []string{"e1", "e2", "e3"} {
		e := &db.Item{LibraryID: lib.ID, Kind: "episode", ShowID: items["show"].ID, ParentID: items["show"].ID,
			Title: k, SeasonNumber: 1, EpisodeNumber: i + 1, MatchKey: "sev" + k, RuntimeMin: 50}
		if err := d.InsertItem(ctx, e); err != nil {
			t.Fatal(err)
		}
		items[k] = e
	}
	f := &fakeSimkl{}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	sk := simkl.New(func() string { return "cid" }, "v1.2")
	sk.Base, sk.WriteGap = srv.URL, 0
	s := New(d, sk, nil, nil)
	s.pollEvery = 10 * time.Millisecond
	return s, f, d, u, items
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

// idle says no import or sync is under way: one that is makes syncOne skip.
func idle(s *Service) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.imports) == 0
}

func TestScrobbleLifecycle(t *testing.T) {
	s, f, d, u, items := setup(t)
	ctx := context.Background()
	if err := d.LinkSimkl(ctx, &db.SimklAccount{UserID: u.ID, AccessToken: "tok", RefreshToken: "rt", ExpiresAt: time.Now().Add(7 * 24 * time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}
	var clockMu sync.Mutex
	clock := time.Unix(1_700_000_000, 0)
	s.now = func() time.Time { clockMu.Lock(); defer clockMu.Unlock(); return clock }
	advance := func(d time.Duration) { clockMu.Lock(); clock = clock.Add(d); clockMu.Unlock() }
	ep := items["e2"]
	tick := func(pos float64, d time.Duration, watched bool) {
		advance(d)
		s.Progress(ctx, u, ep, pos, 1000, 0.85, watched, "Test")
	}
	tick(100, 0, false)              // start
	tick(110, 10*time.Second, false) // playing: nothing
	tick(110, 10*time.Second, false) // didn't move: pause
	tick(130, 60*time.Second, false) // moved: resume
	tick(860, 10*time.Second, true)  // crossed 85%: stop (marks watched)
	tick(900, 10*time.Second, false) // credits: nothing
	s.Stopped(u.ID, ep.ID)           // already scrobbled: nothing
	waitFor(t, func() bool { return len(f.got()) >= 4 })
	time.Sleep(50 * time.Millisecond)
	c := f.got()
	var paths []string
	for _, x := range c {
		paths = append(paths, x.Path)
	}
	if strings.Join(paths, ",") != "/scrobble/start,/scrobble/pause,/scrobble/start,/scrobble/stop" {
		t.Fatalf("calls = %v", paths)
	}
	stop := c[3]
	if !strings.Contains(stop.Query, "min_progress=85") || !strings.Contains(stop.Query, "app-name=wrentv") {
		t.Fatalf("stop query %q", stop.Query)
	}
	if stop.Body["progress"].(float64) != 86 {
		t.Fatalf("stop progress %v", stop.Body["progress"])
	}
	show := stop.Body["show"].(map[string]any)["ids"].(map[string]any)
	epi := stop.Body["episode"].(map[string]any)
	if show["imdb"] != "tt11280740" || show["tmdb"] != "95396" || epi["season"].(float64) != 1 || epi["number"].(float64) != 2 {
		t.Fatalf("stop body %v", stop.Body)
	}

	// A play that's abandoned is stopped (saved as paused on Simkl) after silence.
	s.Progress(ctx, u, items["movie"], 600, 6000, 0.85, false, "Test")
	advance(StopAfter)
	s.sweep()
	waitFor(t, func() bool { return len(f.got()) >= 6 })
	c = f.got()
	if c[4].Path != "/scrobble/start" || c[5].Path != "/scrobble/stop" || c[5].Body["progress"].(float64) != 10 {
		t.Fatalf("abandoned play calls %v %v", c[4], c[5])
	}

	// Marking by hand updates Simkl's history.
	s.Marked(ctx, u, items["show"], true)
	waitFor(t, func() bool { return len(f.got()) >= 7 })
	if c = f.got(); c[6].Path != "/sync/history" {
		t.Fatalf("mark call %v", c[6])
	}

	// Scrobbling off: nothing is sent.
	_ = d.SetSimklScrobble(ctx, u.ID, false)
	s.Progress(ctx, u, items["e3"], 10, 1000, 0.85, false, "Test")
	time.Sleep(100 * time.Millisecond)
	if n := len(f.got()); n != 7 {
		t.Fatalf("sent %d calls with scrobbling off", n)
	}
}

func TestLinkAndImport(t *testing.T) {
	s, _, d, u, items := setup(t)
	ctx := context.Background()
	p, err := s.LinkSimkl(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.UserCode != "ABCD-EFGH" || !strings.Contains(p.URLFull, "user_code") {
		t.Fatalf("pending %+v", p)
	}
	waitFor(t, func() bool {
		a, _ := d.GetSimkl(ctx, u.ID)
		return a != nil && a.ImportStatus == "done" && idle(s)
	})
	a, _ := d.GetSimkl(ctx, u.ID)
	if a.Username != "sam" || a.AccessToken != "tok" || a.ImportMovies != 1 || a.ImportEpisodes != 2 {
		t.Fatalf("account %+v", a)
	}
	for k, want := range map[string]bool{"movie": true, "e1": true, "e2": true, "e3": false} {
		ws, _ := d.GetWatchState(ctx, u.ID, items[k].ID)
		if got := ws != nil && ws.Watched; got != want {
			t.Errorf("%s watched = %v, want %v", k, got, want)
		}
	}
	if ws, _ := d.GetWatchState(ctx, u.ID, items["movie"].ID); ws.UpdatedAt != 1704164645 {
		t.Errorf("movie watched at %d", ws.UpdatedAt)
	}
	st, _ := s.SimklStatus(ctx, u.ID)
	if !st.Linked || st.Pending != nil || !st.Available {
		t.Fatalf("status %+v", st)
	}
}

func TestImportPausedAndMissingTitles(t *testing.T) {
	s, _, d, u, items := setup(t)
	ctx := context.Background()
	var mu sync.Mutex
	var added []string
	s.AddTitle = func(_ context.Context, userID, kind string, tmdbID int) (*db.Item, error) {
		mu.Lock()
		defer mu.Unlock()
		added = append(added, fmt.Sprintf("%s:%d", kind, tmdbID))
		return nil, nil
	}
	if _, err := s.LinkSimkl(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		a, _ := d.GetSimkl(ctx, u.ID)
		return a != nil && a.ImportStatus == "done" && idle(s)
	})
	// Where an episode the server has was paused.
	ws, _ := d.GetWatchState(ctx, u.ID, items["e3"].ID)
	if ws == nil || ws.Watched || ws.Position != 1200 || ws.Duration != 3000 || ws.UpdatedAt != 1709251200 {
		t.Fatalf("e3 progress %+v", ws)
	}
	// Titles the server lacks aren't added, but show as watched.
	if got, _ := d.ExternalWatched(ctx, u.ID, "movie", []int{5, 949}); !got[5] || got[949] {
		t.Fatalf("movies watched elsewhere %v", got)
	}
	if got, _ := d.ExternalWatched(ctx, u.ID, "show", []int{777}); !got[777] {
		t.Fatalf("shows watched elsewhere %v", got)
	}
	// Once added, they're marked watched and the marks are dropped.
	lib := items["movie"].LibraryID
	movie := &db.Item{LibraryID: lib, Kind: "movie", Title: "Not Here", TMDBID: 5, MatchKey: "nh"}
	show := &db.Item{LibraryID: lib, Kind: "show", Title: "Elsewhere", TMDBID: 777, MatchKey: "el"}
	for _, it := range []*db.Item{movie, show} {
		if err := d.InsertItem(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	ep := &db.Item{LibraryID: lib, Kind: "episode", ShowID: show.ID, ParentID: show.ID, Title: "Pilot", SeasonNumber: 1, EpisodeNumber: 1, MatchKey: "el1"}
	if err := d.InsertItem(ctx, ep); err != nil {
		t.Fatal(err)
	}
	if err := d.ApplyExternalWatched(ctx); err != nil {
		t.Fatal(err)
	}
	for _, it := range []*db.Item{movie, ep} {
		if ws, _ := d.GetWatchState(ctx, u.ID, it.ID); ws == nil || !ws.Watched {
			t.Errorf("%s not marked watched: %+v", it.Title, ws)
		}
	}
	var left int
	_ = d.QueryRowContext(ctx, `SELECT COUNT(*) FROM external_watched`).Scan(&left)
	if left != 1 { // episode 2 isn't on the server yet
		t.Fatalf("%d marks left", left)
	}

	// Paused titles the server lacks are added for Continue Watching, the
	// latest first, and resume once they're in.
	mu.Lock()
	if got := strings.Join(added, ","); got != "show:888,movie:5" {
		t.Fatalf("added %s", got)
	}
	mu.Unlock()
	// TMDB has no runtime for the episode: the show's is used.
	far := &db.Item{LibraryID: lib, Kind: "show", Title: "Far Away", TMDBID: 888, RuntimeMin: 40, MatchKey: "fa"}
	if err := d.InsertItem(ctx, far); err != nil {
		t.Fatal(err)
	}
	ep4 := &db.Item{LibraryID: lib, Kind: "episode", ShowID: far.ID, ParentID: far.ID, Title: "Four", SeasonNumber: 2, EpisodeNumber: 4, MatchKey: "fa24"}
	if err := d.InsertItem(ctx, ep4); err != nil {
		t.Fatal(err)
	}
	if err := d.ApplyExternalProgressFor(ctx, "show", 888); err != nil {
		t.Fatal(err)
	}
	if ws, _ := d.GetWatchState(ctx, u.ID, ep4.ID); ws == nil || ws.Watched || ws.Position != 1200 || ws.Duration != 2400 {
		t.Fatalf("paused episode %+v", ws)
	}
	// The movie was also watched to the end elsewhere: that wins.
	if err := d.ApplyExternalProgressFor(ctx, "movie", 5); err != nil {
		t.Fatal(err)
	}
	if ws, _ := d.GetWatchState(ctx, u.ID, movie.ID); ws == nil || !ws.Watched {
		t.Fatalf("movie %+v", ws)
	}
	_ = d.QueryRowContext(ctx, `SELECT COUNT(*) FROM external_progress`).Scan(&left)
	if left != 0 {
		t.Fatalf("%d pauses left", left)
	}
}

func TestSyncBringsInLaterPauses(t *testing.T) {
	s, f, d, u, items := setup(t)
	ctx := context.Background()
	if _, err := s.LinkSimkl(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		a, _ := d.GetSimkl(ctx, u.ID)
		return a != nil && a.ImportStatus == "done" && idle(s)
	})
	f.took()
	// Another app got further into episode 3 later on.
	f.mu.Lock()
	f.paused = "2024-05-02T00:00:00Z"
	f.playback = `[{"progress":60,"paused_at":"2024-05-02T00:00:00Z","type":"episode","episode":{"season":1,"episode":3},
		"show":{"title":"Severance","year":2022,"ids":{"imdb":"tt11280740"}}}]`
	f.mu.Unlock()
	s.syncSimkl(ctx, u.ID, 0)
	if ws, _ := d.GetWatchState(ctx, u.ID, items["e3"].ID); ws == nil || ws.Position != 1800 {
		t.Fatalf("e3 after sync %+v", ws)
	}
	if got := f.took(); got != "activities, playback" {
		t.Errorf("read %s", got)
	}
}
