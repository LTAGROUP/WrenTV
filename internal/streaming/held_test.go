package streaming

import (
	"context"
	"errors"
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
)

// One device's trouble with a stream doesn't take it from another that's
// playing it: new plays look past it, and it goes when the player closes.
func TestStreamKeptWhileAnotherDevicePlaysIt(t *testing.T) {
	ctx := context.Background()
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", "bytes 0-0/100")
		w.WriteHeader(http.StatusPartialContent)
		w.Write([]byte{0})
	}))
	defer cdn.Close()
	hash := strings.Repeat("d", 40)
	drops := map[string]func(*Service, *db.Stream){
		"fails twice":  func(s *Service, st *db.Stream) { s.PlaybackFailed(ctx, st.ID); s.PlaybackFailed(ctx, st.ID) },
		"wrong length": func(s *Service, st *db.Stream) { s.Reject(st.ID, "too short") },
		"CDN won't serve": func(s *Service, st *db.Stream) {
			s.cdnFailed(ctx, st, cdnError{404, "404"})
			s.cdnFailed(ctx, st, cdnError{404, "404"})
		},
	}
	for name, drop := range drops {
		t.Run(name, func(t *testing.T) {
			d, err := db.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			cfg := &config.Config{Streaming: config.StreamingConfig{Enabled: true, Qualities: []string{"1080p"}}}
			s := New(Deps{Cfg: cfg, DB: d, TMDB: tmdb.New("test", "en-US", d), Hub: library.NewHub()})
			s.testProviders = []Provider{&fakeProvider{cdn: cdn.URL, cached: map[string][]RemoteFile{hash: {{ID: "1", Name: "Film.1080p.mkv", Size: 100}}}}}
			lib, _ := d.StreamLibrary(ctx, "movies")
			it := &db.Item{LibraryID: lib.ID, Kind: "movie", MatchKey: "tmdb:5", Title: "Film", TMDBID: 5, SeasonNumber: -1, EpisodeNumber: -1}
			d.InsertItem(ctx, it)
			st := &db.Stream{ItemID: it.ID, Quality: "1080p", InfoHash: hash, FileName: "Film.1080p.mkv", Size: 100,
				Provider: "torbox", ProviderRef: "t-" + hash, ProviderFile: "1"}
			if err := d.PutStream(ctx, st, &db.MediaFile{ItemID: it.ID, LibraryID: lib.ID, Size: 100}); err != nil {
				t.Fatal(err)
			}
			files, _ := d.FilesForItem(ctx, it.ID)
			first, err := s.Source(ctx, files[0])
			if err != nil {
				t.Fatal(err)
			}
			second, err := s.Source(ctx, files[0])
			if err != nil {
				t.Fatal(err)
			}
			drop(s, st)
			second.Close()
			waitLookups(t, s)

			if _, err := d.GetStream(ctx, st.ID); err != nil {
				t.Fatalf("taken from the device playing it: %v", err)
			}
			if _, _, err := s.linkFor(ctx, st.ID, true); err != nil {
				t.Fatalf("the device playing it can't renew its link: %v", err)
			}
			if fit, _ := s.Fit(ctx, it); len(fit) != 0 {
				t.Fatal("still offered to new plays")
			}
			if err := s.Forget(ctx, it.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := d.GetStream(ctx, st.ID); err != nil {
				t.Fatalf("looking for new streams took it: %v", err)
			}
			first.Close()
			if _, err := d.GetStream(ctx, st.ID); !errors.Is(err, db.ErrNotFound) {
				t.Fatalf("still stored once nobody plays it: %v", err)
			}
		})
	}
}

// Finding a stream again keeps the ids players know it by.
func TestStoredAgainKeepsItsIDs(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	lib, _ := d.StreamLibrary(ctx, "movies")
	it := &db.Item{LibraryID: lib.ID, Kind: "movie", MatchKey: "tmdb:5", Title: "Film", TMDBID: 5, SeasonNumber: -1, EpisodeNumber: -1}
	d.InsertItem(ctx, it)
	put := func() (string, string) {
		st, f := &db.Stream{ItemID: it.ID, Quality: "1080p", InfoHash: "a", FileName: "f.mkv"}, &db.MediaFile{ItemID: it.ID, LibraryID: lib.ID}
		if err := d.PutStream(ctx, st, f); err != nil {
			t.Fatal(err)
		}
		return st.ID, f.ID
	}
	s1, f1 := put()
	if s2, f2 := put(); s1 != s2 || f1 != f2 {
		t.Fatalf("ids changed: %s/%s, then %s/%s", s1, f1, s2, f2)
	}
	if files, _ := d.FilesForItem(ctx, it.ID); len(files) != 1 {
		t.Fatalf("files = %d", len(files))
	}
}

// A title that has a stream isn't searched again when it's opened or played,
// however few it has, until one of them is dropped.
func TestTitleWithAStreamIsNotSearchedAgain(t *testing.T) {
	ctx := context.Background()
	var asked atomic.Int32
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		_, _ = w.Write([]byte(`{"streams":[]}`))
	}))
	defer addon.Close()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	cfg := &config.Config{Streaming: config.StreamingConfig{Enabled: true, Qualities: []string{"2160p", "1080p"}, PerQuality: 3,
		Addons: []config.AddonConfig{{Name: "fake", URL: addon.URL + "/manifest.json", Enabled: true}}}}
	s := New(Deps{Cfg: cfg, DB: d, TMDB: tmdb.New("test", "en-US", d), Hub: library.NewHub()})
	lib, _ := d.StreamLibrary(ctx, "movies")
	it := &db.Item{LibraryID: lib.ID, Kind: "movie", MatchKey: "tmdb:9", Title: "Movie", TMDBID: 9, IMDBID: "tt9", SeasonNumber: -1, EpisodeNumber: -1}
	_ = d.InsertItem(ctx, it)
	for i := range 2 {
		st := &db.Stream{ItemID: it.ID, Quality: "1080p", InfoHash: strings.Repeat(string(rune('a'+i)), 40), FileName: "Movie.mkv", Release: "Movie.2024.1080p.WEB-DL-GRP"}
		if err := d.PutStream(ctx, st, &db.MediaFile{ItemID: it.ID, LibraryID: lib.ID}); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-30 * 24 * time.Hour).Unix()
	_ = d.PutStreamLookup(ctx, db.StreamLookup{ItemID: it.ID, LookedAt: old, Found: 2})
	if ready, _ := s.Ensure(ctx, it, time.Second); !ready {
		t.Fatal("its streams should be ready")
	}
	waitLookups(t, s)
	if n := asked.Load(); n != 0 {
		t.Fatalf("searched again %d times", n)
	}
	sts, _ := d.StreamsForItem(ctx, it.ID)
	s.remove(ctx, sts[0], "")
	_, _ = s.Ensure(ctx, it, time.Second)
	waitLookups(t, s)
	if asked.Load() == 0 {
		t.Fatal("a dropped stream should be replaced")
	}
}
