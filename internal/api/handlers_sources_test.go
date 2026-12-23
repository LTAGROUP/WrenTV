package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/streaming"
)

func TestSourcesAndReleases(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s := &Server{Cfg: cfg, DB: d, Streaming: streaming.New(streaming.Deps{Cfg: cfg, DB: d})}
	router := chi.NewRouter()
	s.routesSourcesAdmin(router)
	call := func(method, path, body string, want int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		out := rec.Body.String()
		for _, secret := range []string{"hunter2", "ixsecret", "addonsecret"} {
			if strings.Contains(out, secret) {
				t.Fatalf("%s %s sent a secret: %s", method, path, out)
			}
		}
		return out
	}

	call("POST", "/api/admin/sources", `{"kind":"usenet","host":"news.example.test","username":"u","password":"hunter2","connections":8}`, http.StatusCreated)
	call("POST", "/api/admin/sources", `{"kind":"indexer","name":"One","url":"https://ix.example.test","key":"ixsecret"}`, http.StatusCreated)
	call("POST", "/api/admin/sources", `{"kind":"indexer","name":"Two","url":"https://two.example.test","key":"ixsecret"}`, http.StatusCreated)
	call("POST", "/api/admin/sources", `{"kind":"addon","name":"A","url":"https://addon.example.test/addonsecret/manifest.json"}`, http.StatusCreated)
	call("POST", "/api/admin/sources", `{"kind":"indexer","name":"one","url":"https://three.example.test","key":"k"}`, http.StatusBadRequest)

	// An edit keeps the secret, unless the address moves.
	call("PATCH", "/api/admin/sources/usenet:news.example.test", `{"connections":20}`, 200)
	if got := s.Cfg.Snapshot().Streaming.NewsServers[0]; got.Password != "hunter2" || got.Connections != 20 || !got.TLS {
		t.Fatalf("news server = %+v", got)
	}
	call("PATCH", "/api/admin/sources/usenet:news.example.test", `{"host":"elsewhere.example.test"}`, 400)

	call("PUT", "/api/admin/sources/order", `{"kind":"indexer","ids":["indexer:two","indexer:one"]}`, 200)
	if got := s.Cfg.Snapshot().Streaming.Indexers; got[0].Name != "Two" || got[1].APIKey != "ixsecret" {
		t.Fatalf("order = %+v", got)
	}

	var card sourceCard
	_ = json.Unmarshal([]byte(call("POST", "/api/admin/sources/indexer:one/pause", `{"on":true}`, 200)), &card)
	if card.State != "off" || !card.Paused {
		t.Fatalf("paused card = %+v", card)
	}
	// Renaming carries the pause with it.
	_ = json.Unmarshal([]byte(call("PATCH", "/api/admin/sources/indexer:one", `{"name":"Uno"}`, 200)), &card)
	if card.ID != "indexer:uno" || !card.Paused {
		t.Fatalf("renamed card = %+v", card)
	}
	_ = json.Unmarshal([]byte(call("POST", "/api/admin/sources/indexer:uno/resume", "", 200)), &card)
	if card.State != "unchecked" || card.Paused {
		t.Fatalf("resumed card = %+v", card)
	}
	call("DELETE", "/api/admin/sources/indexer:uno", "", http.StatusNoContent)
	var cards []sourceCard
	_ = json.Unmarshal([]byte(call("GET", "/api/admin/sources", "", 200)), &cards)
	if len(cards) != 8 { // three debrid services, the two default addons and three added
		t.Fatalf("%d cards: %+v", len(cards), cards)
	}
	call("GET", "/api/admin/sources/stats?days=7", "", 200)

	call("POST", "/api/admin/releases/blocked", `{"key":"abc","name":"Bad","kind":"torrent"}`, http.StatusCreated)
	if out := call("GET", "/api/admin/releases/blocked", "", 200); !strings.Contains(out, `"owner"`) {
		t.Fatalf("blocked = %s", out)
	}
	call("DELETE", "/api/admin/releases/blocked?key=abc", "", http.StatusNoContent)

	out := call("POST", "/api/admin/releases/profiles", `{"name":"Away","applies":{"network":"away"},"spec":{"qualities":["720p"]}}`, http.StatusCreated)
	var p streaming.Profile
	_ = json.Unmarshal([]byte(out), &p)
	out = call("PATCH", "/api/admin/releases/profiles/"+p.ID, `{"name":"Mobile"}`, 200)
	if !strings.Contains(out, `"720p"`) || !strings.Contains(out, `"Mobile"`) {
		t.Fatalf("profile = %s", out)
	}
	call("DELETE", "/api/admin/releases/profiles/"+p.ID, "", http.StatusNoContent)

	it := &db.Item{Kind: "movie", MatchKey: "tmdb:1", Title: "Movie", SeasonNumber: -1, EpisodeNumber: -1}
	lib, err := d.StreamLibrary(t.Context(), "movies")
	if err != nil {
		t.Fatal(err)
	}
	it.LibraryID = lib.ID
	if err := d.InsertItem(t.Context(), it); err != nil {
		t.Fatal(err)
	}
	call("PUT", "/api/admin/releases/pinned", `{"itemId":"`+it.ID+`","key":"abc","name":"Movie.1080p","mode":"strict"}`, 200)
	call("POST", "/api/admin/releases/simulate", `{"itemId":"`+it.ID+`","away":true}`, 200)
	call("GET", "/api/admin/releases/pinned", "", 200)
	call("DELETE", "/api/admin/releases/pinned?itemId="+it.ID, "", http.StatusNoContent)
	call("GET", "/api/admin/releases/history", "", 200)
	call("GET", "/api/admin/releases/history/99", "", 404)
}

// A source that doesn't answer the test is not saved, and a failed test of
// an edit leaves the saved one as it was.
func TestConnectTestsBeforeSaving(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s := &Server{Cfg: cfg, DB: d, Streaming: streaming.New(streaming.Deps{Cfg: cfg, DB: d})}
	router := chi.NewRouter()
	s.routesSourcesAdmin(router)
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/good/") {
			_, _ = w.Write([]byte(`{"name":"Finder","resources":["stream"]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer addon.Close()
	call := func(method, path, body string, want int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	had := len(s.Cfg.Snapshot().Streaming.Addons)
	call("POST", "/api/admin/sources", `{"kind":"addon","url":"`+addon.URL+`/bad/manifest.json","test":true}`, 422)
	if n := len(s.Cfg.Snapshot().Streaming.Addons); n != had {
		t.Fatalf("a failed test saved %d addons", n-had)
	}
	out := call("POST", "/api/admin/sources", `{"kind":"addon","url":"`+addon.URL+`/good/manifest.json","test":true}`, 201)
	if !strings.Contains(out, `"name":"Finder"`) || !strings.Contains(out, `"state":"ok"`) {
		t.Fatalf("saved card = %s", out)
	}
	before := s.Cfg.Snapshot().Streaming.Addons[had].URL
	call("PATCH", "/api/admin/sources/addon:finder", `{"url":"`+addon.URL+`/bad/manifest.json","test":true}`, 422)
	if got := s.Cfg.Snapshot().Streaming.Addons[had].URL; got != before {
		t.Fatal("a failed test changed the saved addon")
	}
}
