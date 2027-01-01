package api

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/library"
	"github.com/LTAGROUP/wrentv/internal/markers"
	"github.com/LTAGROUP/wrentv/internal/media"
)

func TestAgreedRange(t *testing.T) {
	a, near, b := media.Range{Start: 318.2, End: 415.9}, media.Range{Start: 320, End: 417}, media.Range{Start: 10, End: 64}
	for name, c := range map[string]struct {
		in   []media.Range
		want float64 // its start; -1 for none
	}{
		"none":             {nil, -1},
		"only one":         {[]media.Range{a}, 318.2},
		"most win":         {[]media.Range{b, a, near}, 318.2},
		"as many each way": {[]media.Range{a, b}, -1},
		"two pairs":        {[]media.Range{a, b, near, b}, -1},
	} {
		got := agreedRange(c.in)
		if got == nil && c.want >= 0 || got != nil && got.Start != c.want {
			t.Errorf("%s: %+v, want %v", name, got, c.want)
		}
	}
}

// A stream with no chapter for its intro takes it from another of the same
// length, over a community time that's wrong, and a player that started
// before the other was read is told then.
func TestIntroComesFromAnotherStream(t *testing.T) {
	o := newPlayHarness(t)
	ctx := context.Background()
	o.s.Community = markers.NewCommunity(o.d, nil)
	show := &db.Item{LibraryID: o.lib.ID, Kind: "show", Title: "Silo", MatchKey: "silo", IMDBID: "tt1"}
	if err := o.d.InsertItem(ctx, show); err != nil {
		t.Fatal(err)
	}
	it := &db.Item{LibraryID: o.lib.ID, Kind: "episode", Title: "It's All Good", MatchKey: "e2", ShowID: show.ID, SeasonNumber: 3, EpisodeNumber: 2}
	if err := o.d.InsertItem(ctx, it); err != nil {
		t.Fatal(err)
	}
	o.d.CachePut(ctx, "introdb:episode=2&imdb_id=tt1&season=3", []byte(`{"intro":{"start_sec":424,"end_sec":528}}`))
	add := func(name string) *db.MediaFile {
		f := &db.MediaFile{ItemID: it.ID, LibraryID: o.lib.ID, Size: 4096}
		if err := o.d.PutStream(ctx, &db.Stream{ItemID: it.ID, Quality: name, InfoHash: name, FileName: name}, f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	probe := func(f *db.MediaFile, length float64, chapters ...media.Chapter) {
		library.ApplyProbe(f, &media.Info{Container: "mp4", Duration: length, Chapters: chapters,
			Video: []media.Stream{{Codec: "h264", Width: 1920, Height: 1080}}, Audio: []media.Stream{{Codec: "aac", Channels: 2}}})
		if err := o.d.UpdateFileProbe(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	intro := func(from, to float64) []media.Chapter {
		return []media.Chapter{{Title: "Chapter 1", End: from}, {Title: "Intro", Start: from, End: to}, {Title: "Chapter 2", Start: to, End: 3108}}
	}
	other, longer := add("b.mp4"), add("c.mp4")
	// Played as a file, as nothing can be streamed here, and a stream from then on.
	playing := &db.MediaFile{ItemID: it.ID, LibraryID: o.lib.ID, Path: filepath.Join(o.dir, "a.mp4"), Size: 4096}
	if err := os.WriteFile(playing.Path, make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := o.d.InsertFile(ctx, playing); err != nil {
		t.Fatal(err)
	}
	probe(playing, 3108.3)
	probe(longer, 3120, intro(330, 428)...) // another cut, so its times don't count

	var r playResponse
	ask := map[string]any{"fileId": playing.ID, "caps": mpvCaps["caps"]}
	if err := json.Unmarshal(o.want(200, o.viewer, "POST", "/api/items/"+it.ID+"/play", ask), &r); err != nil {
		t.Fatal(err)
	}
	if r.Markers.Intro == nil || r.Markers.Intro.Start != 424 {
		t.Fatalf("started with %+v, want the community's", r.Markers)
	}
	st := add("a.mp4").StreamID
	if _, err := o.d.ExecContext(ctx, `DELETE FROM media_files WHERE stream_id=?`, st); err != nil {
		t.Fatal(err)
	}
	if _, err := o.d.ExecContext(ctx, `UPDATE media_files SET stream_id=? WHERE id=?`, st, playing.ID); err != nil {
		t.Fatal(err)
	}
	probe(other, 3108.27, intro(318.2, 415.9)...)
	var v struct {
		Markers map[string]media.Markers `json:"markers"`
	}
	if err := json.Unmarshal(o.want(200, o.viewer, "GET", "/api/items/"+it.ID+"/versions", nil), &v); err != nil {
		t.Fatal(err)
	}
	if m := v.Markers[playing.ID]; m.Intro == nil || m.Intro.Start != 318.2 || m.Intro.End != 415.9 || m.Source != "other streams" {
		t.Fatalf("once the other was read: %+v", v.Markers)
	}
	// Nobody else is told, as they aren't playing it.
	v.Markers = nil
	if err := json.Unmarshal(o.want(200, o.admin, "GET", "/api/items/"+it.ID+"/versions", nil), &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Markers) != 0 {
		t.Fatalf("someone else was told %+v", v.Markers)
	}
}
