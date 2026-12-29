package streaming

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/library"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/usenet"
)

// A show IMDb doesn't list is searched for by name on the indexers, keeping
// only posts named for it, and the addons, which need the id, aren't asked.
func TestNoIMDbIDSearchesByName(t *testing.T) {
	ctx := context.Background()
	var posts []string
	ix := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("t") == "caps" {
			fmt.Fprint(w, `<caps><searching><search available="yes"/><tv-search available="yes" supportedParams="q,season,ep,imdbid"/></searching></caps>`)
			return
		}
		if q.Get("q") != "Sealook" || q.Has("imdbid") {
			t.Errorf("indexer asked %v", q)
		}
		var items strings.Builder
		for _, p := range posts {
			fmt.Fprintf(&items, `<item><title>%s</title><enclosure url="http://ix.test/%s" length="1"/></item>`, p, p)
		}
		fmt.Fprintf(w, `<rss><channel>%s</channel></rss>`, items.String())
	}))
	defer ix.Close()
	var asked atomic.Int32
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		fmt.Fprint(w, `{"streams":[]}`)
	}))
	defer addon.Close()

	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	cfg := &config.Config{DataDir: t.TempDir(), Streaming: config.StreamingConfig{Enabled: true, Usenet: true,
		Addons:      []config.AddonConfig{{Name: "noid", URL: addon.URL, Enabled: true}},
		Indexers:    []config.IndexerConfig{{Name: "noid", URL: ix.URL + "/api", APIKey: "k", Enabled: true}},
		NewsServers: []config.NewsServerConfig{{Host: "127.0.0.1", Port: 1, Connections: 1, Enabled: true}}}}
	s := New(Deps{Cfg: cfg, DB: d, TMDB: tmdb.New("test", "en-US", d), Hub: library.NewHub()})
	s.testProviders = []Provider{}

	lib, _ := d.StreamLibrary(ctx, "shows")
	show := &db.Item{LibraryID: lib.ID, Kind: "show", MatchKey: "tmdb:1", Title: "Sealook", TMDBID: 1, SeasonNumber: -1, EpisodeNumber: -1}
	d.InsertItem(ctx, show)
	ep := &db.Item{LibraryID: lib.ID, Kind: "episode", ParentID: show.ID, ShowID: show.ID, Title: "E2", SeasonNumber: 1, EpisodeNumber: 2}
	d.InsertItem(ctx, ep)

	imdb, season, episode, err := s.target(ctx, ep)
	if err != nil || imdb != "" || season != 1 || episode != 2 {
		t.Fatalf("target = %q %d %d %v", imdb, season, episode, err)
	}
	query := func() usenet.Query { return s.usenetQuery(ctx, ep, imdb, season, episode) }

	// Most posts agree on another name, which only an id search may trust.
	posts = []string{"Sealook.S01E02.1080p.WEB-A", "Sealook.Extra.S01E02.1080p.WEB-B", "Seal.Team.S01E02.1080p.WEB-C", "Seal.Team.S01E02.720p.WEB-D"}
	rels, nzbs, err := s.search(ctx, query())
	all := append(rels, nzbs...)
	if err != nil || len(all) != 1 || all[0].Name != posts[0] {
		t.Fatalf("found %+v, %v", all, err)
	}

	// Without a post of its own, another show's aren't played instead.
	posts = posts[2:]
	rels, nzbs, err = s.search(ctx, query())
	if len(rels)+len(nzbs) != 0 || err == nil || !strings.Contains(err.Error(), "no indexer has it") {
		t.Fatalf("found %+v %+v, %v", rels, nzbs, err)
	}
	if asked.Load() != 0 {
		t.Fatal("the addon was asked without an id")
	}
}
