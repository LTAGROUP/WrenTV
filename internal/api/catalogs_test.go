package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

const addonManifestJSON = `{"name":"Cat Addon","catalogs":[
	{"type":"movie","id":"top one","name":"Popular"},{"type":"series","id":"top","name":"Popular"},
	{"type":"movie","id":"search","name":"Search","extra":[{"name":"search","isRequired":true}]},
	{"type":"tv","id":"live","name":"Live"}]}`

func catalogFixture(t *testing.T) (*contentFixture, *httptest.Server) {
	ext := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/key123/manifest.json":
			w.Write([]byte(addonManifestJSON))
		case "/key123/catalog/movie/top%20one.json":
			w.Write([]byte(`{"metas":[{"id":"tmdb:42","type":"movie","name":"Have It"},{"id":"tmdb:43","type":"movie","name":"Lack It"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ext.Close)
	f := newContentFixture(t, contentTMDB{paths: map[string]string{
		"/movie/42": `{"id":42,"title":"Have It","poster_path":"/a.jpg"}`, "/movie/43": `{"id":43,"title":"Lack It","poster_path":"/b.jpg"}`}})
	f.s.routesCatalogs(f.mux)
	f.mux.Delete("/api/collections/{id}", f.s.handleDeleteCollection)
	f.item(f.films, &db.Item{Title: "Have It", TMDBID: 42})
	return f, ext
}

func (f *contentFixture) want(code int, u *db.User, method, path, body string, out any) string {
	f.t.Helper()
	got, text := f.do(u, method, path, body, out)
	if got != code {
		f.t.Fatalf("%s %s: %d %s, want %d", method, path, got, text, code)
	}
	return text
}

func TestPersonalCatalogs(t *testing.T) {
	f, ext := catalogFixture(t)
	manifest := ext.URL + "/key123/manifest.json"
	var found struct {
		Name     string
		Catalogs []foundCatalog
	}
	f.want(200, f.owner, "POST", "/api/me/catalogs/find", `{"url":"`+manifest+`"}`, &found)
	if found.Name != "Cat Addon" || len(found.Catalogs) != 2 || found.Catalogs[0].Name != "Popular Movies" || found.Catalogs[1].Name != "Popular Series" {
		t.Fatalf("found %+v", found)
	}

	// A viewer who isn't the owner can't have the server read things at home.
	if text := f.want(422, f.kid, "POST", "/api/me/catalogs/find", `{"url":"`+manifest+`"}`, nil); !strings.Contains(text, "on the internet") {
		t.Fatalf("home address: %s", text)
	}

	add, _ := json.Marshal(map[string]any{"catalogs": found.Catalogs[:1]})
	f.want(200, f.owner, "POST", "/api/me/catalogs", string(add), nil)
	mine := f.catalogs(f.owner, 1)
	if mine[0].Titles != 2 || mine[0].From != "127.0.0.1" || !mine[0].ShowOnHome {
		t.Fatalf("mine %+v", mine)
	}
	id := mine[0].ID
	// Adding it twice keeps one.
	f.want(200, f.owner, "POST", "/api/me/catalogs", string(add), nil)
	f.catalogs(f.owner, 1)

	// It's on its owner's pages and nobody else's, by any route.
	see := func(u *db.User, want bool) {
		t.Helper()
		var cs []db.Collection
		f.want(200, u, "GET", "/api/collections", "", &cs)
		has := false
		for _, c := range cs {
			has = has || c.ID == id
			if c.ID == id && (c.Group != db.MyCatalogs || !c.Mine) {
				t.Errorf("group %q mine %v", c.Group, c.Mine)
			}
		}
		if has != want {
			t.Errorf("%s: listed %v, want %v", u.Username, has, want)
		}
		text := ""
		for _, p := range []string{"/api/layouts/home", "/api/layouts/home/config"} {
			_, body := f.do(u, "GET", p, "", nil)
			text += body
		}
		if strings.Contains(text, id) != want {
			t.Errorf("%s: on the home page %v, want %v", u.Username, !want, want)
		}
		code := 404
		if want {
			code = 200
		}
		body := f.want(code, u, "GET", "/api/collections/"+id, "", nil)
		if strings.Contains(body, "key123") {
			t.Error("the addon's key was sent out")
		}
	}
	see(f.owner, true)
	see(f.kid, false)
	f.want(404, f.kid, "DELETE", "/api/me/catalogs/"+id, "", nil)
	f.want(404, f.kid, "PATCH", "/api/me/catalogs/"+id, `{"name":"x"}`, nil)

	// Nor in what the console shows: collections, the default page, or a
	// viewer's page.
	theirs := &db.Collection{Kind: "tmdb", Name: "Secret taste", OwnerID: f.kid.ID, ShowOnHome: true, ShowMissing: true, SyncedAt: db.Now(),
		Rules: db.CollectionRules{Source: "mdblist", SourceRef: "a/b"}, Titles: []db.CollectionTitle{{TMDBID: 42, MediaType: "movie", Title: "Have It"}}}
	if err := f.d.SaveCollection(f.ctx, theirs); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/api/admin/collections", "/api/admin/layouts/home?user=" + f.kid.ID, "/api/admin/layouts/home?user=default",
		"/api/admin/layouts/home/preview?user=" + f.kid.ID, "/api/admin/layouts/home/preview?user=default", "/api/collections"} {
		if body := f.want(200, f.owner, "GET", p, "", nil); strings.Contains(body, "Secret taste") {
			t.Errorf("%s shows a viewer's catalog", p)
		}
	}
	f.want(404, f.owner, "PATCH", "/api/collections/"+theirs.ID, `{"name":"x"}`, nil)
	f.want(204, f.owner, "DELETE", "/api/collections/"+theirs.ID, "", nil)
	if _, err := f.d.GetCollection(f.ctx, theirs.ID); err != nil {
		t.Error("an admin deleted a viewer's catalog")
	}

	// An admin arranging the viewer's page doesn't lose it.
	page := "/api/admin/layouts/home?user=" + f.kid.ID
	f.want(204, f.kid, "PUT", "/api/layouts/home", `{"entries":[{"type":"collection","ref":"`+theirs.ID+`","hidden":true},{"type":"shelf","ref":"continue"}]}`, nil)
	f.want(204, f.owner, "PUT", page, `{"entries":[{"type":"shelf","ref":"watchlist"}]}`, nil)
	if l, _, _ := f.d.Layout(f.ctx, "home", f.kid.ID); len(l) != 2 || l[0].Ref != theirs.ID || !l[0].Hidden {
		t.Errorf("after an admin's save: %+v", l)
	}

	// Off is off, on a page they arranged themselves too, and on is on.
	f.want(204, f.owner, "PUT", "/api/layouts/home", `{"entries":[{"type":"collection","ref":"`+id+`"}]}`, nil)
	f.want(200, f.owner, "PATCH", "/api/me/catalogs/"+id, `{"name":"Mine","showOnHome":false}`, nil)
	if _, body := f.do(f.owner, "GET", "/api/layouts/home", "", nil); strings.Contains(body, id) {
		t.Error("still on home")
	}
	f.want(200, f.owner, "PATCH", "/api/me/catalogs/"+id, `{"showOnHome":true}`, nil)
	if _, body := f.do(f.owner, "GET", "/api/layouts/home", "", nil); !strings.Contains(body, id) {
		t.Error("not back on home")
	}
	// Added to a page that's arranged already, it isn't buried at its end.
	f.want(204, f.owner, "PUT", "/api/layouts/home", `{"entries":[{"type":"shelf","ref":"continue"},{"type":"shelf","ref":"trending"}]}`, nil)
	var page2 struct{ Entries []db.LayoutEntry }
	f.want(200, f.owner, "GET", "/api/layouts/home/config", "", &page2)
	if len(page2.Entries) != 3 || page2.Entries[1].Ref != id {
		t.Errorf("placed at %+v", page2.Entries)
	}
	f.want(204, f.owner, "DELETE", "/api/me/catalogs/"+id, "", nil)
	f.catalogs(f.owner, 0)

	// Kids' profiles have none, and what one had before is hidden.
	f.kid.Kids = true
	f.want(403, f.kid, "GET", "/api/me/catalogs", "", nil)
	if _, body := f.do(f.kid, "GET", "/api/layouts/home", "", nil); strings.Contains(body, "Secret taste") {
		t.Error("a kids' profile shows a catalog")
	}
}

// catalogs waits for a user's catalogs to be read and lists them.
func (f *contentFixture) catalogs(u *db.User, n int) []catalogView {
	f.t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var got struct{ Catalogs []catalogView }
		f.want(200, u, "GET", "/api/me/catalogs", "", &got)
		ready := len(got.Catalogs) == n
		for _, c := range got.Catalogs {
			ready = ready && !c.Loading
		}
		if ready {
			return got.Catalogs
		}
		if time.Now().After(end) {
			f.t.Fatalf("catalogs %+v, want %d", got.Catalogs, n)
		}
	}
}

func TestCatalogLinks(t *testing.T) {
	for link, want := range map[string]string{
		"https://www.themoviedb.org/list/12-best": "list 12",
		"themoviedb.org/collection/10":            "collection 10",
		"https://example.com/page":                "",
		"":                                        "",
	} {
		_, got, err := findCatalogs(context.Background(), link)
		s := ""
		if err == nil {
			s = got[0].Source + " " + string(rune('0'+got[0].SourceID/10)) + string(rune('0'+got[0].SourceID%10))
		}
		if s != want {
			t.Errorf("%q: %q %v, want %q", link, s, err, want)
		}
	}
}

func TestPublicAddr(t *testing.T) {
	for a, want := range map[string]bool{"8.8.8.8": true, "2606:4700::1111": true, "127.0.0.1": false, "10.0.0.5": false, "192.168.1.2": false,
		"169.254.169.254": false, "100.100.1.1": false, "192.0.0.192": false, "::1": false, "fd00::1": false, "::ffff:10.0.0.1": false, "0.0.0.0": false, "64:ff9b::a00:1": false} {
		if got := publicAddr(netip.MustParseAddr(a)); got != want {
			t.Errorf("%s: %v", a, got)
		}
	}
}
