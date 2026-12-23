package streaming

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/breaker"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/usenet"
)

func bareService(t *testing.T) *Service {
	t.Helper()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return New(Deps{Cfg: &config.Config{DataDir: t.TempDir(), Streaming: config.StreamingConfig{Enabled: true}}, DB: d})
}

func quickResume(s *Service) *Service {
	s.stallAfter, s.resumeDelay = 300*time.Millisecond, time.Millisecond
	return s
}

// flakyCDN serves data, doing something wrong to the first faults responses.
func flakyCDN(t *testing.T, data []byte, faults int32, fault string) (*httptest.Server, *atomic.Int32) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) > faults {
			http.ServeContent(w, r, "film.mkv", time.Time{}, bytes.NewReader(data))
			return
		}
		start, end, ok := parseRange(r.Header.Get("Range"), int64(len(data)))
		if !ok {
			t.Errorf("bad range %q", r.Header.Get("Range"))
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.Header().Set("Content-Length", fmt.Sprint(end-start+1))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(data[start : start+(end-start+1)/2])
		w.(http.Flusher).Flush()
		switch fault {
		case "drop":
			panic(http.ErrAbortHandler)
		case "stall":
			<-r.Context().Done()
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

func random(n int) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(7)).Read(b)
	return b
}

// A response that breaks or stops partway carries on from the next byte, and
// the reader sees one body.
func TestResumeAfterDisconnectAndStall(t *testing.T) {
	data := random(1 << 20)
	for _, fault := range []string{"drop", "stall"} {
		cdn, requests := flakyCDN(t, data, 3, fault)
		src := &debridSource{svc: quickResume(bareService(t)), streamID: "s", size: int64(len(data)), name: "film.mkv", url: cdn.URL}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Range", "bytes=100-")
		src.ServeHTTP(rec, req)
		if rec.Code != http.StatusPartialContent || !bytes.Equal(rec.Body.Bytes(), data[100:]) {
			t.Fatalf("%s: status %d, %d of %d bytes", fault, rec.Code, rec.Body.Len(), len(data)-100)
		}
		if requests.Load() < 4 {
			t.Fatalf("%s: only %d requests", fault, requests.Load())
		}
	}
}

// A slow but steady response isn't taken for a stalled one.
func TestSlowDripIsNotAStall(t *testing.T) {
	data := random(10 * 1024)
	var requests atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Length", fmt.Sprint(len(data)))
		for i := 0; i < len(data); i += 1024 {
			w.Write(data[i : i+1024])
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
	}))
	defer cdn.Close()
	src := &debridSource{svc: quickResume(bareService(t)), streamID: "s", size: int64(len(data)), name: "film.mkv", url: cdn.URL}
	rec := httptest.NewRecorder()
	src.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !bytes.Equal(rec.Body.Bytes(), data) || requests.Load() != 1 {
		t.Fatalf("%d bytes in %d requests", rec.Body.Len(), requests.Load())
	}
}

// An expired link is replaced and the read goes on.
func TestExpiredLinkRefreshed(t *testing.T) {
	ctx := context.Background()
	data := random(4096)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/ref/") {
			http.Error(w, "expired", http.StatusBadRequest)
			return
		}
		http.ServeContent(w, r, "film.mkv", time.Time{}, bytes.NewReader(data))
	}))
	defer cdn.Close()
	s := bareService(t)
	s.testProviders = []Provider{&fakeProvider{cdn: cdn.URL}}
	lib, _ := s.DB.StreamLibrary(ctx, "movies")
	it := &db.Item{LibraryID: lib.ID, Kind: "movie", MatchKey: "tmdb:1", Title: "Movie", SeasonNumber: -1, EpisodeNumber: -1}
	s.DB.InsertItem(ctx, it)
	st := &db.Stream{ItemID: it.ID, Quality: "1080p", InfoHash: strings.Repeat("a", 40), Provider: "torbox",
		ProviderRef: "ref", ProviderFile: "1", Size: int64(len(data)), Release: "Movie.1080p"}
	if err := s.DB.PutStream(ctx, st, &db.MediaFile{ItemID: it.ID, LibraryID: lib.ID}); err != nil {
		t.Fatal(err)
	}
	src := &debridSource{svc: s, streamID: st.ID, size: st.Size, name: "film.mkv", url: cdn.URL + "/old"}
	rec := httptest.NewRecorder()
	src.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !bytes.Equal(rec.Body.Bytes(), data) {
		t.Fatalf("status %d, %d bytes", rec.Code, rec.Body.Len())
	}
}

