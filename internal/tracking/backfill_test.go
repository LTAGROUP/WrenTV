package tracking

import (
	"context"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/bingecat"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/mdblist"
	"github.com/LTAGROUP/wrentv/internal/simkl"
	"github.com/LTAGROUP/wrentv/internal/trakt"
)

const watchedOn = 1_700_000_000 // 2023-11-14T22:13:20Z

// watchedBefore marks titles watched on watchedOn, before any link.
func watchedBefore(t *testing.T, d *db.DB, u *db.User, its ...*db.Item) {
	t.Helper()
	m := map[string]int64{}
	for _, it := range its {
		m[it.ID] = watchedOn
	}
	if _, err := d.ImportWatched(context.Background(), u.ID, m); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, d *db.DB, u *db.User, tracker string) {
	t.Helper()
	if err := d.LinkTracker(context.Background(), tracker, &db.TrackerAccount{UserID: u.ID, AccessToken: "tok"}); err != nil {
		t.Fatal(err)
	}
}

// sentTo is what was posted to exactly this path.
func sentTo(f *fakeAPI, path string) []string {
	return append(f.posted(path+" "), f.posted(path+"?")...)
}

// Each tracker gets what it doesn't have, dated, and only once.
func TestSendsEarlierWatches(t *testing.T) {
	for _, c := range []struct {
		tracker, path, want string
		reply               map[string]string
		use                 func(s *Service, base string)
	}{
		{db.Simkl, "/sync/history", `{"movies":[{"title":"Heat","year":1995,"ids":{"tmdb":"949"},"watched_at":"2023-11-14T22:13:20Z"}],"shows":[{"title":"Severance","year":2022,"ids":{"tmdb":"95396","imdb":"tt11280740"},"seasons":[{"number":1,"episodes":[{"number":2,"watched_at":"2023-11-14T22:13:20Z"}]}]}]}`,
			map[string]string{"GET /sync/activities": `{"all":"x"}`, "GET /sync/playback": `[]`,
				"GET /sync/all-items/shows": `{"shows":[{"status":"watching","show":{"title":"Severance","year":2022,"ids":{"imdb":"tt11280740"}},"seasons":[{"number":1,"episodes":[{"number":1}]}]}]}`},
			func(s *Service, base string) { s.Simkl.Base = base }},
		{db.Trakt, "/sync/history", `{"movies":[{"title":"Heat","year":1995,"ids":{"tmdb":949},"watched_at":"2023-11-14T22:13:20Z"}],"shows":[{"title":"Severance","year":2022,"ids":{"tmdb":95396,"imdb":"tt11280740"},"seasons":[{"number":1,"episodes":[{"number":2,"watched_at":"2023-11-14T22:13:20Z"}]}]}]}`,
			map[string]string{"GET /sync/last_activities": `{"all":"x"}`, "GET /sync/watched/movies": `[]`, "GET /sync/playback": `[]`, "GET /sync/watchlist": `[]`,
				"GET /sync/watched/shows": `[{"show":{"title":"Severance","year":2022,"ids":{"tmdb":95396}},"seasons":[{"number":1,"episodes":[{"number":1}]}]}]`},
			func(s *Service, base string) {
				s.Trakt = trakt.New(func() string { return "cid" }, func() string { return "sec" }, "v1")
				s.Trakt.Base = base
			}},
		{db.MDBList, "/sync/watched", `{"movies":[{"ids":{"tmdb":949},"watched_at":"2023-11-14T22:13:20Z"}],"shows":[{"ids":{"tmdb":95396,"imdb":"tt11280740"},"seasons":[{"number":1,"episodes":[{"number":2,"watched_at":"2023-11-14T22:13:20Z"}]}]}]}`,
			map[string]string{"GET /sync/watched": `{"episodes":[{"show":95396,"season":1,"episode":1}]}`, "GET /sync/playback": `[]`},
			func(s *Service, base string) {
				s.MDBList = mdblist.New(func() string { return "cid" }, "v1")
				s.MDBList.Base = base
			}},
		{db.Bingecat, "/api/v1/sync/history", `{"movies":[{"ids":{"tmdb":949},"watched_at":"2023-11-14T22:13:20Z"}],"episodes":[{"show":{"ids":{"tmdb":95396}},"season":1,"number":2,"watched_at":"2023-11-14T22:13:20Z"}]}`,
			map[string]string{"GET /api/v1/sync/watched/movies": `[]`,
				"GET /api/v1/sync/watched/shows":               `[{"show":{"title":"Severance","ids":{"tmdb":95396}},"seasons":[{"number":1,"episodes":[{"number":1}]}]}]`,
				"GET /api/v1/sync/watchlist/movies/added/desc": `[]`, "GET /api/v1/sync/watchlist/shows/added/desc": `[]`},
			func(s *Service, base string) {
				s.Bingecat = bingecat.New(func() string { return "cid" }, func() string { return "sec" }, "v1")
				s.Bingecat.Base = base
			}},
	} {
		t.Run(c.tracker, func(t *testing.T) {
			s, _, d, u, items := setup(t)
			ctx := context.Background()
			watchedBefore(t, d, u, items["movie"], items["e1"], items["e2"])
			f := &fakeAPI{reply: c.reply, codes: map[string]int{"POST " + c.path: 503}}
			c.use(s, f.serve(t))
			link(t, d, u, c.tracker)
			sync := func() {
				if c.tracker == db.Simkl {
					s.syncSimkl(ctx, u.ID, 0)
				} else {
					s.syncOne(ctx, s.tracker(c.tracker), u.ID)
				}
			}

			// Sending what they watch is off: nothing goes.
			d.SetTrackerScrobble(ctx, c.tracker, u.ID, false)
			sync()
			if n := len(sentTo(f, c.path)); n != 0 {
				t.Fatalf("sent %d with sending off", n)
			}
			d.SetTrackerScrobble(ctx, c.tracker, u.ID, true)

			// The tracker is down: it's tried again at the next sync.
			sync()
			if a, _ := d.GetTracker(ctx, c.tracker, u.ID); a.HistorySent {
				t.Fatal("noted as sent though it failed")
			}
			f.mu.Lock()
			f.codes, f.got = nil, nil
			f.mu.Unlock()
			sync()
			got := sentTo(f, c.path)
			if len(got) != 1 {
				t.Fatalf("sent %v", got)
			}
			sameJSON(t, got[0], c.want)

			// Never again, though the tracker still doesn't list it.
			s.mu.Lock()
			s.synced = map[string]syncState{}
			s.mu.Unlock()
			sync()
			if got := sentTo(f, c.path); len(got) != 1 {
				t.Fatalf("sent again: %v", got)
			}
			// Linked again, it may be another account.
			link(t, d, u, c.tracker)
			if a, _ := d.GetTracker(ctx, c.tracker, u.ID); a.HistorySent {
				t.Fatal("a new link counts as sent")
			}
		})
	}
}

