package streaming

import (
	"bytes"
	"context"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/idle"
	"github.com/LTAGROUP/wrentv/internal/library"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/usenet/usenettest"
)

const dlRelease = "Movie.2024.1080p.WEB-DL-GRP"

// postedMovie is a service with one movie, posted with PAR2 files.
func postedMovie(t *testing.T) (*Service, *config.Config, *db.Item, *usenettest.Server, []byte) {
	ctx := context.Background()
	video := make([]byte, 600_000)
	rand.New(rand.NewSource(1)).Read(video)
	copy(video, []byte{0x1a, 0x45, 0xdf, 0xa3})
	ns := usenettest.New(t)
	ns.Post(dlRelease+".mkv", video, 20_000)
	for _, f := range usenettest.Par2([]usenettest.File{{Name: dlRelease + ".mkv", Data: video}}, 8000, 16) {
		ns.Post(f.Name, f.Data, 20_000)
	}
	ix := fakeIndexer(t, map[string][]byte{dlRelease: ns.NZB()}, map[string]int64{dlRelease: int64(len(video))}, new(atomic.Int32))
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	cfg := &config.Config{DataDir: t.TempDir(), Streaming: config.StreamingConfig{Enabled: true, Qualities: []string{"1080p"}, PerQuality: 1, Usenet: true,
		Indexers:    []config.IndexerConfig{{Name: "fake", URL: ix.URL + "/api", APIKey: "ixkey", Enabled: true}},
		NewsServers: []config.NewsServerConfig{{Host: ns.Host, Port: ns.Port, Username: "me", Password: "secret", Connections: 4, Enabled: true}}}}
	s := New(Deps{Cfg: cfg, DB: d, TMDB: tmdb.New("test", "en-US", d), Hub: library.NewHub()})
	s.testProviders = []Provider{}
	lib, _ := d.StreamLibrary(ctx, "movies")
	it := &db.Item{LibraryID: lib.ID, Kind: "movie", MatchKey: "tmdb:2", Title: "Movie", Year: 2024, TMDBID: 2, IMDBID: "tt0000002", SeasonNumber: -1, EpisodeNumber: -1}
	d.InsertItem(ctx, it)
	if ready, err := s.Ensure(ctx, it, 20*time.Second); !ready || err != nil {
		t.Fatalf("ensure = %v, %v", ready, err)
	}
	waitLookups(t, s)
	return s, cfg, it, ns, video
}

// A download whose post lost articles is repaired, also when it was cut off
// and picked up again after them.
func TestDownloadRepaired(t *testing.T) {
	ctx := context.Background()
	s, _, it, ns, video := postedMovie(t)
	sts, _ := s.DB.StreamsForItem(ctx, it.ID)
	if len(sts) != 1 {
		t.Fatalf("streams = %+v", sts)
	}
	// Not kept from the lookup.
	s.usenet.cache = nil
	for _, part := range []int{3, 4, 17, 30} {
		ns.Remove(dlRelease+".mkv", part)
	}
	path := filepath.Join(t.TempDir(), "movie.mkv.partial")
	run := &runningDownload{}
	if err := s.fetch(ctx, sts[0], path, run); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, video) {
		t.Fatal("the repaired file isn't the one posted")
	}
	for _, x := range []string{gapsExt, ".repair"} {
		if _, err := os.Stat(path + x); err == nil {
			t.Fatalf("%s left behind", x)
		}
	}

	// Half of it, with two gaps, from before a restart.
	half := bytes.Clone(video[:350_000])
	clear(half[40_000:80_000])
	clear(half[320_000:340_000])
	os.WriteFile(path, half, 0o644)
	os.WriteFile(path+gapsExt, []byte(`[{"file":0,"seg":2},{"file":0,"seg":3},{"file":0,"seg":16}]`), 0o644)
	if err := s.fetch(ctx, sts[0], path, &runningDownload{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, video) {
		t.Fatal("the resumed file isn't the one posted")
	}
}

// A player of a stream that's being downloaded reads what the download has.
func TestPlayerSharesDownload(t *testing.T) {
	ctx := context.Background()
	s, _, it, _, video := postedMovie(t)
	files, _ := s.DB.FilesForItem(ctx, it.ID)
	src, err := s.Source(ctx, files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if !s.watched(files[0].StreamID) {
		t.Fatal("an open stream isn't watched")
	}
	path := filepath.Join(t.TempDir(), "movie.mkv.partial")
	// A mark in the download's copy shows which one was read. 200,000 to
	// 220,000 is missing from it.
	mine := bytes.Clone(video[:400_000])
	mine[1000] ^= 0xFF
	clear(mine[200_000:220_000])
	os.WriteFile(path, mine, 0o644)
	run := &runningDownload{gaps: [][2]int64{{200_000, 220_000}}}
	run.bytes.Store(400_000)
	run.share(files[0].StreamID, path)
	s.mu.Lock()
	s.dlRunning["x"] = run
	s.mu.Unlock()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	src.(http.Handler).ServeHTTP(rec, req)
	want := bytes.Clone(video)
	want[1000] ^= 0xFF
	if !bytes.Equal(rec.Body.Bytes(), want) {
		t.Fatalf("read %d bytes, not the download's then the network's", rec.Body.Len())
	}
}

// Downloads wait for whoever is watching unless the owner says they needn't,
// and end up as files in the library.
func TestDownloadWhilePlaying(t *testing.T) {
	ctx := context.Background()
	s, cfg, it, ns, video := postedMovie(t)
	s.Scanner = library.NewScanner(s.DB, s.TMDB, s.Hub, library.Options{})
	s.SetIdle(&idle.Gate{Watching: func() bool { return true }})
	lib := &db.Library{Name: "Films", Type: "movies", Source: "files", Paths: []string{t.TempDir()}}
	if err := s.DB.CreateLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	cfg.Streaming.MovieLibrary = lib.ID
	s.usenet.cache = nil
	ns.Remove(dlRelease+".mkv", 9)
	dl, err := s.QueueDownload(ctx, it, "")
	if err != nil {
		t.Fatal(err)
	}
	s.startDownloads(ctx)
	if got, _ := s.DB.GetDownload(ctx, dl.ID); got.Status != "queued" {
		t.Fatalf("started while someone watched: %s", got.Status)
	}
	cfg.Streaming.DownloadWhilePlaying = true
	s.startDownloads(ctx)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		got, _ := s.DB.GetDownload(ctx, dl.ID)
		if got.Status == "done" {
			dl = got
			break
		}
		if got.Status == "failed" || time.Now().After(deadline) {
			t.Fatalf("download %s: %s", got.Status, got.Error)
		}
	}
	if got, _ := os.ReadFile(dl.Path); !bytes.Equal(got, video) {
		t.Fatal("the file isn't the one posted")
	}
	left, _ := os.ReadDir(filepath.Dir(dl.Path))
	if len(left) != 1 {
		t.Fatalf("left behind: %v", left)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if f, err := s.DB.FileByPath(ctx, dl.Path); err == nil && f != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the file isn't in the library")
		}
	}
}
