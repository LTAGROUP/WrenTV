package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAddresses(t *testing.T) {
	h := Handler()
	get := func(p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		return w
	}
	const console, player = "/console/app.js", "/js/app.js"
	for p, want := range map[string]string{
		"/": console, "/activity/history": console, "/viewers/abc": console, "/calendar": console, "/collections": console,
		"/watch": player, "/watch/": player, "/watch/item/abc": player, "/watch/calendar": player, "/link": player, "/link?code=ABCD": player,
	} {
		w := get(p)
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d, want the page with %s", p, w.Code, want)
		}
	}
	for p, want := range map[string]string{
		"/item/abc": "/watch/item/abc", "/search?q=a+b": "/watch/search?q=a+b", "/library/x/all": "/watch/library/x/all", "/live": "/watch/live",
		"/manage": "/", "/manage/settings": "/settings", "/manage/users": "/viewers",
	} {
		if w := get(p); w.Code != http.StatusFound || w.Header().Get("Location") != want {
			t.Errorf("%s went to %q (%d), want %q", p, w.Header().Get("Location"), w.Code, want)
		}
	}
	// A redirect never leaves the server.
	for _, p := range []string{"/item//evil.example", "//item/evil.example", "/item/..//evil.example"} {
		if l := get(p).Header().Get("Location"); l != "" && !strings.HasPrefix(l, "/watch/") {
			t.Errorf("%s went to %q", p, l)
		}
	}
	for _, p := range []string{"/js/app.js", "/console/console.css", "/console/fonts/figtree.woff2", "/favicon.svg"} {
		if w := get(p); w.Code != 200 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	if w := get("/js/nothing.js"); w.Code != 404 {
		t.Errorf("a missing file: %d", w.Code)
	}
}
