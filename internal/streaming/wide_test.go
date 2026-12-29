package streaming

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/library"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/usenet"
)

func TestClearlyFor(t *testing.T) {
	const title = "My Music: A Classic Christmas"
	for _, c := range []struct {
		name, title string
		year        int
		want        bool
	}{
		{"My.Music.A.Classic.Christmas.2019.1080p.WEB", title, 2019, true},
		{"PBS.My.Music.A.Classic.Christmas.2019.720p.HDTV", title, 2019, true},
		{"My.Music.A.Classic.Christmas.720p.HDTV.x264", title, 2019, true},
		{"My.Music.A.Classic.Christmas.2009.720p.HDTV", title, 2019, false},
		{"My.Music.A.Classic.Christmas.HDTV.2009", title, 2019, false},
		{"My.Music.A.Classic.Christmas.S01E01.1080p", title, 2019, false},
		{"My.Music.A.Classic.Christmas.Songbook.1080p", title, 2019, false},
		{"A.Classic.Christmas.2019.1080p", title, 2019, false},
		{"Supergirl.1080p.WEB", "Supergirl", 2026, false}, // could be any of them
		{"BBC.2019.1080p", "BBC", 2019, true},
	} {
		if got := clearlyFor(c.name, c.title, c.year); got != c.want {
			t.Errorf("clearlyFor(%q) = %v", c.name, got)
		}
	}
}

// A film the usual searches miss is looked for once more by name alone; one
// they find isn't.
func TestWideSearchIsTheLastResort(t *testing.T) {
	var wide atomic.Int32
	usual, special := "", "My.Special.Night.720p.HDTV"
	ix := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, post := r.URL.Query(), usual
		switch q.Get("t") {
		case "caps":
			fmt.Fprint(w, `<caps><searching><movie-search available="yes" supportedParams="q,imdbid"/></searching></caps>`)
			return
		case "search":
			wide.Add(1)
			if q.Get("cat") != "2000,3020,5000" || q.Has("imdbid") {
				t.Errorf("asked %v", q)
			}
			if post = ""; q.Get("q") == "My Special Night" {
				post = special
			}
		}
		if post != "" {
			post = `<item><title>` + post + `</title><enclosure url="http://ix.test/a" length="1"/></item>`
		}
		fmt.Fprintf(w, `<rss><channel>%s</channel></rss>`, post)
	}))
	defer ix.Close()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	cfg := &config.Config{DataDir: t.TempDir(), Streaming: config.StreamingConfig{Enabled: true, Usenet: true,
		Indexers:    []config.IndexerConfig{{Name: "wide", URL: ix.URL + "/api", APIKey: "k", Enabled: true}},
		NewsServers: []config.NewsServerConfig{{Host: "127.0.0.1", Port: 1, Connections: 1, Enabled: true}}}}
	s := New(Deps{Cfg: cfg, DB: d, TMDB: tmdb.New("test", "en-US", d), Hub: library.NewHub()})
	s.testProviders = []Provider{}
	find := func(q usenet.Query) int {
		a, b, _ := s.search(context.Background(), q)
		return len(a) + len(b)
	}
	if n := find(usenet.Query{IMDB: "tt9", Title: "My Special Night", Year: 2019}); n != 1 || wide.Load() != 1 {
		t.Fatalf("found %d after %d wide searches", n, wide.Load())
	}
	// Under its original name.
	if n := find(usenet.Query{Title: "Translated Name Here", Original: "My Special Night", Year: 2019}); n != 1 || wide.Load() != 3 {
		t.Fatalf("original: found %d after %d", n, wide.Load())
	}
	usual = "Usual.Film.2019.1080p.WEB"
	if n := find(usenet.Query{IMDB: "tt8", Title: "Usual Film", Year: 2019}); n != 1 || wide.Load() != 3 {
		t.Fatalf("usual: found %d after %d", n, wide.Load())
	}
}
