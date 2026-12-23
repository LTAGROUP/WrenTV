package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/auth"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/streaming"
)

// contentTMDB answers from a table by path (and "path?query" for searches);
// anything else is empty, so nothing ever goes to the network.
type contentTMDB struct {
	paths map[string]string
	panic string // a path whose lookup crashes
}

func (c contentTMDB) CacheGet(_ context.Context, key string, _ int64) ([]byte, bool) {
	path, query, _ := strings.Cut(strings.TrimPrefix(key, "tmdb:"), "?")
	if c.panic != "" && path == c.panic {
		panic("boom")
	}
	for k, v := range c.paths {
		p, q, _ := strings.Cut(k, "?")
		if p == path && (q == "" || strings.Contains(query, q)) {
			return []byte(v), true
		}
	}
	return []byte(`{}`), true
}

func (contentTMDB) CachePut(context.Context, string, []byte) {}

type contentFixture struct {
	t                    *testing.T
	ctx                  context.Context
	d                    *db.DB
	s                    *Server
	mux                  chi.Router
	owner, kid           *db.User
	films, shows, secret *db.Library
	items                map[string]*db.Item
}

func dayFrom(n int) string { return time.Now().AddDate(0, 0, n).Format(time.DateOnly) }

func newContentFixture(t *testing.T, tm contentTMDB) *contentFixture {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	f := &contentFixture{t: t, ctx: ctx, d: d, items: map[string]*db.Item{}}
	f.owner = &db.User{Username: "owner", IsAdmin: true, AllowDownloads: -1, MaxStreams: -1, MaxDownloads: -1}
	f.kid = &db.User{Username: "kid", AllowDownloads: -1, MaxStreams: -1, MaxDownloads: -1}
	for _, u := range []*db.User{f.owner, f.kid} {
		if err := d.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	lib := func(name, kind string) *db.Library {
		l := &db.Library{Name: name, Type: kind, Paths: []string{t.TempDir()}}
		if err := d.CreateLibrary(ctx, l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	f.films, f.shows, f.secret = lib("Films", "movies"), lib("TV", "shows"), lib("Grown-ups", "movies")
	if err := d.SetLibraryAccess(ctx, f.kid.ID, []string{f.films.ID, f.shows.ID}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	client := tmdb.New("key", "en-GB", tm)
	f.s = &Server{Cfg: cfg, DB: d, TMDB: client, Streaming: streaming.New(streaming.Deps{Cfg: cfg, DB: d, TMDB: client})}
	f.mux = chi.NewRouter()
	f.s.routesContentAdmin(f.mux)
	f.mux.Get("/api/calendar", f.s.handleCalendar)
	f.mux.Get("/api/collections", f.s.handleCollections)
	f.mux.Post("/api/collections", f.s.handleCreateCollection)
	f.mux.Patch("/api/collections/{id}", f.s.handleUpdateCollection)
	f.mux.Get("/api/collections/{id}", f.s.handleCollection)
	f.mux.Get("/api/libraries/{id}/rows", f.s.handleLibraryRows)
	f.mux.Get("/api/layouts/{scope}", f.s.handleLayout)
	f.mux.Get("/api/layouts/{scope}/config", f.s.handleLayoutConfig)
	f.mux.Put("/api/layouts/{scope}", f.s.handleSetLayout)
	return f
}

func (f *contentFixture) item(lib *db.Library, it *db.Item) *db.Item {
	f.t.Helper()
	it.LibraryID, it.MatchKey = lib.ID, it.Title
	if it.Kind == "" {
		it.Kind = "movie"
	}
	if err := f.d.InsertItem(f.ctx, it); err != nil {
		f.t.Fatal(err)
	}
	f.items[it.Title] = it
	if it.Kind != "show" {
		if err := f.d.InsertFile(f.ctx, &db.MediaFile{ItemID: it.ID, LibraryID: lib.ID, Path: "/media/" + it.ID + ".mkv"}); err != nil {
			f.t.Fatal(err)
		}
	}
	return it
}

// do calls a route as a user and decodes a 2xx reply into out.
func (f *contentFixture) do(u *db.User, method, path, body string, out any) (int, string) {
	f.t.Helper()
	role := "user"
	var libs []string
	if u == f.owner {
		role = "owner"
	} else {
		libs, _ = f.d.LibraryAccess(f.ctx, u.ID)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), principalKey, &auth.Principal{User: u, Role: role, LibraryIDs: libs}))
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, req)
	if out != nil && w.Code < 300 {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			f.t.Fatal(err, w.Body.String())
		}
	}
	return w.Code, w.Body.String()
}