// A timeout or "slow down" never puts a release on the bad list; two error
// answers from the CDN do.
func TestCDNFailuresAndTheBadList(t *testing.T) {
	ctx := context.Background()
	s := bareService(t)
	st := &db.Stream{ID: "x", ItemID: "i", InfoHash: strings.Repeat("b", 40), Release: "Movie.1080p"}
	busy := cdnError{http.StatusTooManyRequests, "429"}
	s.cdnFailed(ctx, st, busy)
	s.cdnFailed(ctx, st, busy)
	s.cdnFailed(ctx, st, context.DeadlineExceeded)
	s.cdnFailed(ctx, st, context.DeadlineExceeded)
	if rows, _ := s.BlockedReleases(ctx); len(rows) != 0 {
		t.Fatalf("a passing fault was remembered: %+v", rows)
	}
	gone := cdnError{http.StatusNotFound, "404"}
	s.cdnFailed(ctx, st, gone)
	s.cdnFailed(ctx, st, gone)
	if rows, _ := s.BlockedReleases(ctx); len(rows) != 1 || rows[0].Class != BadFailedPlayback {
		t.Fatalf("list = %+v", rows)
	}
}

func TestBadListSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	s := bareService(t)
	auto := Release{InfoHash: strings.Repeat("c", 40), Name: "Auto"}
	s.bad.add(db.BadRelease{Key: ReleaseDigest(auto), Class: BadCorrupt, Name: auto.Name}, 1000*time.Hour*24)
	post := Release{NZB: "https://indexer.test/get?apikey=hush", Name: "Post"}
	s.bad.useServers("one")
	s.markMissing(post, 1, 2)
	owner := Release{InfoHash: strings.Repeat("d", 40)}
	if err := s.Block(ctx, ReleaseDigest(owner), "torrent", "Mine", "", ""); err != nil {
		t.Fatal(err)
	}
	// Restart.
	s = New(Deps{Cfg: s.Cfg, DB: s.DB})
	s.bad.useServers("one")
	if !s.isDead(auto) || !s.isDead(owner) || !s.wasMissing(post, 1, 2) {
		t.Fatal("the list didn't survive")
	}
	rows, _ := s.BlockedReleases(ctx)
	for _, b := range rows {
		if strings.Contains(b.Key, "hush") {
			t.Fatal("a key was stored")
		}
		if b.Auto && b.ExpiresAt-b.CreatedAt > int64(maxBadFor/time.Second) {
			t.Fatalf("automatic entry lasts too long: %+v", b)
		}
		if !b.Auto && b.ExpiresAt != 0 {
			t.Fatalf("the owner's entry expires: %+v", b)
		}
	}
	// Other servers may have what these lacked.
	s.bad.useServers("two")
	if s.wasMissing(post, 1, 2) || !s.isDead(auto) {
		t.Fatal("changing servers should clear only missing entries")
	}
}

func TestIndexerErrorsAndBreaker(t *testing.T) {
	ctx := withPurpose(context.Background(), PurposeOpen)
	var status atomic.Int32
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if status.Load() == 429 {
			w.Header().Set("Retry-After", "600")
		}
		w.WriteHeader(int(status.Load()))
		fmt.Fprint(w, `<error code="100" description="Incorrect user credentials sekrit"/>`)
	}))
	defer srv.Close()
	for _, c := range []struct {
		status int
		auth   bool
	}{{429, false}, {401, true}} {
		status.Store(int32(c.status))
		_, err := (usenet.Indexer{Name: "ix", URL: srv.URL, APIKey: "sekrit"}).Search(ctx, usenet.Query{IMDB: "tt1"})
		if err == nil || strings.Contains(err.Error(), "sekrit") {
			t.Fatalf("error = %v", err)
		}
		f := indexerFailure(err)
		if f == nil || f.Auth != c.auth || c.status == 429 && f.RetryAfter != 10*time.Minute {
			t.Fatalf("%d: failure = %+v", c.status, f)
		}
	}
	s := bareService(t)
	for range 3 {
		s.report(ctx, "indexer:ix", "ix", &breaker.Failure{Message: "down"}, time.Now())
	}
	if st := s.SourceState("indexer:ix", "ix"); st.State != breaker.Down || st.Until == 0 {
		t.Fatalf("state = %+v", st)
	}
	// A cancelled request says nothing.
	done, cancel := context.WithCancel(ctx)
	cancel()
	for range 5 {
		s.report(done, "indexer:other", "other", &breaker.Failure{Message: "down"}, time.Now())
	}
	if st := s.SourceState("indexer:other", "other"); st.State == breaker.Down {
		t.Fatal("cancelled requests opened the breaker")
	}
	// The state survives a restart.
	again := New(Deps{Cfg: s.Cfg, DB: s.DB})
	if st := again.SourceState("indexer:ix", "ix"); st.State != breaker.Down {
		t.Fatalf("after restart = %+v", st)
	}
}

// A debrid service that keeps failing is left alone, except for a viewer
// with nowhere else to go.
func TestDebridBreakerGate(t *testing.T) {
	s := bareService(t)
	p := &failingProvider{err: outageError{errors.New("502")}}
	w := s.watch(p)
	bg := context.Background()
	for range 6 {
		_, _ = w.Add(bg, "h", "m")
	}
	if p.calls != 3 {
		t.Fatalf("asked %d times, want 3", p.calls)
	}
	if _, err := w.Add(withPurpose(bg, PurposePlay), "h", "m"); p.calls != 4 || err == nil {
		t.Fatalf("a viewer with no other source: %d calls", p.calls)
	}
}

