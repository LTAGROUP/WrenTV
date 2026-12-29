package library

import (
	"context"
	"strings"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
)

func TestTaggedAdult(t *testing.T) {
	for path, want := range map[string]bool{
		"/m/Some.Name.XXX.1080p.MP4-GRP.mp4":          true,
		"/m/Some Name [XXX]/video.mp4":                true,
		"/m/xXx.2002.1080p.BluRay.mkv":                false,
		"/m/XXX (2002)/XXX (2002).mkv":                false,
		"/m/xXx.Return.of.Xander.Cage.2017.1080p.mkv": false,
		"/m/Home Video.mp4":                           false,
		"":                                            false,
	} {
		if got := taggedAdult(path); got != want {
			t.Errorf("%q: %v", path, got)
		}
	}
}

func TestSearchIDTakesAdultOnlyWhenExact(t *testing.T) {
	adult := []tmdb.SearchResult{{ID: 9, Title: "Blue Nights", ReleaseDate: "1999-01-01", Adult: true}}
	var clean []tmdb.SearchResult
	search := func(ctx context.Context, title string, year int) ([]tmdb.SearchResult, error) {
		if v, _ := tmdb.AdultOverride(ctx); v {
			return append(append([]tmdb.SearchResult{}, clean...), adult...), nil
		}
		return clean, nil
	}
	id := func(title string, year int) int {
		n, _ := searchID(context.Background(), &db.Item{Title: title, Year: year}, search)
		return n
	}
	if id("Blue Nights", 1999) != 9 || id("Blue Nights", 0) != 9 || id("Blue Nights", 2015) != 0 || id("Blue Night", 1999) != 0 {
		t.Fatal("without an ordinary match")
	}
	clean = []tmdb.SearchResult{{ID: 1, Title: "Blue Nights", ReleaseDate: "1999-01-01"}}
	if id("Blue Nights", 1999) != 1 {
		t.Fatal("the ordinary film comes first")
	}
}

type cannedTMDB map[string]string

func (c cannedTMDB) CacheGet(_ context.Context, key string, _ int64) ([]byte, bool) {
	for path, body := range c {
		if strings.HasPrefix(key, "tmdb:"+path+"?") {
			return []byte(body), true
		}
	}
	return []byte(`not json`), true // no answer now
}
func (cannedTMDB) CachePut(context.Context, string, []byte) {}

// Titles from before the setting are marked once; one TMDB can't answer for
// waits for the next round.
func TestCheckAdult(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	lib := &db.Library{Name: "Movies", Type: "movies"}
	if err := d.CreateLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	items := map[int]*db.Item{}
	for _, id := range []int{1, 2, 3} {
		it := &db.Item{LibraryID: lib.ID, Kind: "movie", Title: "T", MatchKey: string(rune('a' + id)), TMDBID: id, MatchState: "matched", Adult: db.AdultUnknown}
		if err := d.InsertItem(ctx, it); err != nil {
			t.Fatal(err)
		}
		items[id] = it
	}
	tm := tmdb.New("key", "en-US", cannedTMDB{"/movie/1": `{"id":1,"adult":false}`, "/movie/2": `{"id":2,"adult":true}`})
	tm.AllowAdult = func() bool { return false }
	NewScanner(d, tm, NewHub(), Options{}).checkAdult(ctx)
	left, err := d.UncheckedAdult(ctx, 10)
	if err != nil || len(left) != 1 || left[0].ID != items[3].ID {
		t.Fatal("left:", left, err)
	}
	hidden := db.WithoutAdult(ctx)
	if _, err := d.GetItem(hidden, items[2].ID); err == nil {
		t.Error("the adult title still shows")
	}
	if _, err := d.GetItem(hidden, items[1].ID); err != nil {
		t.Error("the ordinary title is gone:", err)
	}
}