func (f *contentFixture) must(u *db.User, method, path, body string, out any) string {
	f.t.Helper()
	code, got := f.do(u, method, path, body, out)
	if code >= 300 {
		f.t.Fatalf("%s %s: %d %s", method, path, code, got)
	}
	return got
}

func calendarFixture(t *testing.T) *contentFixture {
	tm := contentTMDB{paths: map[string]string{
		"/tv/1": `{"status":"Returning Series","last_episode_to_air":{"season_number":1},"next_episode_to_air":{"season_number":1}}`,
		"/tv/1/season/1": fmt.Sprintf(`{"season_number":1,"episodes":[
			{"season_number":1,"episode_number":1,"name":"One","air_date":"%s","runtime":50,"vote_average":8},
			{"season_number":1,"episode_number":2,"name":"Two","air_date":"%s"},
			{"season_number":1,"episode_number":3,"name":"Three","air_date":"%s"},
			{"season_number":1,"episode_number":4,"name":"Four","air_date":"%s"}]}`, dayFrom(-3), dayFrom(0), dayFrom(4), dayFrom(8)),
		"/movie/10": fmt.Sprintf(`{"id":10,"title":"Home","release_date":"%s","runtime":100,"release_dates":{"results":[
			{"iso_3166_1":"US","release_dates":[{"type":4,"release_date":"%sT00:00:00Z"}]},
			{"iso_3166_1":"GB","release_dates":[{"type":3,"release_date":"%sT00:00:00Z","certification":"15"},{"type":4,"release_date":"%sT00:00:00Z"}]}]}}`,
			dayFrom(-60), dayFrom(1), dayFrom(-60), dayFrom(5)),
		"/movie/11": fmt.Sprintf(`{"id":11,"title":"Cinema","release_date":"%s"}`, dayFrom(2)),
		"/movie/12": fmt.Sprintf(`{"id":12,"title":"Locked","release_date":"%s"}`, dayFrom(2)),
	}}
	f := newContentFixture(t, tm)
	show := f.item(f.shows, &db.Item{Kind: "show", Title: "Serial", TMDBID: 1, AirDate: dayFrom(-3), ContentRating: "TV-14"})
	f.item(f.shows, &db.Item{Kind: "episode", Title: "One", ShowID: show.ID, ParentID: show.ID, SeasonNumber: 1, EpisodeNumber: 1, AirDate: dayFrom(-3)})
	f.item(f.films, &db.Item{Title: "Home", TMDBID: 10, AirDate: dayFrom(-60)})
	f.item(f.films, &db.Item{Title: "Cinema", TMDBID: 11, AirDate: dayFrom(2)})
	f.item(f.secret, &db.Item{Title: "Locked", TMDBID: 12, AirDate: dayFrom(2)})
	if err := f.d.SetWatched(f.ctx, f.kid.ID, f.items["One"].ID, true); err != nil {
		t.Fatal(err)
	}
	return f
}

type calendarReply struct {
	Episodes []calendarEntry  `json:"episodes"`
	Entries  []calendarEntry  `json:"entries"`
	Viewers  []calendarViewer `json:"viewers"`
}

func entryTitles(es []calendarEntry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Title)
	}
	return out
}

func findEntry(es []calendarEntry, title string) calendarEntry {
	for _, e := range es {
		if e.Title == title {
			return e
		}
	}
	return calendarEntry{}
}