// Linking itself sends it, along with the import.
func TestLinkSendsEarlierWatches(t *testing.T) {
	s, f, d, u, items := setup(t)
	watchedBefore(t, d, u, items["movie"], items["e1"], items["e3"])
	linked(t, s, d, u, db.Simkl)
	waitFor(t, func() bool { return idle(s) })
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.Path != "/sync/history" {
			continue
		}
		n++
		shows, _ := c.Body["shows"].([]any)
		// Heat and episode 1 are on Simkl already.
		if c.Body["movies"] != nil || len(shows) != 1 {
			t.Fatalf("sent %v", c.Body)
		}
		eps := shows[0].(map[string]any)["seasons"].([]any)[0].(map[string]any)["episodes"].([]any)
		if len(eps) != 1 || eps[0].(map[string]any)["number"] != 3.0 {
			t.Fatalf("episodes %v", eps)
		}
	}
	if n != 1 {
		t.Fatalf("%d calls", n)
	}
}

func TestNotThere(t *testing.T) {
	ref := func(id int) extRef { return extRef{tmdb: id} }
	here := history{
		movies: []watchedTitle{{ref: ref(1)}, {ref: extRef{tmdb: 2, title: "Heat ", year: 1995}}},
		shows: []watchedTitle{{ref: ref(1), eps: []watchedEp{{1, 1, 0}, {2, 1, 0}}},
			{ref: ref(2), eps: []watchedEp{{1, 1, 0}}}},
	}
	there := history{
		movies: []watchedTitle{{ref: extRef{imdb: "tt9", title: "heat", year: 1995}}},
		// Listed twice, and one finished without its episodes.
		shows: []watchedTitle{{ref: ref(1), eps: []watchedEp{{1, 1, 0}}}, {ref: ref(1), eps: []watchedEp{{3, 1, 0}}}, {ref: ref(2), completed: true}},
	}
	got := notThere(here, there)
	if len(got.movies) != 1 || got.movies[0].ref.tmdb != 1 || len(got.shows) != 1 || len(got.shows[0].eps) != 1 || got.shows[0].eps[0].season != 2 {
		t.Fatalf("%+v", got)
	}
}

func TestHistoryBatches(t *testing.T) {
	var h history
	for i := range 150 {
		h.movies = append(h.movies, watchedTitle{ref: extRef{tmdb: i + 1}})
	}
	long := watchedTitle{ref: extRef{tmdb: 1}}
	for i := range 1000 {
		long.eps = append(long.eps, watchedEp{1, i + 1, 0})
	}
	h.shows = []watchedTitle{long}
	movies, next := 0, 1
	for _, b := range h.batches() {
		m, e := b.plays()
		if m+e == 0 || m+e > maxSendPlays || len(b.movies)+len(b.shows) > maxSendTitles {
			t.Fatalf("a batch of %d movies and %d episodes", m, e)
		}
		movies += m
		for _, w := range b.shows {
			for _, ep := range w.eps {
				if ep.number != next {
					t.Fatalf("episode %d, want %d", ep.number, next)
				}
				next++
			}
		}
	}
	if movies != 150 || next != 1001 {
		t.Fatalf("%d movies, %d episodes", movies, next-1)
	}
	if (history{}).batches() != nil {
		t.Fatal("nothing made a batch")
	}
}

func TestTurnedDown(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{&simkl.StatusError{Code: 400, Body: `{"error":"rate_limit"}`}, false},
		{&simkl.StatusError{Code: 400, Body: `{"error":"empty_field"}`}, true},
		{&trakt.StatusError{Code: 429}, false},
		{&mdblist.StatusError{Code: 502}, false},
		{&bingecat.StatusError{Code: 413}, true},
		{context.DeadlineExceeded, false},
		{nil, false},
	} {
		if turnedDown(c.err) != c.want {
			t.Errorf("%v: want %v", c.err, c.want)
		}
	}
}

func init() { sendPause = time.Millisecond }
