package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/images"
	"github.com/LTAGROUP/wrentv/internal/streaming"
)

func TestCacheSizesAndClearing(t *testing.T) {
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
	s := &Server{Cfg: cfg, DB: d, Images: images.New(filepath.Join(dir, "images")),
		Streaming: streaming.New(streaming.Deps{Cfg: cfg, DB: d})}
	router := chi.NewRouter()
	router.Get("/api/admin/cache", s.handleCache)
	router.Post("/api/admin/cache/{kind}/clear", s.handleClearCache)

	article := strings.Repeat("a", 64)
	for _, f := range []string{"images/w92/a.jpg", "cache/nzb/unused.nzb", "cache/articles/aa/" + article,
		"cache/articles/aa/keep.txt", "cache/themes/1.mp3"} {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("12345"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sizes := func() map[string]cacheItem {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/admin/cache", nil))
		var out struct{ Items []cacheItem }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("cache: %d %s", rec.Code, rec.Body)
		}
		m := map[string]cacheItem{}
		for _, x := range out.Items {
			m[x.ID] = x
		}
		return m
	}
	if got := sizes(); got["images"].Bytes != 5 || got["nzb"].Files != 1 || got["articles"].Bytes != 10 || got["database"].Bytes == 0 {
		t.Fatalf("sizes = %+v", got)
	}
	for _, kind := range []string{"images", "nzb", "articles", "themes", "lookups"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/admin/cache/"+kind+"/clear", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("clear %s: %d %s", kind, rec.Code, rec.Body)
		}
	}
	// Clearing is measured again at once, and only article files go.
	if got := sizes(); got["images"].Bytes != 0 || got["nzb"].Bytes != 0 || got["articles"].Bytes != 5 || got["themes"].Bytes != 0 {
		t.Fatalf("after clearing = %+v", got)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("POST", "/api/admin/cache/database/clear", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("clearing the database: %d", rec.Code)
	}
}
