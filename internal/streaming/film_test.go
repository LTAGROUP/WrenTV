package streaming

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/library"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/usenet"
)

func TestCameraCopies(t *testing.T) {
	for _, n := range []string{"Avengers.Doomsday.2026.1080p.HDCAMRip.x264", "Film.2026.1080pHDCAMRip", "Film.2026.HDCAM.1080p", "Film 2026 CAMRip 1080p",
		"Film.2026.1080p.HDTS-GRP", "Film.2026.1080p.HD-TS", "Film.2026.TSRip.1080p", "Film.2026.1080p.TELESYNC", "Film_2026_1080p_HQCAM_x264",
		"Film.2026.1080p.HDTC", "Film.2026.DVDScr", "Film.2026.WEBScreener.1080p", "Film.2026.PreDVDRip.1080p", "Film.2026.V2.CAM.1080p"} {
		if !isJunk(n) || !isCam(n) {
			t.Errorf("%q got through", n)
		}
	}
	for _, n := range []string{"Film.2026.1080p.WEB-DL.DDP5.1.H.264-GRP", "Camelot.1967.1080p.BluRay", "Webcam.Stories.2020.1080p.WEB-DL", "Film.2026.1080p.ts",
		"Show.S01E01.1080p.HDTV.x264", "The.Camp.2023.1080p.WEBRip", "Film.2024.2160p.UHD.BluRay.REMUX.DTS-HD.MA.5.1", "Scream.1996.1080p.BluRay"} {
		if isCam(n) {
			t.Errorf("%q taken for a camera copy", n)
		}
	}
}

func TestFilmTurnsDown(t *testing.T) {
	sunrise := film{title: "The Hunger Games: Sunrise on the Reaping", year: 2026, early: true}
	dune := film{title: "Dune: Part Three", year: 2026, early: true}
	for _, c := range []struct {
		f          film
		name, file string
		want       string
	}{
		{sunrise, "The.Hunger.Games.Mockingjay.Part.2.2015.1080p.BluRay.x264-GRP", "", reasonOtherFilm},
		{sunrise, "The Hunger Games Mockingjay Part 2 1080p WEB-DL", "", reasonOtherFilm},
		{sunrise, "The.Hunger.Games.Sunrise.on.the.Reaping.2026.1080p.WEB-DL-GRP", "", ""},
		{sunrise, "The.Hunger.Games.Sunrise.on.the.Reaping.2026.1080p.WEB-DL-GRP", "The.Hunger.Games.Catching.Fire.2013.mkv", reasonOtherFilm},
		{dune, "Dune.Part.Three.2026.1080p.x264-GRP", "", reasonNoSource},
		{dune, "Dune.Part.Two.2024.2160p.WEB-DL", "", reasonOtherFilm},
		{dune, "Dune.Part.3.2026.2160p.AMZN.WEB-DL", "", ""},
		{dune, "Dune.Part.Three.2026.1080p.WEB.h264-ETHEL", "Dune.Part.Three.2026/readme.mkv", reasonReadMe},
		{film{title: "Dune: Part Three", year: 2026}, "Dune.Part.Three.2026.1080p.x264-GRP", "", ""},
		// Out at home: a title posted in another language is told by its year.
		{film{title: "Amélie", original: "Le Fabuleux Destin d'Amélie Poulain", year: 2001}, "Le.Fabuleux.Destin.dAmelie.2001.1080p.BluRay", "", ""},
		{film{title: "Blade Runner 2049", year: 2017}, "Blade.Runner.2049.2017.2160p.BluRay", "", ""},
		{film{title: "Blade Runner 2049", year: 2017}, "Blade.Runner.2049.2160p.BluRay", "", ""},
		{film{title: "1917", year: 2019}, "1917.2019.1080p.BluRay", "", ""},
		{film{title: "2012", year: 2009}, "2012.1080p.BluRay", "", ""},
		{film{title: "Dune", year: 2021}, "Dune.1984.1080p.BluRay", "", reasonOtherFilm},
		{film{title: "The Hunger Games", year: 2012}, "The.Hunger.Games.Collection.2012-2015.1080p.BluRay", "", ""},
		{film{title: "Metropolis", year: 1927}, "Metropolis.1927.Restored.2010.1080p.BluRay", "", ""},
		{film{title: "Festival", year: 2019}, "Festival.2017.1080p.WEB-DL", "", ""},
		{film{}, "Anything.1999", "", ""},
	} {
		if got := c.f.turnsDown(c.name, c.file); got != c.want {
			t.Errorf("%s, %q (%q): %q, want %q", c.f.title, c.name, c.file, got, c.want)
		}
	}
}

