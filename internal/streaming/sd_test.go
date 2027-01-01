package streaming

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/library"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/usenet/usenettest"
)

const yesDearPack = "Yes.Dear.S06.2005.TVRIP.MYERS"

func TestReleaseQuality(t *testing.T) {
	for in, want := range map[string]string{
		yesDearPack: qualitySD,
		"Yes.Dear.S01.Complete.480p.XVID.MPEG.2.0":   qualitySD,
		"Yes.Dear.S01-S06.DVDRIP.480P.XVID.MPEG.2.0": qualitySD,
		"Movie.576p.BluRay":                          qualitySD,
		"Movie.DVDRip":                               qualitySD,
		"Show.S01.1080p.WEB-DL":                      "1080p",
		"Show.S01.720p.HDTV":                         "720p",
	} {
		if got := releaseQuality(in); got != want {
			t.Errorf("releaseQuality(%q) = %q, want %q", in, got, want)
		}
	}
	// A camera copy is no fallback.
	if got := Rank([]Release{{Name: "Movie.2024.HDCAM", Text: "Movie.2024.HDCAM"}}, qualitySD, 0, 0); len(got) != 0 {
		t.Errorf("camera copy ranked: %+v", got)
	}
}

func TestCompactEpisodeNames(t *testing.T) {
	var files []RemoteFile
	for n := 1; n <= 15; n++ {
		name := fmt.Sprintf("Yes Dear S06%02d.avi", n)
		if n == 14 {
			name = "Yes Dear S0614-.avi"
		}
		files = append(files, RemoteFile{Name: "Yes Dear S06/" + name, Size: 390e6})
	}
	if f, ok := pickPostFile(files, yesDearPack, 6, 14); !ok || f.Name != "Yes Dear S06/Yes Dear S0614-.avi" {
		t.Errorf("episode 14 = %q, %v", f.Name, ok)
	}
	if got := EpisodeFiles(files, 6); len(got) != 15 {
		t.Errorf("found %d episodes, want 15", len(got))
	}
	if _, ok := PickFile(files, "", 5, 1); ok {
		t.Error("season 6 files used for season 5")
	}
	for name, season := range map[string]int{"Show S2024.avi": 1, "Show.2005.avi": 20, "Show S06012.avi": 6} {
		if s, e, ok := episodeIn(name, season); ok {
			t.Errorf("episodeIn(%q, %d) = %d, %d", name, season, s, e)
		}
	}
	// The usual marker still wins.
	if s, e, _ := episodeIn("Show S0601/Show.S06E03.avi", 6); s != 6 || e != 3 {
		t.Errorf("got S%dE%d", s, e)
	}
}

// sdShow is a service with one indexer that has the SD pack of season 6 and,
// for episode 2, whatever hd names.
func sdShow(t *testing.T, hd *atomic.Bool) (*Service, *db.DB, []*db.Item, *atomic.Int32) {
	t.Helper()
	ctx := context.Background()
	video := make([]byte, 120_000)
	copy(video, "RIFF\x00\x00\x00\x00AVI LIST")
	pack, single, ns := usenettest.New(t), usenettest.New(t), usenettest.New(t)
	for n := 1; n <= 2; n++ {
		name := fmt.Sprintf("Yes Dear S06%02d.avi", n)
		pack.Post(name, video, 50_000)
		ns.Post(name, video, 50_000)
	}
	const hdName = "Yes.Dear.S06E02.1080p.WEB-DL-GRP"
	single.Post(hdName+".mkv", video, 50_000)
	ns.Post(hdName+".mkv", video, 50_000)
	posts := map[string][]byte{yesDearPack: pack.NZB(), hdName: single.NZB()}

	searches := new(atomic.Int32)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		item := func(title string) string {
			return fmt.Sprintf(`<item><title>%s</title><enclosure url="%s/getnzb?id=%s" length="%d"/></item>`, title, srv.URL, title, len(video))
		}
		var items string
		switch {
		case r.URL.Path == "/getnzb":
			_, _ = w.Write(posts[q.Get("id")])
			return
		case q.Get("t") == "caps":
			fmt.Fprint(w, `<caps><searching><tv-search available="yes" supportedParams="q,season,ep,imdbid"/></searching></caps>`)
			return
		case q.Get("ep") == "2" && hd.Load():
			items = item(hdName)
		case q.Get("ep") == "":
			items = item(yesDearPack)
		}
		if q.Get("ep") != "" {
			searches.Add(1)
		}
		fmt.Fprintf(w, `<rss><channel>%s</channel></rss>`, items)
	}))
	t.Cleanup(srv.Close)

	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	cfg := &config.Config{DataDir: t.TempDir(), Streaming: config.StreamingConfig{Enabled: true, Qualities: []string{"2160p", "1080p"}, PerQuality: 1, Usenet: true,
		Indexers:    []config.IndexerConfig{{Name: "fake", URL: srv.URL + "/api", APIKey: "k", Enabled: true}},
		NewsServers: []config.NewsServerConfig{{Host: ns.Host, Port: ns.Port, Username: "me", Password: "secret", Connections: 4, Enabled: true}}}}
	s := New(Deps{Cfg: cfg, DB: d, TMDB: tmdb.New("test", "en-US", d), Hub: library.NewHub()})
	s.testProviders = []Provider{}

	lib, _ := d.StreamLibrary(ctx, "shows")
	show := &db.Item{LibraryID: lib.ID, Kind: "show", MatchKey: "tmdb:1", Title: "Yes, Dear", Year: 2000, TMDBID: 1, IMDBID: "tt0247144", SeasonNumber: -1, EpisodeNumber: -1}
	_ = d.InsertItem(ctx, show)
	season := &db.Item{LibraryID: lib.ID, Kind: "season", ParentID: show.ID, ShowID: show.ID, Title: "Season 6", SeasonNumber: 6, EpisodeNumber: -1}
	_ = d.InsertItem(ctx, season)
	var eps []*db.Item
	for n := 1; n <= 2; n++ {
		ep := &db.Item{LibraryID: lib.ID, Kind: "episode", ParentID: season.ID, ShowID: show.ID, Title: fmt.Sprint("E", n), SeasonNumber: 6, EpisodeNumber: n}
		_ = d.InsertItem(ctx, ep)
		eps = append(eps, ep)
	}
	return s, d, eps, searches
}

