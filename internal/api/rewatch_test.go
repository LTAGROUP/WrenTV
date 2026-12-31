package api

import (
	"fmt"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// A title watched before and left partway again resumes, and stays watched.
func TestRewatchResumes(t *testing.T) {
	f := newLayoutFixture(t)
	f.mux.(chi.Router).Get("/api/items/{id}", f.s.handleItem)
	d, ctx, me := f.s.DB, t.Context(), f.owner.ID
	add := func(it *db.Item) *db.Item {
		t.Helper()
		if err := d.InsertItem(ctx, it); err != nil {
			t.Fatal(err)
		}
		return it
	}
	play := func(it *db.Item, pos float64) {
		t.Helper()
		// Each play is a while after the one before.
		if _, err := d.ExecContext(ctx, `UPDATE watch_state SET updated_at=updated_at-60`); err != nil {
			t.Fatal(err)
		}
		if _, err := d.SetProgress(ctx, me, it.ID, pos, 6000, 0.9); err != nil {
			t.Fatal(err)
		}
	}
	list := func() (out []string) {
		t.Helper()
		items, err := d.ContinueWatching(ctx, me, []string{f.lib.ID}, 30, 20)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			out = append(out, it.Title)
		}
		return out
	}
	next := func(id string) *db.Item {
		t.Helper()
		var r struct {
			NextEpisode *db.Item `json:"nextEpisode"`
		}
		if code := f.do(t, f.owner, "GET", "/api/items/"+id, "", &r); code != 200 {
			t.Fatal(code)
		}
		return r.NextEpisode
	}
	want := func(what string, got []string, titles ...string) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(titles) {
			t.Fatalf("%s: %v, want %v", what, got, titles)
		}
	}

	film := add(&db.Item{LibraryID: f.lib.ID, Kind: "movie", Title: "Film", MatchKey: "film"})
	play(film, 5900)
	want("finished", list())
	play(film, 1200)
	if ws, _ := d.GetWatchState(ctx, me, film.ID); ws == nil || !ws.Watched || ws.Position != 1200 {
		t.Fatalf("rewatch %+v", ws)
	}
	want("rewatching", list(), "Film")
	play(film, 5900)
	if ws, _ := d.GetWatchState(ctx, me, film.ID); ws == nil || !ws.Watched || ws.Position != 0 {
		t.Fatalf("rewatched %+v", ws)
	}
	want("rewatched", list())

	show := add(&db.Item{LibraryID: f.lib.ID, Kind: "show", Title: "Show", MatchKey: "show"})
	season := add(&db.Item{LibraryID: f.lib.ID, Kind: "season", ParentID: show.ID, ShowID: show.ID, Title: "S1", MatchKey: "s1", SeasonNumber: 1})
	var eps []*db.Item
	for i := 1; i <= 3; i++ {
		e := add(&db.Item{LibraryID: f.lib.ID, Kind: "episode", ParentID: season.ID, ShowID: show.ID, Title: fmt.Sprint("E", i),
			MatchKey: fmt.Sprint("e", i), SeasonNumber: 1, EpisodeNumber: i, AirDate: "2020-01-01"})
		play(e, 5900)
		eps = append(eps, e)
	}
	if n := next(show.ID); n != nil {
		t.Fatalf("finished show offers %s", n.Title)
	}
	play(eps[0], 900)
	want("episode again", list(), "E1")
	for _, id := range []string{show.ID, season.ID} {
		if n := next(id); n == nil || n.ID != eps[0].ID || n.Progress == nil || !n.Progress.Watched || n.Progress.Position != 900 {
			t.Fatalf("next %+v", n)
		}
	}
	// Something else of the show watched since: the old rewatch steps aside.
	play(eps[2], 5900)
	want("moved on", list())
	if n := next(show.ID); n != nil {
		t.Fatalf("offers %s again", n.Title)
	}
	// It's still there for whoever opens that episode.
	if ws, _ := d.GetWatchState(ctx, me, eps[0].ID); ws == nil || ws.Position != 900 {
		t.Fatalf("lost the place %+v", ws)
	}
}
