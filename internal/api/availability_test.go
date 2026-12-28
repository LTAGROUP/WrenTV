package api

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/library"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/streaming"
)

// A stream found for a film that isn't out at home is kept back until it's
// known to run about as long as the film: fakes carry the right name.
func TestUnreleasedFilmKeepsBackUnmeasured(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	cfg := &config.Config{DataDir: t.TempDir(), Streaming: config.StreamingConfig{Enabled: true}}
	tm := tmdb.New("test", "en-US", d)
	s := &Server{Cfg: cfg, DB: d, TMDB: tm, Streaming: streaming.New(streaming.Deps{Cfg: cfg, DB: d, TMDB: tm, Hub: library.NewHub()})}
	day := func(n int) string { return time.Now().AddDate(0, 0, n).Format("2006-01-02") }
	add := func(id, home int) *db.Item {
		t.Helper()
		d.CachePut(ctx, fmt.Sprintf("tmdb:/movie/%d?append_to_response=release_dates%%2Cimages&include_image_language=en%%2Cnull&language=en-US", id),
			[]byte(fmt.Sprintf(`{"id":%d,"title":"New Film","release_date":"%s","release_dates":{"results":[{"iso_3166_1":"US","release_dates":[{"type":4,"release_date":"%sT00:00:00Z"}]}]}}`, id, day(-40), day(home))))
		lib, err := d.StreamLibrary(ctx, "movies")
		if err != nil {
			t.Fatal(err)
		}
		it := &db.Item{LibraryID: lib.ID, Kind: "movie", MatchKey: fmt.Sprint("tmdb:", id), Title: "New Film", Year: time.Now().AddDate(0, 0, -40).Year(), TMDBID: id, RuntimeMin: 165, SeasonNumber: -1, EpisodeNumber: -1}
		if err := d.InsertItem(ctx, it); err != nil {
			t.Fatal(err)
		}
		st := &db.Stream{ItemID: it.ID, Quality: "1080p", Kind: "torrent", InfoHash: fmt.Sprintf("%040d", id), FileName: "film.mkv",
			Release: fmt.Sprintf("New.Film.%d.1080p.WEB.h264-ETHEL", it.Year), Size: 1 << 30}
		if err := d.PutStream(ctx, st, &db.MediaFile{ItemID: it.ID, LibraryID: lib.ID, Path: fmt.Sprint("stream://", id), Size: 1 << 30}); err != nil {
			t.Fatal(err)
		}
		// Its one try at measuring is over, so the test decides the length.
		measuring.Lock()
		measuring.m[it.ID] = &measurement{ended: time.Now()}
		measuring.Unlock()
		return it
	}
	soon, out := add(7, 30), add(8, -3)
	if files, _, err := s.offeredFiles(ctx, out); err != nil || len(files) != 1 {
		t.Fatalf("out at home: %d files, %v", len(files), err)
	}
	if files, _, err := s.offeredFiles(ctx, soon); err != nil || len(files) != 0 {
		t.Fatalf("not measured yet: %d files, %v", len(files), err)
	}
	if yes, date := s.comingSoon(ctx, soon); !yes || date != day(30) {
		t.Fatalf("coming soon = %v, %q", yes, date)
	}
	all, err := s.playableFiles(ctx, soon)
	if err != nil || len(all) != 1 {
		t.Fatalf("stored: %d files, %v", len(all), err)
	}
	all[0].Duration = 164 * 60
	all[0].Probe = `{"duration":9840}`
	if err := d.UpdateFileProbe(ctx, all[0]); err != nil {
		t.Fatal(err)
	}
	if files, _, _ := s.offeredFiles(ctx, soon); len(files) != 1 {
		t.Fatal("a copy of the right length is offered")
	}
	if yes, _ := s.comingSoon(ctx, soon); yes {
		t.Fatal("still coming soon with a proper copy")
	}
}