// A franchise pack's largest film isn't the one looked for.
func TestFilmFromPack(t *testing.T) {
	files := []RemoteFile{{ID: "1", Name: "HG/The.Hunger.Games.2012.1080p.mkv", Size: 10}, {ID: "4", Name: "HG/The.Hunger.Games.Mockingjay.Part.2.2015.1080p.mkv", Size: 40}}
	if f, ok := PickFile(film{title: "The Hunger Games", year: 2012}.only(files), "", 0, 0); !ok || f.ID != "1" {
		t.Fatalf("picked %+v, %v", f, ok)
	}
	if f, ok := PickFile(film{title: "The Hunger Games: Sunrise on the Reaping", year: 2026}.only(files), "", 0, 0); ok {
		t.Fatalf("picked another film: %+v", f)
	}
	hidden := []RemoteFile{{ID: "x", Name: "a8f3c.mkv", Size: 5}}
	if f, ok := PickFile(film{title: "Film", year: 2020}.only(hidden), "", 0, 0); !ok || f.ID != "x" {
		t.Fatal("a file whose name says nothing should still play")
	}
}

func TestIndexerPostsForAnotherFilm(t *testing.T) {
	// Every post naming the last film doesn't make it this one.
	posts := []usenet.Result{{Title: "The.Hunger.Games.Mockingjay.Part.2.2015.1080p.BluRay-A"}, {Title: "The.Hunger.Games.Mockingjay.Part.2.2015.2160p.WEB-DL-B"}}
	f := film{title: "The Hunger Games: Sunrise on the Reaping", year: 2026}
	for _, p := range likelyFor(posts, f.title, 0) {
		if _, other := f.names(p.Title); !other {
			t.Errorf("kept %q", p.Title)
		}
	}
}

// filmServer is a service whose TMDB has one film and whose addon offers
// what rows returns.
func filmService(t *testing.T, movie string, rows func() []map[string]any) (*Service, *db.DB, *db.Item, *fakeProvider) {
	t.Helper()
	ctx := context.Background()
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"streams": rows()})
	}))
	t.Cleanup(addon.Close)
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	cfg := &config.Config{Streaming: config.StreamingConfig{Enabled: true, Qualities: []string{"1080p"}, PerQuality: 1, Prefetch: true,
		Addons: []config.AddonConfig{{Name: "fake", URL: addon.URL + "/manifest.json", Enabled: true}}}}
	d.CachePut(ctx, "tmdb:/movie/7?append_to_response=release_dates%2Cimages&include_image_language=en%2Cnull&language=en-US", []byte(movie))
	prov := &fakeProvider{cdn: "http://cdn", cached: map[string][]RemoteFile{}}
	s := New(Deps{Cfg: cfg, DB: d, TMDB: tmdb.New("test", "en-US", d), Hub: library.NewHub()})
	s.testProviders = []Provider{prov}
	lib, _ := d.StreamLibrary(ctx, "movies")
	it := &db.Item{LibraryID: lib.ID, Kind: "movie", MatchKey: "tmdb:7", Title: "New Film", Year: time.Now().Year(), TMDBID: 7, IMDBID: "tt7", SeasonNumber: -1, EpisodeNumber: -1}
	if err := d.InsertItem(ctx, it); err != nil {
		t.Fatal(err)
	}
	return s, d, it, prov
}

func day(n int) string { return time.Now().AddDate(0, 0, n).Format("2006-01-02") }

