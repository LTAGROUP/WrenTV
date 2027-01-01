package tracking

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/bingecat"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/mdblist"
)

// fakeAPI answers from a table of "METHOD /path" and notes what was posted.
type fakeAPI struct {
	mu    sync.Mutex
	reply map[string]string
	got   []string
	codes map[string]int
	check func(r *http.Request)
}

func (f *fakeAPI) serve(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		k := r.Method + " " + r.URL.Path
		if r.Method == http.MethodPost {
			q := ""
			if r.URL.RawQuery != "" {
				q = "?" + r.URL.RawQuery
			}
			f.got = append(f.got, r.URL.Path+q+" "+string(b))
		}
		if f.check != nil {
			f.check(r)
		}
		if c := f.codes[k]; c != 0 {
			w.WriteHeader(c)
		}
		if v, ok := f.reply[k]; ok {
			io.WriteString(w, v)
			return
		}
		io.WriteString(w, "{}")
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func (f *fakeAPI) posted(prefix string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, g := range f.got {
		if strings.HasPrefix(g, prefix) {
			out = append(out, g)
		}
	}
	return out
}

func sameJSON(t *testing.T, got, want string) {
	t.Helper()
	_, got, _ = strings.Cut(got, " ")
	var a, b any
	if json.Unmarshal([]byte(got), &a) != nil || json.Unmarshal([]byte(want), &b) != nil {
		t.Fatalf("not JSON: %s", got)
	}
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	if string(x) != string(y) {
		t.Fatalf("sent %s\nwant %s", x, y)
	}
}

func linked(t *testing.T, s *Service, d *db.DB, u *db.User, tracker string) *db.TrackerAccount {
	t.Helper()
	if _, err := s.Link(context.Background(), tracker, u.ID); err != nil {
		t.Fatal(err)
	}
	var a *db.TrackerAccount
	waitFor(t, func() bool {
		a, _ = d.GetTracker(context.Background(), tracker, u.ID)
		return a != nil && a.ImportStatus != "" && a.ImportStatus != "running"
	})
	if a.ImportStatus != "done" {
		t.Fatalf("import: %s", a.ImportStatus)
	}
	return a
}

func TestMDBList(t *testing.T) {
	s, _, d, u, items := setup(t)
	ctx := context.Background()
	f := &fakeAPI{reply: map[string]string{
		"POST /oauth/device-authorization/": `{"device_code":"dc","user_code":"AB-CD","verification_uri":"https://mdblist.com/d","verification_uri_complete":"https://mdblist.com/d?c=1","expires_in":300,"interval":5}`,
		"POST /oauth/token/":                `{"access_token":"tok","refresh_token":"rt","expires_in":2592000}`,
		"GET /user":                         `{"user_id":77,"username":"sam"}`,
		"GET /sync/watched":                 `{"movies":[{"id":949,"tmdb":949,"last_watched_at":"2024-01-02T03:04:05Z"},{"tmdb":5,"last_watched_at":"2024-01-01T00:00:00Z"}],"shows":[{"tmdb":95396,"last_watched_at":"2024-02-01T00:00:00Z","inprogress":true}],"episodes":[{"tmdb":1,"season":1,"episode":2,"show":95396,"last_watched_at":"2024-02-01T00:00:00Z"}],"pagination":{"next_cursor":null}}`,
		"GET /sync/playback":                `[{"progress":"40.00","paused_at":"2024-03-01T00:00:00Z","type":"episode","episode":{"season":1,"number":3},"show":{"title":"Severance","ids":{"tmdb":95396}}}]`,
		"GET /watchlist/items":              `{"movies":[{"id":949,"rank":1,"title":"Heat","imdb_id":"tt0113277","release_year":1995}],"shows":[]}`,
		"GET /lists/user":                   `[{"id":12,"name":"Noir","slug":"noir","items":2}]`,
		"GET /lists/12/items":               `{"movies":[{"id":1,"rank":2,"title":"B"}],"shows":[{"id":2,"rank":1,"title":"A"}]}`,
	}}
	s.MDBList = mdblist.New(func() string { return "cid" }, "v1")
	s.MDBList.Base = f.serve(t)
	if a := linked(t, s, d, u, db.MDBList); a.Username != "sam" {
		t.Fatalf("account %+v", a)
	}
	for _, k := range []string{"movie", "e2"} {
		if ws, _ := d.GetWatchState(ctx, u.ID, items[k].ID); ws == nil || !ws.Watched {
			t.Fatalf("%s wasn't imported: %+v", k, ws)
		}
	}
	if ws, _ := d.GetWatchState(ctx, u.ID, items["e3"].ID); ws == nil || ws.Position != 1200 {
		t.Fatalf("paused at %+v", ws)
	}
	if got, _ := d.ExternalWatched(ctx, u.ID, "movie", []int{5}); !got[5] {
		t.Fatal("a movie the server doesn't have wasn't kept")
	}
	waitFor(t, func() bool { return d.OnWatchlist(ctx, u.ID, items["movie"].ID) })

	s.Progress(ctx, u, items["e1"], 10, 3000, 0.9, false, "")
	s.Progress(ctx, u, items["e1"], 2800, 3000, 0.9, true, "")
	waitFor(t, func() bool { return len(f.posted("/scrobble/stop")) == 1 })
	stop := f.posted("/scrobble/stop")[0]
	if !strings.HasPrefix(stop, "/scrobble/stop?min_progress=90 ") {
		t.Fatalf("stop %s", stop)
	}
	sameJSON(t, stop, `{"progress":93.3,"show":{"ids":{"imdb":"tt11280740","tmdb":95396},"season":1,"episode":1},"app_name":"Wren TV","app_version":"1"}`)
	s.Marked(ctx, u, items["e2"], false)
	waitFor(t, func() bool { return len(f.posted("/sync/watched/remove")) == 1 })
	sameJSON(t, f.posted("/sync/watched/remove")[0], `{"shows":[{"ids":{"imdb":"tt11280740","tmdb":95396},"seasons":[{"number":1,"episodes":[{"number":2}]}]}]}`)

	ls, err := s.Lists(ctx, db.MDBList, u.ID)
	if err != nil || len(ls) != 2 || ls[1] != (UserList{Ref: "list:12", Name: "Noir", Count: 2}) {
		t.Fatalf("lists %+v %v", ls, err)
	}
	ts, err := s.ListTitles(ctx, db.MDBList, u.ID, "list:12", 10)
	if err != nil || len(ts) != 2 || ts[0].Title != "A" || ts[0].Movie || ts[1].TMDBID != 1 {
		t.Fatalf("titles %+v %v", ts, err)
	}
}

func TestBingecat(t *testing.T) {
	s, _, d, u, items := setup(t)
	ctx := context.Background()
	f := &fakeAPI{reply: map[string]string{
		"POST /oauth/device/code":                      `{"device_code":"dc","user_code":"ABCD","verification_url":"https://bingecat.com/link","verification_url_complete":"https://bingecat.com/link/ABCD","expires_in":600,"interval":5}`,
		"POST /oauth/token":                            `{"access_token":"tok","refresh_token":"rt","expires_in":604800}`,
		"GET /api/v1/profiles":                         `{"profiles":[{"id":4,"name":"Kid","is_main":false},{"id":3,"name":"Sam","is_main":true}]}`,
		"GET /api/v1/sync/watched/movies":              `[{"plays":1,"last_watched_at":"2024-01-02T03:04:05Z","type":"movie","movie":{"title":"Heat","year":1995,"ids":{"bingecat":1,"tmdb":949}}}]`,
		"GET /api/v1/sync/watched/shows":               `[{"plays":1,"type":"show","show":{"title":"Severance","year":2022,"ids":{"imdb":"tt11280740"}},"seasons":[{"number":1,"episodes":[{"number":1,"plays":1,"last_watched_at":"2024-02-01T00:00:00Z"}]}]}]`,
		"GET /api/v1/sync/watchlist/movies/added/desc": `[]`,
		"GET /api/v1/sync/watchlist/shows/added/desc":  `[{"rank":1,"listed_at":"2024-02-01T00:00:00Z","type":"show","show":{"title":"Severance","year":2022,"ids":{"tmdb":95396}}}]`,
		"GET /api/v1/profiles/3/lists":                 `{"lists":[{"ref":"internal:12","name":"Rainy day","item_count":1}]}`,
		"GET /api/v1/lists/internal:12/items":          `{"items":[{"position":1,"type":"movie","movie":{"title":"Knives Out","year":2019,"ids":{"imdb":"tt8946378","tmdb":546554}}}]}`,
	}}
	f.check = func(r *http.Request) {
		if r.Header.Get("bingecat-api-key") != "cid" || r.Header.Get("bingecat-api-version") != "1" {
			t.Errorf("%s: headers %v", r.URL.Path, r.Header)
		}
	}
	s.Bingecat = bingecat.New(func() string { return "cid" }, func() string { return "sec" }, "v1")
	s.Bingecat.Base = f.serve(t)
	if a := linked(t, s, d, u, db.Bingecat); a.Username != "Sam" {
		t.Fatalf("account %+v", a)
	}
	sameJSON(t, f.posted("/oauth/token")[0], `{"grant_type":"urn:ietf:params:oauth:grant-type:device_code","code":"dc","client_id":"cid","client_secret":"sec"}`)
	for _, k := range []string{"movie", "e1"} {
		if ws, _ := d.GetWatchState(ctx, u.ID, items[k].ID); ws == nil || !ws.Watched {
			t.Fatalf("%s wasn't imported: %+v", k, ws)
		}
	}
	waitFor(t, func() bool { return d.OnWatchlist(ctx, u.ID, items["show"].ID) })

	// Only what's watched is sent, once.
	s.Progress(ctx, u, items["e2"], 10, 3000, 0.9, false, "")
	s.Progress(ctx, u, items["e2"], 2800, 3000, 0.9, true, "")
	s.Stopped(u.ID, items["e2"].ID)
	waitFor(t, func() bool { return len(f.posted("/api/v1/sync/history")) == 1 })
	sameJSON(t, f.posted("/api/v1/sync/history")[0], `{"shows":[{"ids":{"tmdb":95396},"seasons":[{"number":1,"episodes":[{"number":2}]}]}]}`)

	ls, err := s.Lists(ctx, db.Bingecat, u.ID)
	if err != nil || len(ls) != 2 || ls[1].Ref != "list:internal:12" {
		t.Fatalf("lists %+v %v", ls, err)
	}
	ts, err := s.ListTitles(ctx, db.Bingecat, u.ID, "list:internal:12", 10)
	if err != nil || len(ts) != 1 || !ts[0].Movie || ts[0].TMDBID != 546554 {
		t.Fatalf("titles %+v %v", ts, err)
	}
}

func TestBingecatPoll(t *testing.T) {
	for code, want := range map[int]error{429: bingecat.ErrSlowDown, 404: bingecat.ErrExpired, 410: bingecat.ErrExpired, 418: bingecat.ErrDenied} {
		f := &fakeAPI{codes: map[string]int{"POST /oauth/token": code}, reply: map[string]string{"POST /oauth/token": `{"error":"x"}`}}
		c := bingecat.New(func() string { return "cid" }, nil, "v1")
		c.Base = f.serve(t)
		if _, err := c.PollDevice(context.Background(), "dc"); err != want {
			t.Errorf("%d: %v, want %v", code, err, want)
		}
	}
	f := &fakeAPI{codes: map[string]int{"POST /oauth/token": 400}, reply: map[string]string{"POST /oauth/token": `{"error":"authorization_pending"}`}}
	c := bingecat.New(func() string { return "cid" }, nil, "v1")
	c.Base = f.serve(t)
	if _, err := c.PollDevice(context.Background(), "dc"); err != bingecat.ErrPending {
		t.Errorf("pending: %v", err)
	}
}

// Two calls that find the token rejected at once must not both use the
// refresh token: BingeCat's works once.
func TestRenewOnce(t *testing.T) {
	s, _, d, u, _ := setup(t)
	ctx := context.Background()
	f := &fakeAPI{reply: map[string]string{"POST /oauth/token": `{"access_token":"new","refresh_token":"rt2","expires_in":604800}`}}
	s.Bingecat = bingecat.New(func() string { return "cid" }, nil, "v1")
	s.Bingecat.Base = f.serve(t)
	if err := d.LinkTracker(ctx, db.Bingecat, &db.TrackerAccount{UserID: u.ID, AccessToken: "old", RefreshToken: "rt"}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			call, err := s.account(ctx, db.Bingecat, u.ID)
			if err != nil {
				t.Error(err)
				return
			}
			if err := call(func(access string) error {
				if access == "old" {
					return bingecat.ErrUnauthorized
				}
				return nil
			}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := len(f.posted("/oauth/token")); n > 1 {
		t.Fatalf("refreshed %d times", n)
	}
	if a, _ := d.GetTracker(ctx, db.Bingecat, u.ID); a.AccessToken != "new" || a.RefreshToken != "rt2" {
		t.Fatalf("saved %+v", a)
	}
}

func TestSimklWatchlistCalls(t *testing.T) {
	s, _, d, u, _ := setup(t)
	link(t, d, u, db.Simkl)
	f := &fakeAPI{reply: map[string]string{
		"GET /sync/activities":      `{"all":"x"}`,
		"GET /sync/playback":        `[]`,
		"GET /sync/all-items/shows": `{"shows":[{"status":"plantowatch","added_to_watchlist_at":"2024-02-01T00:00:00Z","watched_episodes_count":0,"show":{"title":"A","ids":{"simkl":7,"tmdb":"70"}}},{"status":"plantowatch","watched_episodes_count":3,"show":{"title":"B","ids":{"simkl":8,"tmdb":"80"}}}]}`,
		"GET /sync/all-items/anime": `{"anime":[{"status":"plantowatch","anime_type":"movie","show":{"title":"C","ids":{"simkl":9,"tmdb":"90"}}}]}`,
	}}
	s.Simkl.Base = f.serve(t)
	tr := simklTracker{s.Simkl}
	call := func(fn func(string) error) error { return fn("tok") }
	lib, _, _, err := s.readSimkl(context.Background(), u.ID, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	l := lib.watchlist()
	if err != nil || len(l) != 3 || l[0].own != "7" || !l[1].started || l[2].kind != "movie" || len(lib.elsewhere()) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	if err := tr.dropListed(context.Background(), call, l); err != nil {
		t.Fatal(err)
	}
	// B has history, which removing it would delete.
	sameJSON(t, f.posted("/sync/history/remove")[0], `{"movies":[{"ids":{"simkl":"9"}}],"shows":[{"ids":{"simkl":"7"}}]}`)
	if err := tr.addListed(context.Background(), call, []db.TitleRef{{Kind: "movie", TMDBID: 949, IMDBID: "tt1"}}); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, f.posted("/sync/add-to-list")[0], `{"movies":[{"ids":{"tmdb":"949","imdb":"tt1"},"to":"plantowatch"}]}`)
	if !slices.Contains(db.Trackers, db.MDBList) {
		t.Fatal("MDBList isn't a tracker")
	}
}