func TestCalendarOldAndNewCallers(t *testing.T) {
	f := calendarFixture(t)

	// An app that sends nothing gets what it always did: episodes only.
	var old map[string]json.RawMessage
	f.must(f.kid, "GET", "/api/calendar", "", &old)
	if len(old) != 3 || old["from"] == nil || old["to"] == nil || old["episodes"] == nil {
		t.Fatalf("old reply keys changed: %v", old)
	}
	var eps []map[string]any
	_ = json.Unmarshal(old["episodes"], &eps)
	if len(eps) != 4 {
		t.Fatalf("episodes: %v", eps)
	}
	for _, key := range []string{"date", "show", "seasonNumber", "episodeNumber", "title", "watched", "watching", "upNext"} {
		if _, ok := eps[0][key]; !ok {
			t.Errorf("old field %q is gone: %v", key, eps[0])
		}
	}
	if _, ok := eps[0]["viewers"]; ok {
		t.Error("a viewer was told who watches")
	}

	var got calendarReply
	f.must(f.kid, "GET", "/api/calendar?movies=library&viewer="+f.owner.ID, "", &got)
	want := []string{"One", "Two", "Cinema", "Three", "Home", "Four"}
	if !slices.Equal(entryTitles(got.Entries), want) {
		t.Fatalf("entries %v, want %v (no Locked: no access)", entryTitles(got.Entries), want)
	}
	one, two, three, four := got.Entries[0], got.Entries[1], got.Entries[3], got.Entries[5]
	if one.State != "available" || !one.Watched || !slices.Contains(one.Badges, "seriesPremiere") || one.Runtime != 50 ||
		one.ContentRating != "TV-14" || !slices.Contains(one.Reasons, "watching") || len(one.Viewers) != 0 {
		t.Errorf("first episode: %+v", one)
	}
	if two.State != "today" || three.State != "upcoming" || !slices.Contains(four.Badges, "finale") {
		t.Errorf("states: %q %q %v", two.State, three.State, four.Badges)
	}
	home := findEntry(got.Entries, "Home")
	if home.Kind != "movie" || home.Release != "digital" || home.Date != dayFrom(5) || home.ContentRating != "15" || home.Theatrical {
		t.Errorf("the region's digital date wins: %+v", home)
	}
	if c := findEntry(got.Entries, "Cinema"); !c.Theatrical || c.Release != "theatrical" {
		t.Errorf("no home date is known: %+v", c)
	}
	if len(got.Episodes) != 4 {
		t.Errorf("movies must stay out of episodes: %v", entryTitles(got.Episodes))
	}

	f.must(f.kid, "GET", "/api/calendar?types=movies", "", &got)
	if len(got.Episodes) != 0 || !slices.Equal(entryTitles(got.Entries), []string{"Cinema", "Home"}) {
		t.Errorf("movies only: %v", entryTitles(got.Entries))
	}
	if code, _ := f.do(f.kid, "GET", "/api/calendar?types=books", "", nil); code != 400 {
		t.Errorf("bad types: %d", code)
	}
}