type failingProvider struct {
	fakeProvider
	err   error
	calls int
}

func (f *failingProvider) Add(context.Context, string, string) (*Torrent, error) {
	f.calls++
	return nil, f.err
}

// A lookup stops waiting for a slow source once another has answered, and
// what the slow one sends later is used next time.
func TestSearchDoesNotWaitForStragglers(t *testing.T) {
	old := searchGrace
	searchGrace = 100 * time.Millisecond
	defer func() { searchGrace = old }()
	s := bareService(t)
	release := make(chan struct{})
	var slowRuns atomic.Int32
	jobs := []sourceJob{
		{id: "indexer:fast", name: "fast", run: func(context.Context) ([]Release, error) { return []Release{{Name: "a"}}, nil }},
		{id: "indexer:slow", name: "slow", run: func(context.Context) ([]Release, error) {
			slowRuns.Add(1)
			<-release
			return []Release{{Name: "b"}}, nil
		}},
	}
	began := time.Now()
	if got := s.gather(context.Background(), "q", jobs); len(got) != 1 || time.Since(began) > 2*time.Second {
		t.Fatalf("got %d answers after %s", len(got), time.Since(began))
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for {
		if got := s.gather(context.Background(), "q", jobs); len(got) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the late results were never used")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPruneKeepsReferencedNZBs(t *testing.T) {
	ctx := context.Background()
	s := bareService(t)
	s.Cfg.Storage.NZBMaxGB = 2500.0 / (1 << 30) // room for two and a half
	links := []string{"https://ix.test/1", "https://ix.test/2", "https://ix.test/3", "https://ix.test/4"}
	for i, l := range links {
		s.keepNZB(s.nzbPath(l), make([]byte, 1000))
		at := time.Now().Add(time.Duration(i-10) * time.Hour)
		if err := os.Chtimes(s.nzbPath(l), at, at); err != nil {
			t.Fatal(err)
		}
	}
	// The oldest is what a stored stream plays from.
	lib, _ := s.DB.StreamLibrary(ctx, "movies")
	it := &db.Item{LibraryID: lib.ID, Kind: "movie", MatchKey: "tmdb:1", Title: "Movie", SeasonNumber: -1, EpisodeNumber: -1}
	s.DB.InsertItem(ctx, it)
	if err := s.DB.PutStream(ctx, &db.Stream{ItemID: it.ID, Quality: "1080p", Kind: "usenet", NZB: links[0]},
		&db.MediaFile{ItemID: it.ID, LibraryID: lib.ID}); err != nil {
		t.Fatal(err)
	}
	freed, n, err := s.PruneNZBs(ctx)
	if err != nil || n != 2 || freed != 2000 {
		t.Fatalf("pruned %d files, %d bytes, %v", n, freed, err)
	}
	for i, want := range []bool{true, false, false, true} {
		if _, err := os.Stat(s.nzbPath(links[i])); (err == nil) != want {
			t.Fatalf("NZB %d kept = %v, want %v", i+1, err == nil, want)
		}
	}
}

func TestChunkBudgetShared(t *testing.T) {
	s := &Service{}
	var srcs []*debridSource
	for i := range 20 {
		src := &debridSource{svc: s, streamID: fmt.Sprint(i % 10), served: 1 << 30}
		src.cache()
		srcs = append(srcs, src)
	}
	if n := len(s.chunkPool.files); n != 10 {
		t.Fatalf("%d caches for 10 files", n)
	}
	for _, f := range s.chunkPool.files {
		if f.cache.max != chunkFloor/chunkSize {
			t.Fatalf("each file keeps %d chunks, want %d", f.cache.max, chunkFloor/chunkSize)
		}
	}
	for _, src := range srcs {
		src.Close()
	}
	if len(s.chunkPool.files) != 0 {
		t.Fatal("caches left open")
	}
}

func TestProfiles(t *testing.T) {
	ctx := context.Background()
	s := bareService(t)
	away, err := s.SaveProfile(ctx, Profile{Name: "Away", Applies: ProfileApplies{Network: NetworkAway},
		Spec: ProfileSpec{Qualities: []string{"720p", "1080p"}, MaxSizeGB: 5}})
	if err != nil {
		t.Fatal(err)
	}
	if p := s.ProfileFor(ctx, "u", "d", false); p.ID != away.ID {
		t.Fatalf("away viewer got %q", p.Name)
	}
	if p := s.ProfileFor(ctx, "u", "d", true); p.ID != "" {
		t.Fatalf("home viewer got %q", p.Name)
	}
	if away.Allows(FileInfo{Quality: "2160p"}) || away.Allows(FileInfo{Quality: "1080p", Size: 9 << 30}) {
		t.Fatal("allowed what it shouldn't")
	}
	if away.Rank(FileInfo{Quality: "720p"}) <= away.Rank(FileInfo{Quality: "1080p"}) {
		t.Fatal("qualities ranked out of order")
	}
	if got := s.qualities(); !strings.Contains(strings.Join(got, " "), "720p") {
		t.Fatalf("looked up %v", got)
	}
}
