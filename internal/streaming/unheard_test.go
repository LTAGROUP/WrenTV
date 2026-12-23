package streaming

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/breaker"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/netguard"
	"github.com/LTAGROUP/wrentv/internal/usenet"
)

type deafProvider struct {
	fakeProvider
	err error
}

func (p *deafProvider) Check(context.Context, []string) (map[string]bool, bool, error) {
	return nil, true, p.err
}
func (p *deafProvider) Add(context.Context, string, string) (*Torrent, error) { return nil, p.err }
func (p *deafProvider) Link(context.Context, string, string) (string, error)  { return "", p.err }

func storedStream(t *testing.T, s *Service, st db.Stream) string {
	t.Helper()
	ctx := context.Background()
	lib, err := s.DB.StreamLibrary(ctx, "movies")
	if err != nil {
		t.Fatal(err)
	}
	it := &db.Item{LibraryID: lib.ID, Kind: "movie", MatchKey: "tmdb:7", Title: "Film", TMDBID: 7, SeasonNumber: -1, EpisodeNumber: -1}
	if err := s.DB.InsertItem(ctx, it); err != nil {
		t.Fatal(err)
	}
	st.ItemID, st.Quality = it.ID, "1080p"
	if err := s.DB.PutStream(ctx, &st, &db.MediaFile{ItemID: it.ID, LibraryID: lib.ID, Size: 100}); err != nil {
		t.Fatal(err)
	}
	return st.ID
}

func stillStored(t *testing.T, s *Service, id string) {
	t.Helper()
	st, err := s.DB.GetStream(context.Background(), id)
	if err != nil || st.Failures != 0 {
		t.Fatalf("stored stream = %+v, %v; want it untouched", st, err)
	}
}

func TestUnheardProviderKeepsStream(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	for name, c := range map[string]struct {
		err   error
		pause bool
		ref   string
	}{
		"paused":               {pause: true, ref: "t-1"},
		"paused, adding again": {pause: true},
		"refused link":         {err: outageError{refused}, ref: "t-1"},
		"refused add":          {err: refused},
		"rate limited":         {err: ErrRateLimited},
		"key rejected":         {err: errKeyRejected, ref: "t-1"},
	} {
		t.Run(name, func(t *testing.T) {
			s := bareService(t)
			s.testProviders = []Provider{&deafProvider{err: c.err}}
			st := db.Stream{InfoHash: strings.Repeat("e", 40), FileName: "Film.mkv", Size: 100, Provider: "torbox", ProviderRef: c.ref}
			if c.ref != "" {
				st.ProviderFile = "1"
			}
			id := storedStream(t, s, st)
			if c.pause {
				if err := s.health.setPaused(context.Background(), SourceID(KindDebrid, "torbox"), "torbox", true); err != nil {
					t.Fatal(err)
				}
			}
			for range 3 {
				if _, _, err := s.linkFor(context.Background(), id, false); err == nil || errors.Is(err, ErrUnavailable) {
					t.Fatalf("err = %v, want the source's own", err)
				}
			}
			stillStored(t, s, id)
		})
	}
}

func TestUnreachableAddonLinkKeepsStream(t *testing.T) {
	s := bareService(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	link := srv.URL + "/film.mkv"
	srv.Close() // refused from here on
	id := storedStream(t, s, db.Stream{Link: link, Addon: "A", Release: "Film"})
	for range 3 {
		_, _, _ = s.linkFor(context.Background(), id, false)
		s.Invalidate(id)
	}
	stillStored(t, s, id)
}

// A CDN that can't be reached says nothing about the file either.
func TestRefusedCDNKeepsStream(t *testing.T) {
	s := bareService(t)
	id := storedStream(t, s, db.Stream{InfoHash: strings.Repeat("f", 40), Provider: "torbox", ProviderRef: "t", ProviderFile: "1"})
	st, err := s.DB.GetStream(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	for range 3 {
		s.cdnFailed(context.Background(), st, refused)
	}
	stillStored(t, s, id)
}

func TestHungIndexerTripsBreaker(t *testing.T) {
	old := hungAfter
	hungAfter = 0
	t.Cleanup(func() { hungAfter = old })
	s := bareService(t)
	began := time.Now()
	failure := &breaker.Failure{Message: "not answering"}

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	for range 5 {
		s.report(gone, "indexer:x", "x", failure, began)
	}
	if !s.health.breaker("indexer:x", "x").Allow() {
		t.Fatal("a viewer leaving counted against the source")
	}
	late, stop := context.WithDeadline(context.Background(), began)
	defer stop()
	for range 3 {
		s.report(late, "indexer:x", "x", failure, began)
	}
	if s.health.breaker("indexer:x", "x").Allow() {
		t.Fatal("a source that never answers was not set aside")
	}
}

func TestMetadataAddressRefused(t *testing.T) {
	redirect := httptest.NewServer(http.RedirectHandler("http://169.254.169.254/latest/", http.StatusFound))
	defer redirect.Close()
	for name, c := range map[string]*http.Client{"addon": addonClient, "cdn": upstream} {
		for _, u := range []string{"http://169.254.169.254/latest/", redirect.URL} {
			resp, err := c.Get(u)
			if err == nil {
				resp.Body.Close()
			}
			if !errors.Is(err, netguard.ErrBlocked) {
				t.Errorf("%s %s: %v, want blocked", name, u, err)
			}
		}
	}
}

// A closed source joins no cache: nothing would ever leave it.
func TestNoCacheAfterClose(t *testing.T) {
	src := &debridSource{svc: bareService(t), served: 1}
	_ = src.Close()
	if src.cache() != nil || src.stop != nil {
		t.Fatal("a closed source joined the cache")
	}
}

func TestFailingIndexerAskedOnce(t *testing.T) {
	var searches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") != "caps" {
			searches.Add(1)
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	ix := usenet.Indexer{Name: "x", URL: srv.URL + "/api", APIKey: "k"}
	_, err := searchIndexer(context.Background(), ix, usenet.Query{IMDB: "tt0000001", Title: "Film"})
	if err == nil || searches.Load() > 1 {
		t.Fatalf("%d searches, %v; want one", searches.Load(), err)
	}
}

// Searches held back by a cooldown send nothing, so they count for nothing.
func TestWaitingOutACooldownIsNotAFailure(t *testing.T) {
	s := bareService(t)
	s.Cfg.Streaming.Addons = []config.AddonConfig{{Name: "Cooling", URL: "https://addon.example.test/manifest.json", Enabled: true}}
	_ = addonGuard("Cooling").block(time.Minute)
	jobs := s.addonJobs(usenet.Query{IMDB: "tt0000001"})
	if len(jobs) != 1 {
		t.Fatalf("%d jobs", len(jobs))
	}
	for range 5 {
		if _, err := jobs[0].run(context.Background()); !errors.Is(err, ErrRateLimited) {
			t.Fatal(err)
		}
	}
	if !s.health.breaker(jobs[0].id, jobs[0].name).Allow() {
		t.Fatal("the addon was set aside for searches never sent")
	}
}