func TestStandardDefinitionFallback(t *testing.T) {
	ctx := context.Background()
	hd := new(atomic.Bool)
	hd.Store(true)
	s, d, eps, _ := sdShow(t, hd)

	if ready, err := s.Ensure(ctx, eps[0], 20*time.Second); !ready || err != nil {
		t.Fatalf("ensure = %v, %v", ready, err)
	}
	waitLookups(t, s)
	sts, _ := d.StreamsForItem(ctx, eps[0].ID)
	if len(sts) != 1 || sts[0].Release != yesDearPack || sts[0].Quality != qualitySD || sts[0].FileName != "Yes Dear S0601.avi" {
		t.Fatalf("episode 1 streams = %+v", sts)
	}
	files, _ := d.FilesForItem(ctx, eps[0].ID)
	if len(files) != 1 || files[0].Height != 480 {
		t.Fatalf("episode 1 files = %+v", files)
	}
	// The pack isn't put on episode 2, which has an HD version.
	if sts, _ := d.StreamsForItem(ctx, eps[1].ID); len(sts) != 0 {
		t.Fatalf("episode 2 was filled in: %+v", sts)
	}
	if ready, err := s.Ensure(ctx, eps[1], 20*time.Second); !ready || err != nil {
		t.Fatalf("ensure = %v, %v", ready, err)
	}
	waitLookups(t, s)
	if sts, _ := d.StreamsForItem(ctx, eps[1].ID); len(sts) != 1 || sts[0].Quality != "1080p" {
		t.Fatalf("episode 2 streams = %+v", sts)
	}
	// Its history says why the pack wasn't used.
	recs, err := d.Lookups(ctx, eps[1].ID, "", 0, 1)
	if err != nil || len(recs) != 1 {
		t.Fatalf("history = %+v, %v", recs, err)
	}
	rec, err := d.LookupByID(ctx, recs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	said := false
	for _, c := range rec.Candidates {
		said = said || c.Name == yesDearPack && strings.Contains(c.Reason, "used only when no HD version is found")
	}
	if !said {
		t.Errorf("candidates = %+v", rec.Candidates)
	}
}

// A title with only standard definition is looked for in HD later on, and the
// HD version then leads.
func TestHDReplacesStandardDefinition(t *testing.T) {
	ctx := context.Background()
	hd := new(atomic.Bool)
	s, d, eps, searches := sdShow(t, hd)
	ep := eps[1]
	if ready, err := s.Ensure(ctx, ep, 20*time.Second); !ready || err != nil {
		t.Fatalf("ensure = %v, %v", ready, err)
	}
	waitLookups(t, s)
	if sts, _ := d.StreamsForItem(ctx, ep.ID); len(sts) != 1 || sts[0].Quality != qualitySD {
		t.Fatalf("streams = %+v", sts)
	}
	hd.Store(true)
	before := searches.Load()
	_, _ = s.Ensure(ctx, ep, time.Second)
	waitLookups(t, s)
	if searches.Load() != before {
		t.Fatal("searched again right away")
	}
	_ = d.PutStreamLookup(ctx, db.StreamLookup{ItemID: ep.ID, LookedAt: time.Now().Add(-7 * time.Hour).Unix(), Found: 1})
	if ready, _ := s.Ensure(ctx, ep, time.Second); !ready {
		t.Fatal("the stream it has should be ready meanwhile")
	}
	waitLookups(t, s)
	sts, _ := d.StreamsForItem(ctx, ep.ID)
	if len(sts) != 2 || sts[0].Quality != "1080p" || sts[1].Quality != qualitySD {
		t.Fatalf("streams = %+v", sts)
	}
}

func TestStreamsSortedByHeight(t *testing.T) {
	ctx := context.Background()
	_, d, eps, _ := sdShow(t, new(atomic.Bool))
	for i, q := range []string{"480p", "1080p", "720p", "2160p"} {
		st := &db.Stream{ItemID: eps[0].ID, Quality: q, InfoHash: strings.Repeat(string(rune('a'+i)), 40), FileName: "a.mkv"}
		if err := d.PutStream(ctx, st, &db.MediaFile{ItemID: eps[0].ID, LibraryID: eps[0].LibraryID}); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	sts, _ := d.StreamsForItem(ctx, eps[0].ID)
	for _, st := range sts {
		got = append(got, st.Quality)
	}
	if strings.Join(got, " ") != "2160p 1080p 720p 480p" {
		t.Errorf("order = %v", got)
	}
}

// Qualities the owner didn't select stand in, best first, when those selected
// have nothing.
func TestUnselectedQualityFallback(t *testing.T) {
	ctx := context.Background()
	hash := func(c string) string { return strings.Repeat(c, 40) }
	names := map[string]string{"2160p": hash("a"), "1080p": hash("b"), "720p": hash("c"), "": hash("d")}
	for _, c := range []struct {
		name     string
		selected []string
		there    []string
		want     string
	}{
		{"720p when 4K and 1080p find nothing", []string{"2160p", "1080p"}, []string{"720p", ""}, "720p"},
		{"720p unused beside 1080p", []string{"2160p", "1080p"}, []string{"1080p", "720p", ""}, "1080p"},
		{"1080p when it's off", []string{"2160p"}, []string{"1080p", "720p", ""}, "1080p"},
		{"1080p when only 720p is selected and missing", []string{"720p"}, []string{"1080p", ""}, "1080p"},
		{"selected 720p over an unselected 1080p", []string{"720p"}, []string{"1080p", "720p"}, "720p"},
		{"unselected 4K stays out", []string{"1080p"}, []string{"2160p", ""}, "480p"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var rows []string
			prov := &fakeProvider{cached: map[string][]RemoteFile{}}
			for _, q := range c.there {
				name := strings.TrimSuffix("Movie.2001."+q, ".") + ".BluRay-GRP"
				rows = append(rows, fmt.Sprintf(`{"name":"x","title":"%s","infoHash":"%s"}`, name, names[q]))
				prov.cached[names[q]] = []RemoteFile{{ID: "1", Name: name + ".mkv", Size: 4 << 30}}
			}
			addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"streams":[%s]}`, strings.Join(rows, ","))
			}))
			defer addon.Close()
			d, err := db.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			cfg := &config.Config{Streaming: config.StreamingConfig{Enabled: true, Qualities: c.selected, PerQuality: 2,
				Addons: []config.AddonConfig{{Name: "fake", URL: addon.URL + "/manifest.json", Enabled: true}}}}
			s := New(Deps{Cfg: cfg, DB: d, TMDB: tmdb.New("test", "en-US", d), Hub: library.NewHub()})
			s.testProviders = []Provider{prov}
			lib, _ := d.StreamLibrary(ctx, "movies")
			it := &db.Item{LibraryID: lib.ID, Kind: "movie", MatchKey: "tmdb:9", Title: "Movie", Year: 2001, TMDBID: 9, IMDBID: "tt9", SeasonNumber: -1, EpisodeNumber: -1}
			_ = d.InsertItem(ctx, it)
			if ready, err := s.Ensure(ctx, it, 20*time.Second); !ready || err != nil {
				t.Fatalf("ensure = %v, %v", ready, err)
			}
			waitLookups(t, s)
			sts, _ := d.StreamsForItem(ctx, it.ID)
			if len(sts) != 1 || sts[0].Quality != c.want {
				t.Fatalf("streams = %+v, want one %s", sts, c.want)
			}
		})
	}
}