func TestAdminCalendarHouseholdAndArr(t *testing.T) {
	f := calendarFixture(t)
	air := time.Now().AddDate(0, 0, 4)
	f.s.ArrCalendar = func(context.Context, time.Time, time.Time) ([]ArrRelease, error) {
		return []ArrRelease{
			{Kind: "episode", Source: "sonarr", Title: "Serial", TMDBID: 1, SeasonNumber: 1, EpisodeNumber: 3, AirAt: air},
			{Kind: "episode", Source: "sonarr", Title: "Elsewhere", SeasonNumber: 2, EpisodeNumber: 1, EpisodeTitle: "Back", Date: dayFrom(6)},
		}, nil
	}
	var got calendarReply
	f.must(f.owner, "GET", "/api/admin/calendar?from="+dayFrom(-7)+"&to="+dayFrom(30), "", &got)
	if len(got.Viewers) != 2 {
		t.Fatalf("viewers: %+v", got.Viewers)
	}
	one := findEntry(got.Entries, "One")
	if len(one.Viewers) != 1 || one.Viewers[0].ID != f.kid.ID || !one.Watched {
		t.Errorf("the kid follows it and has watched it: %+v", one)
	}
	if e := findEntry(got.Entries, "Three"); e.AirAt == "" || e.Source != "sonarr" {
		t.Errorf("Sonarr's air time: %+v", e)
	}
	if e := findEntry(got.Entries, "Back"); e.ShowTitle != "Elsewhere" || e.Source != "sonarr" {
		t.Errorf("Sonarr's own entry: %+v", e)
	}
	if findEntry(got.Entries, "Locked").Title == "" {
		t.Error("the household includes what only the admin can see")
	}
	f.must(f.owner, "GET", "/api/admin/calendar?viewer="+f.kid.ID, "", &got)
	if findEntry(got.Entries, "Locked").Title != "" || findEntry(got.Entries, "Back").Title != "" {
		t.Errorf("one viewer's calendar: %v", entryTitles(got.Entries))
	}
	var mine calendarReply
	f.must(f.kid, "GET", "/api/calendar?types=all", "", &mine)
	if findEntry(mine.Entries, "Back").Title != "" {
		t.Error("a viewer was shown what Sonarr tracks outside their library")
	}
	for path, want := range map[string]int{
		"/api/admin/calendar?viewer=nobody":                     404,
		"/api/admin/calendar?from=2026-01-01&to=2026-06-01":     400,
		"/api/admin/calendar?movies=popular&tz=America/Chicago": 200,
	} {
		if code, body := f.do(f.owner, "GET", path, "", nil); code != want {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
}

func TestCalendarSurvivesCrashAndCaches(t *testing.T) {
	f := calendarFixture(t)
	f.s.TMDB = tmdb.New("key", "en-GB", contentTMDB{panic: "/movie/11", paths: map[string]string{
		"/movie/10": fmt.Sprintf(`{"id":10,"title":"Home","release_date":"%s"}`, dayFrom(1))}})
	var got calendarReply
	f.must(f.kid, "GET", "/api/calendar?types=movies", "", &got)
	if !slices.Equal(entryTitles(got.Entries), []string{"Home"}) {
		t.Fatalf("one bad title must only drop itself: %v", entryTitles(got.Entries))
	}
	if _, ok := f.d.CacheGet(f.ctx, "cal:movie:GB:10", 60); !ok {
		t.Error("release dates weren't remembered")
	}
}

// restricted makes a smart collection on Home and in Films, for the owner only.
func restricted(f *contentFixture) db.Collection {
	f.item(f.films, &db.Item{Title: "Alpha", TMDBID: 1, RuntimeMin: 20, Genres: []string{"Drama"}})
	f.item(f.films, &db.Item{Title: "Beta", TMDBID: 2, RuntimeMin: 120, Genres: []string{"Horror"}})
	var c db.Collection
	f.must(f.owner, "POST", "/api/collections", `{"name":"Private","kind":"smart","showOnHome":true,"showInLibrary":true,
		"libraryId":"`+f.films.ID+`","options":{"audience":{"mode":"only","userIds":["`+f.owner.ID+`"]}}}`, &c)
	return c
}

func TestCollectionAudience(t *testing.T) {
	f := newContentFixture(t, contentTMDB{})
	c := restricted(f)

	seen := func(u *db.User) (list, byID, rows, home, homeRows, page bool) {
		var all []db.Collection
		f.must(u, "GET", "/api/collections", "", &all)
		list = slices.ContainsFunc(all, func(x db.Collection) bool { return x.ID == c.ID })
		code, _ := f.do(u, "GET", "/api/collections/"+c.ID, "", nil)
		byID = code == 200
		var lr []any
		f.must(u, "GET", "/api/libraries/"+f.films.ID+"/rows", "", &lr)
		rows = len(lr) > 0
		libs, _ := f.d.LibraryAccess(f.ctx, u.ID)
		role := "user"
		if u == f.owner {
			role, libs = "owner", nil
		}
		r := httptest.NewRequest("GET", "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), principalKey, &auth.Principal{User: u, Role: role, LibraryIDs: libs}))
		home = len(f.s.homeCollections(f.ctx, r)) > 0
		homeRows = len(f.s.homeCollectionRows(f.ctx, r)) > 0
		var p struct {
			Rows []layoutRow `json:"rows"`
		}
		f.must(u, "GET", "/api/layouts/home", "", &p)
		page = slices.ContainsFunc(p.Rows, func(x layoutRow) bool { return x.ID == "collection:"+c.ID })
		return
	}
	if a, b, c, d, e, g := seen(f.kid); a || b || c || d || e || g {
		t.Errorf("the kid saw a restricted collection: list %v id %v rows %v home %v discover %v layout %v", a, b, c, d, e, g)
	}
	if a, b, c, d, e, g := seen(f.owner); !(a && b && c && d && e && g) {
		t.Errorf("the owner lost it: list %v id %v rows %v home %v discover %v layout %v", a, b, c, d, e, g)
	}
	// Excluding rather than including, and the admin's own rows obey it too.
	f.must(f.owner, "PATCH", "/api/collections/"+c.ID, `{"options":{"audience":{"mode":"except","userIds":["`+f.owner.ID+`"]}}}`, nil)
	if _, byID, rows, home, _, page := seen(f.owner); !byID || rows || home || page {
		t.Errorf("an excluded admin manages it but has no row: id %v rows %v home %v page %v", byID, rows, home, page)
	}
	body := f.must(f.kid, "GET", "/api/collections/"+c.ID, "", nil)
	if strings.Contains(body, "audience") || strings.Contains(body, f.owner.ID) {
		t.Errorf("a viewer was told who it's for: %s", body)
	}
}

func TestCollectionExclusionsAndWatchOrder(t *testing.T) {
	f := newContentFixture(t, contentTMDB{})
	restricted(f)
	f.item(f.films, &db.Item{Title: "Gamma", TMDBID: 3, RuntimeMin: 30, Genres: []string{"Drama"}})
	titles := func(rules, options string) []string {
		var c db.Collection
		f.must(f.owner, "POST", "/api/collections", `{"name":"x","kind":"smart","sort":"title","rules":`+rules+`,"options":`+options+`}`, &c)
		var out struct {
			Items []*db.Item `json:"items"`
		}
		f.must(f.owner, "GET", "/api/collections/"+c.ID, "", &out)
		var page struct {
			Total int `json:"total"`
		}
		f.must(f.owner, "GET", "/api/collections/"+c.ID+"?limit=40", "", &page)
		if page.Total != len(out.Items) {
			t.Errorf("paged total %d, whole %d", page.Total, len(out.Items))
		}
		var names []string
		for _, it := range out.Items {
			names = append(names, it.Title)
		}
		return names
	}
	if got := titles(`{}`, `{"exclude":{"items":["movie:1"],"genres":["Horror"]}}`); !slices.Equal(got, []string{"Gamma"}) {
		t.Errorf("exclusions: %v", got)
	}
	if got := titles(`{"maxMinutes":40}`, `{}`); !slices.Equal(got, []string{"Alpha", "Gamma"}) {
		t.Errorf("short films: %v", got)
	}
	watched, fresh := &db.Item{Title: "a", Progress: &db.WatchState{Watched: true}}, &db.Item{Title: "b"}
	c := &db.Collection{Options: &db.CollectionOptions{WatchOrder: true}}
	if got := startAtUpNext(c, []*db.Item{watched, fresh}); got[0] != fresh || got[1] != watched {
		t.Error("watch order starts at the first unwatched")
	}
	for _, bad := range []string{`{"refreshHours":-1}`, `{"audience":{"mode":"some"}}`, `{"sources":[{"source":"anilist","sourceRef":"trending"}]}`} {
		if code, _ := f.do(f.owner, "POST", "/api/collections", `{"name":"x","kind":"smart","options":`+bad+`}`, nil); code != 400 {
			t.Errorf("%s accepted: %d", bad, code)
		}
	}
}

func TestOutsideLists(t *testing.T) {
	var broken bool
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case broken:
			w.WriteHeader(503)
		case r.URL.Path == "/someone/list/best-ever/":
			fmt.Fprint(w, `<div data-item-name="Alpha (2001)"></div><a class="next" href="x">`)
		case r.URL.Path == "/someone/list/best-ever/page/2/":
			fmt.Fprint(w, `<div data-item-name="Nobody Knows This (1950)"></div>`)
		case r.URL.Path == "/someone/list/changed/":
			fmt.Fprint(w, `<html>a new design</html>`)
		case r.URL.Path == "/graphql":
			fmt.Fprint(w, `{"data":{"Page":{"pageInfo":{"hasNextPage":false},"media":[
				{"title":{"english":"Robot Show Season 2","romaji":"Robotto 2"},"format":"TV","startDate":{"year":2024}},
				{"title":{"english":"Grown Up"},"format":"TV","isAdult":true}]}}}`)
		case r.URL.Path == "/secretkey/catalog/movie/top.json":
			fmt.Fprint(w, `{"metas":[{"id":"tmdb:1","type":"movie","name":"Alpha"}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer web.Close()
	oldL, oldA, oldP := letterboxdBase, anilistURL, letterboxdPause
	letterboxdBase, anilistURL, letterboxdPause = web.URL, web.URL+"/graphql", 0
	defer func() { letterboxdBase, anilistURL, letterboxdPause = oldL, oldA, oldP }()

	f := newContentFixture(t, contentTMDB{paths: map[string]string{
		"/search/movie?query=Alpha":   `{"results":[{"id":1,"title":"Alpha","release_date":"2001-05-01","poster_path":"/a.jpg"}]}`,
		"/search/tv?query=Robot+Show": `{"results":[{"id":7,"name":"Robot Show","poster_path":"/r.jpg"}]}`,
		"/movie/1":                    `{"id":1,"title":"Alpha","poster_path":"/a.jpg"}`,
	}})
	preview := func(body string) collectionPreview {
		var p collectionPreview
		f.must(f.owner, "POST", "/api/admin/collections/preview", body, &p)
		return p
	}
	p := preview(`{"kind":"tmdb","rules":{"source":"letterboxd","sourceRef":"someone/list/best-ever"}}`)
	if p.Count != 1 || p.Missing != 1 || p.Name != "Best Ever" || len(p.Warnings) != 1 || p.Items[0].TMDBID != 1 {
		t.Errorf("letterboxd: %+v", p)
	}
	if code, body := f.do(f.owner, "POST", "/api/admin/collections/preview", `{"kind":"tmdb","rules":{"source":"letterboxd","sourceRef":"someone/list/changed"}}`, nil); code != 502 || !strings.Contains(body, "layout") {
		t.Errorf("an unreadable page must say so: %d %s", code, body)
	}
	if p := preview(`{"kind":"tmdb","rules":{"source":"anilist","sourceRef":"trending"}}`); p.Count != 1 || p.Items[0].TMDBID != 7 {
		t.Errorf("anilist: %+v", p)
	}
	if cs, _ := f.d.ListCollections(f.ctx); len(cs) != 0 {
		t.Fatalf("a preview saved %d collections", len(cs))
	}

	// An addon's address carries its key: never sent back, kept on save.
	addon := web.URL + "/secretkey/catalog/movie/top.json"
	var c db.Collection
	body := f.must(f.owner, "POST", "/api/collections", `{"kind":"tmdb","showOnHome":true,"rules":{"source":"stremio","sourceRef":"`+addon+`"}}`, &c)
	if strings.Contains(body, "secretkey") {
		t.Fatalf("the key came back: %s", body)
	}
	body = f.must(f.owner, "PATCH", "/api/collections/"+c.ID, `{"rules":{"source":"stremio","sourceRef":"`+c.Rules.SourceRef+`"}}`, nil)
	if strings.Contains(body, "secretkey") {
		t.Fatalf("the key came back: %s", body)
	}
	saved, _ := f.d.GetCollection(f.ctx, c.ID)
	if saved.Rules.SourceRef != addon || len(saved.Titles) != 1 {
		t.Fatalf("saved: %+v", saved)
	}
	if got := f.must(f.kid, "GET", "/api/collections/"+c.ID, "", nil); strings.Contains(got, web.URL) {
		t.Errorf("a viewer was sent the addon: %s", got)
	}

	// A failed refresh keeps the titles and says why, without the address.
	broken = true
	f.s.refreshNow(f.ctx, saved)
	saved, _ = f.d.GetCollection(f.ctx, c.ID)
	if len(saved.Titles) != 1 || saved.SyncError == "" || strings.Contains(saved.SyncError, "secretkey") {
		t.Errorf("after a failure: %+v", saved)
	}
	if !nextSync(saved).After(time.Now()) {
		t.Error("a failing list must wait before another try")
	}
	var list []adminCollection
	f.must(f.owner, "GET", "/api/admin/collections", "", &list)
	if len(list) != 1 || list[0].Status != "error" || list[0].Count != 1 || len(list[0].ShownOn) != 1 {
		t.Errorf("admin list: %+v", list)
	}
}

func TestCollectionTemplates(t *testing.T) {
	ts := collectionTemplates()
	if len(ts) < 12 {
		t.Fatalf("only %d templates", len(ts))
	}
	for _, tpl := range ts {
		b, _ := json.Marshal(tpl.Collection)
		var req collectionReq
		if err := json.Unmarshal(b, &req); err != nil {
			t.Fatal(tpl.ID, err)
		}
		c := &db.Collection{Kind: "manual"}
		err := req.apply(c)
		if (err != nil) != (len(tpl.Needs) > 0) {
			t.Errorf("%s: %v (needs %v)", tpl.ID, err, tpl.Needs)
		}
	}
}

type previewReply struct {
	Source  string       `json:"source"`
	Rows    []layoutRow  `json:"rows"`
	Skipped []skippedRow `json:"skipped"`
}

func TestHomeScreens(t *testing.T) {
	f := newContentFixture(t, contentTMDB{})
	for _, n := range []string{"A", "B"} {
		f.item(f.films, &db.Item{Title: n})
	}
	f.item(f.secret, &db.Item{Title: "Locked"})
	other := func(d int) int { return (int(time.Now().Weekday()) + d) % 7 }
	entries := fmt.Sprintf(`{"entries":[
		{"type":"shelf","ref":"recentlyAdded","options":{"title":"Fresh","audience":{"mode":"except","userIds":["%s"]}}},
		{"type":"shelf","ref":"unwatched","options":{"minItems":10}},
		{"type":"shelf","ref":"topRated","options":{"schedule":{"weekdays":[%d]}}}]}`, f.kid.ID, other(1))
	f.must(f.owner, "PUT", "/api/admin/layouts/home?user=default", entries, nil)

	var p previewReply
	f.must(f.owner, "GET", "/api/admin/layouts/home/preview?user="+f.kid.ID, "", &p)
	why := map[string]string{}
	for _, s := range p.Skipped {
		why[s.Ref] = s.Why
	}
	if p.Source != "default" || why["recentlyAdded"] != "not in this row's audience" || why["unwatched"] != "fewer than 10 titles" ||
		why["topRated"] != "outside this row's schedule" || len(p.Rows) != 0 {
		t.Errorf("kid's preview: %+v", p)
	}
	f.must(f.owner, "GET", "/api/admin/layouts/home/preview?user=default", "", &p)
	if len(p.Rows) == 0 || p.Rows[0].Title != "Fresh" || p.Rows[0].Why == "" {
		t.Errorf("the title override: %+v", p)
	}

	// Arranging their own page doesn't get a viewer past the default's rule.
	f.must(f.kid, "PUT", "/api/layouts/home", `{"entries":[{"type":"shelf","ref":"recentlyAdded"}]}`, nil)
	var page struct {
		Rows []layoutRow `json:"rows"`
	}
	f.must(f.kid, "GET", "/api/layouts/home", "", &page)
	if slices.ContainsFunc(page.Rows, func(r layoutRow) bool { return strings.HasPrefix(r.ID, "recentlyAdded") }) {
		t.Errorf("the kid got a row kept from them: %+v", page.Rows)
	}
	config := f.must(f.kid, "GET", "/api/layouts/home/config", "", nil)
	if strings.Contains(config, "audience") {
		t.Errorf("a viewer was told who rows are for: %s", config)
	}

	// An older editor saving without rules keeps them.
	f.must(f.owner, "PUT", "/api/layouts/home?target=default", `{"entries":[{"type":"shelf","ref":"recentlyAdded"}]}`, nil)
	def, _, _ := f.d.Layout(f.ctx, "home", "")
	if len(def) != 1 || def[0].Options == nil || def[0].Options.Title != "Fresh" {
		t.Fatalf("rules lost: %+v", def)
	}

	// Previews follow the viewer's libraries.
	f.must(f.owner, "PUT", "/api/admin/layouts/home?user="+f.kid.ID, `{"entries":[{"type":"shelf","ref":"unwatched"}]}`, nil)
	f.must(f.owner, "GET", "/api/admin/layouts/home/preview?user="+f.kid.ID, "", &p)
	if p.Source != "own" || len(p.Rows) != 1 || len(p.Rows[0].Items) != 2 {
		t.Errorf("own layout, without the library they can't see: %+v", p)
	}

	var copied struct {
		Copied int `json:"copied"`
	}
	f.must(f.owner, "POST", "/api/admin/layouts/home/copy", `{"from":"`+f.kid.ID+`","to":["all","default"]}`, &copied)
	mine, ok, _ := f.d.Layout(f.ctx, "home", f.owner.ID)
	if copied.Copied != 2 || !ok || len(mine) != 1 || mine[0].Ref != "unwatched" {
		t.Errorf("copy: %d %+v", copied.Copied, mine)
	}
	f.must(f.owner, "DELETE", "/api/admin/layouts/home?user="+f.kid.ID, "", nil)
	if _, ok, _ := f.d.Layout(f.ctx, "home", f.kid.ID); ok {
		t.Error("not reset")
	}
	for path, want := range map[string]int{"/api/admin/layouts/home": 400, "/api/admin/layouts/home?user=nobody": 404,
		"/api/admin/layouts/library:" + f.secret.ID + "?user=" + f.kid.ID: 404} {
		if code, _ := f.do(f.owner, "GET", path, "", nil); code != want {
			t.Errorf("%s: %d", path, code)
		}
	}
}

func TestPanickingRowOnlyDropsItself(t *testing.T) {
	var results []string
	for i := 1; i <= 6; i++ {
		results = append(results, fmt.Sprintf(`{"id":%d,"title":"T%d","poster_path":"/p.jpg"}`, i, i))
	}
	body := `{"results":[` + strings.Join(results, ",") + `]}`
	f := newContentFixture(t, contentTMDB{panic: "/movie/popular", paths: map[string]string{"/movie/upcoming": body}})
	f.must(f.owner, "PUT", "/api/admin/layouts/movies?user=default",
		`{"entries":[{"type":"shelf","ref":"chart:popular:movie"},{"type":"shelf","ref":"chart:upcoming:movie"}]}`, nil)
	var page struct {
		Rows []layoutRow `json:"rows"`
	}
	// The server doesn't stream, so give the chart something to match.
	for i := 1; i <= 6; i++ {
		f.item(f.films, &db.Item{Title: fmt.Sprint("T", i), TMDBID: i})
	}
	f.must(f.owner, "GET", "/api/layouts/movies", "", &page)
	if len(page.Rows) != 1 || page.Rows[0].ID != "chart:upcoming:movie" {
		t.Fatalf("rows: %+v", page.Rows)
	}
	var p previewReply
	f.must(f.owner, "GET", "/api/admin/layouts/movies/preview?user=default", "", &p)
	if len(p.Rows) != 1 || len(p.Skipped) != 1 || p.Skipped[0].Why != "it couldn't be loaded" {
		t.Errorf("preview: %+v", p)
	}
}

func TestRowSchedule(t *testing.T) {
	at := time.Date(2026, 12, 31, 23, 0, 0, 0, time.Local) // a Thursday
	for _, c := range []struct {
		s    db.RowSchedule
		want bool
	}{
		{db.RowSchedule{From: "12-24", Until: "01-02"}, true},
		{db.RowSchedule{From: "01-02", Until: "02-01"}, false},
		{db.RowSchedule{Weekdays: []int{4}}, true},
		{db.RowSchedule{Weekdays: []int{0, 6}}, false},
		{db.RowSchedule{StartHour: 22, EndHour: 4}, true},
		{db.RowSchedule{StartHour: 8, EndHour: 20}, false},
	} {
		if got := c.s.ActiveAt(at); got != c.want {
			t.Errorf("%+v: %v", c.s, got)
		}
	}
}

// A server with Wren TV accounts can also have usernames made on it, which
// the account service knows nothing about.
func TestAsViewerWithServerMadeAccount(t *testing.T) {
	f := newContentFixture(t, contentTMDB{})
	f.s.Supa = auth.NewSupabase(f.d, f.s.Cfg)
	r := httptest.NewRequest("GET", "/", nil)
	r = r.WithContext(context.WithValue(f.ctx, principalKey, &auth.Principal{User: f.owner, Role: "owner"}))
	vr, err := f.s.asViewer(r, f.kid)
	if err != nil {
		t.Fatal(err)
	}
	if p := principal(vr); p.User.ID != f.kid.ID || len(p.LibraryIDs) != 2 {
		t.Fatalf("seen as %+v", p)
	}
}