func TestFilmBeforeItsHomeRelease(t *testing.T) {
	ctx := context.Background()
	h := func(c string) string { return strings.Repeat(c, 40) }
	y := time.Now().Year()
	name := func(rest string) string { return fmt.Sprintf("New.Film.%d.1080p.%s", y, rest) }
	rows := []map[string]any{
		{"title": name("HDCAMRip.x264-A") + "\n👤 900 💾 4 GB", "infoHash": h("a")},
		{"title": name("x264-B") + "\n👤 800 💾 5 GB", "infoHash": h("b")},
	}
	movie := fmt.Sprintf(`{"id":7,"title":"New Film","release_date":"%s","release_dates":{"results":[{"iso_3166_1":"FR","release_dates":[{"type":4,"release_date":"%sT00:00:00Z"}]}]}}`, day(-10), day(30))
	s, d, it, prov := filmService(t, movie, func() []map[string]any { return rows })
	for _, c := range []string{"a", "b", "c", "d"} {
		prov.cached[h(c)] = []RemoteFile{{ID: "1", Name: "f.mkv", Size: 4 << 30}}
	}
	if out, date := s.OutAtHome(ctx, it); out || date != day(30) {
		t.Fatalf("out = %v, %q", out, date)
	}
	// A camera copy stored before they were told apart isn't offered.
	old := &pick{rel: Release{Name: name("HDCAMRip.x264-OLD"), InfoHash: h("9")}, tor: &Torrent{}, file: RemoteFile{Name: "old.mkv", Size: 1}}
	if err := s.store(ctx, it, "1080p", 0, old); err != nil {
		t.Fatal(err)
	}
	if ready, err := s.Ensure(ctx, it, 5*time.Second); ready || !errors.Is(err, ErrNoStreams) {
		t.Fatalf("with only camera copies: %v, %v", ready, err)
	}
	waitLookups(t, s)
	if !s.due(ctx, it, time.Now().Add(-25*time.Hour), time.Now()) {
		t.Error("a film with only camera copies should be searched again")
	}
	// A proper copy turns up early.
	rows = append(rows, map[string]any{"title": name("WEB-DL-C") + "\n👤 5 💾 6 GB", "infoHash": h("c")})
	if err := s.FindNew(it, "u"); err != nil {
		t.Fatal(err)
	}
	waitLookups(t, s)
	fit, _ := s.Fit(ctx, it)
	if len(fit) != 1 || fit[0].InfoHash != h("c") {
		t.Fatalf("fit = %+v", fit)
	}
	if all, _ := d.StreamsForItem(ctx, it.ID); len(all) != 2 {
		t.Fatalf("the old copy should stay stored: %d streams", len(all))
	}
	if s.due(ctx, it, time.Now().Add(-25*time.Hour), time.Now()) {
		t.Error("a film with a proper copy waits for its home release")
	}
	// Asking again adds to a full set, but not at once.
	var lately *AskedLatelyError
	if err := s.FindNew(it, "u2"); !errors.As(err, &lately) || lately.User || lately.Wait <= 0 {
		t.Fatalf("asked again at once: %v", err)
	}
	rows = append(rows, map[string]any{"title": name("BluRay-D") + "\n👤 5 💾 8 GB", "infoHash": h("d")})
	<-s.startMore(it).done
	fit, _ = s.Fit(ctx, it)
	if len(fit) != 2 || fit[0].InfoHash != h("c") || fit[1].InfoHash != h("d") {
		t.Fatalf("after another search: %+v", fit)
	}
}

func TestDueAroundHomeRelease(t *testing.T) {
	ctx := context.Background()
	movie := fmt.Sprintf(`{"id":7,"release_date":"%s","release_dates":{"results":[{"iso_3166_1":"US","release_dates":[{"type":4,"release_date":"%sT00:00:00Z"}]}]}}`, day(-60), day(-3))
	s, _, it, _ := filmService(t, movie, func() []map[string]any { return nil })
	p := &pick{rel: Release{Name: "New.Film.1080p.WEB-DL", InfoHash: strings.Repeat("a", 40)}, tor: &Torrent{}, file: RemoteFile{Name: "f.mkv", Size: 1}}
	if err := s.store(ctx, it, "1080p", 0, p); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if !s.due(ctx, it, now.AddDate(0, 0, -1), now) {
		t.Error("the days after a home release are checked")
	}
	if s.due(ctx, it, now.AddDate(0, 0, 19), now.AddDate(0, 0, 20)) {
		t.Error("a settled film with a proper copy isn't")
	}
	if !s.due(ctx, it, now.AddDate(0, 0, -10), now.AddDate(0, 0, 20)) {
		t.Error("one never searched since it came out is")
	}
}

func TestAskedNewPerUser(t *testing.T) {
	var a askedNew
	now := time.Now()
	for i := range asksPerUser {
		if err := a.allow(fmt.Sprint(i), "u", now); err != nil {
			t.Fatal(err)
		}
	}
	var e *AskedLatelyError
	if err := a.allow("more", "u", now); !errors.As(err, &e) || !e.User {
		t.Fatalf("err = %v", err)
	}
	if a.allow("more", "other", now) != nil || a.allow("0", "u", now.Add(askAgain)) != nil {
		t.Error("others, and later asks, should go ahead")
	}
}
