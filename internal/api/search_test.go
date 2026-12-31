package api

import (
	"context"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
)

// Search finds movies and shows, not the episodes whose names match.
func TestSearchLeavesOutEpisodes(t *testing.T) {
	o := newPlayHarness(t)
	ctx := context.Background()
	show := &db.Item{LibraryID: o.lib.ID, Kind: "show", Title: "Lucifer", MatchKey: "show"}
	if err := o.s.DB.InsertItem(ctx, show); err != nil {
		t.Fatal(err)
	}
	ep := &db.Item{LibraryID: o.lib.ID, Kind: "episode", Title: "Lucifer Rising", MatchKey: "ep", ShowID: show.ID, ParentID: show.ID}
	if err := o.s.DB.InsertItem(ctx, ep); err != nil {
		t.Fatal(err)
	}
	film := o.movie("Lucifer Falls", "PG")
	o.has(o.admin, "/api/search?q=lucifer", true, show.ID, film.ID)
	o.has(o.admin, "/api/search?q=lucifer", false, ep.ID)
}

func TestIMDBQuery(t *testing.T) {
	for q, want := range map[string]string{"tt0113277": "tt0113277", " TT0113277 ": "tt0113277", "https://www.imdb.com/title/tt0113277/?ref_=x": "tt0113277",
		"m.imdb.com/title/tt0113277": "tt0113277", "https://www.imdb.com/es/title/tt0113277/": "tt0113277",
		"heat": "", "tt12": "", "tt0113277 heat": "", "0113277": "", "https://example.com/title/tt0113277": ""} {
		if got := imdbQuery(q); got != want {
			t.Errorf("%q: got %q, want %q", q, got, want)
		}
	}
}

func TestSearchByIMDB(t *testing.T) {
	o := newPlayHarness(t)
	o.s.TMDB = tmdb.New("key", "en-US", contentTMDB{paths: map[string]string{
		"/find/tt0000002": `{"movie_results":[{"id":949,"title":"Heat","poster_path":"/h.jpg"}]}`,
		"/find/tt0000003": `{"tv_episode_results":[{"id":7,"show_id":70}]}`,
		"/tv/70":          `{"id":70,"name":"Dark"}`,
	}})
	known := o.movie("Known", "PG")
	if _, err := o.d.ExecContext(context.Background(), `UPDATE items SET imdb_id='tt0000001' WHERE id=?`, known.ID); err != nil {
		t.Fatal(err)
	}
	heat := o.movie("Heat", "PG")
	if _, err := o.d.ExecContext(context.Background(), `UPDATE items SET tmdb_id=949 WHERE id=?`, heat.ID); err != nil {
		t.Fatal(err)
	}
	o.has(o.admin, "/api/search?q=tt0000001", true, known.ID)
	o.has(o.admin, "/api/search?q=tt0000001", false, heat.ID)
	o.has(o.admin, "/api/search?q=tt0000002", true, heat.ID)
	o.has(o.admin, "/api/discover/search?q=tt0000002", true, `"tmdbId":949`)
	// An episode's ID finds its show, picture or not.
	o.has(o.admin, "/api/discover/search?q=tt0000003", true, `"tmdbId":70`)
	o.want(200, o.admin, "GET", "/api/search?q=tt0000009", nil)
}
