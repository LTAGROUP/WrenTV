package api

import (
	"fmt"
	"slices"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/db"
)

func pool(from, to int) []titleView {
	var out []titleView
	for i := from; i < to; i++ {
		out = append(out, titleView{MediaType: "movie", TMDBID: i, Title: fmt.Sprint(i)})
	}
	return out
}

func ids(vs []titleView) (out []int) {
	for _, v := range vs {
		out = append(out, v.TMDBID)
	}
	return out
}

func TestRowsDontRepeatTitles(t *testing.T) {
	watching := &db.Item{ID: "ep", Kind: "episode", ShowID: "show-1"}
	saved := &db.Item{ID: "m3", Kind: "movie", TMDBID: 3}
	trending := pool(0, 40)
	trending[1].MediaType, trending[1].Item = "show", &db.Item{ID: "show-1", Kind: "show", TMDBID: 1}
	shown := map[string]bool{}
	rows := withoutRepeats([]layoutRow{
		{ID: "continue", Items: []*db.Item{watching}},
		poolRow(layoutRow{ID: "trending", Ranked: true}, trending),
		{ID: "watchlist", Items: []*db.Item{saved}},
		poolRow(layoutRow{ID: "popular"}, pool(10, 60)),
		poolRow(layoutRow{ID: "all-above"}, pool(5, 25)),
	}, shown)
	got := []string{}
	seen := map[int]bool{}
	for _, row := range rows {
		got = append(got, row.ID)
		for _, id := range ids(row.Titles) {
			if seen[id] || id == 1 || id == 3 {
				t.Errorf("%s repeats %d", row.ID, id)
			}
			seen[id] = true
		}
	}
	if !slices.Equal(got, []string{"continue", "trending", "watchlist", "popular"}) {
		t.Fatalf("rows: %v", got)
	}
	if len(rows[1].Titles) != rowTitles || len(rows[3].Titles) != rowTitles {
		t.Errorf("rows should fill up again: %d and %d", len(rows[1].Titles), len(rows[3].Titles))
	}
	if rows[1].Ranked {
		t.Error("numbered though titles were passed over")
	}
	// The next part of the page knows what this one had.
	next := withoutRepeats([]layoutRow{poolRow(layoutRow{ID: "later"}, pool(0, 60))}, shown)
	for _, id := range ids(next[0].Titles) {
		if seen[id] || id == 3 {
			t.Errorf("the next part repeats %d", id)
		}
	}
	// A short row with nothing repeated stays.
	if len(withoutRepeats([]layoutRow{poolRow(layoutRow{ID: "short"}, pool(100, 102))}, shown)) != 1 {
		t.Error("a short row was dropped")
	}
}

func TestRecentlyWatchedLeavesOutWhatsGoing(t *testing.T) {
	a, b := &db.Item{ID: "a", Kind: "movie", TMDBID: 1}, &db.Item{ID: "b", Kind: "movie", TMDBID: 2}
	rows := []layoutRow{{ID: "continue", Items: []*db.Item{a}}, {ID: "recentlyWatched", Items: []*db.Item{a, b}}}
	got := withoutRepeats(rows, map[string]bool{})
	if len(got) != 2 || len(got[1].Items) != 1 || got[1].Items[0] != b || len(rows[1].Items) != 2 {
		t.Fatalf("recently watched: %+v", got)
	}
	rows[1].Items = []*db.Item{a}
	if got := withoutRepeats(rows, map[string]bool{}); len(got) != 1 {
		t.Errorf("an empty row stayed: %+v", got)
	}
}

func TestPageShownKeepsItsOwnCopy(t *testing.T) {
	var p pageShown
	set := map[string]bool{"a": true}
	p.put("k", set)
	set["b"] = true
	got, ok := p.get("k")
	if !ok || got["b"] || !got["a"] {
		t.Fatalf("%v %v", got, ok)
	}
	if _, ok := p.get("other"); ok {
		t.Error("made one up")
	}
}

func TestHideFromContinueWatching(t *testing.T) {
	f := newLayoutFixture(t)
	f.mux.(chi.Router).Delete("/api/items/{id}/continue", f.s.handleHideContinue)
	d, ctx := f.s.DB, t.Context()
	shows := &db.Library{Name: "Shows", Type: "shows", Source: "stream", Paths: []string{t.TempDir()}}
	if err := d.CreateLibrary(ctx, shows); err != nil {
		t.Fatal(err)
	}
	add := func(it *db.Item) *db.Item {
		t.Helper()
		if err := d.InsertItem(ctx, it); err != nil {
			t.Fatal(err)
		}
		return it
	}
	film := add(&db.Item{LibraryID: f.lib.ID, Kind: "movie", Title: "Film", MatchKey: "film"})
	show := add(&db.Item{LibraryID: shows.ID, Kind: "show", Title: "Show", MatchKey: "show"})
	season := add(&db.Item{LibraryID: shows.ID, Kind: "season", ParentID: show.ID, ShowID: show.ID, Title: "S1", MatchKey: "s1", SeasonNumber: 1})
	var eps []*db.Item
	for i := 1; i <= 2; i++ {
		eps = append(eps, add(&db.Item{LibraryID: shows.ID, Kind: "episode", ParentID: season.ID, ShowID: show.ID, Title: fmt.Sprint("E", i),
			MatchKey: fmt.Sprint("e", i), SeasonNumber: 1, EpisodeNumber: i, AirDate: "2020-01-01"}))
	}
	ago := func(sec int) {
		if _, err := d.ExecContext(ctx, `UPDATE watch_state SET updated_at=updated_at-?`, sec); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.SetProgress(ctx, f.owner.ID, film.ID, 600, 6000, 0.9); err != nil {
		t.Fatal(err)
	}
	if err := d.SetWatched(ctx, f.owner.ID, eps[0].ID, true); err != nil {
		t.Fatal(err)
	}
	ago(60)
	list := func() (out []string) {
		t.Helper()
		var p layoutResp
		if code := f.do(t, f.owner, "GET", "/api/layouts/home", "", &p); code != 200 {
			t.Fatal(code)
		}
		for _, row := range p.Rows {
			if row.ID == "continue" {
				for _, it := range row.Items {
					out = append(out, it.Title)
				}
			}
		}
		return out
	}
	if got := list(); !slices.Equal(got, []string{"Film", "E2"}) {
		t.Fatalf("before: %v", got)
	}
	// An episode takes its show with it, though it's only next up.
	for _, it := range []*db.Item{film, eps[1]} {
		if code := f.do(t, f.owner, "DELETE", "/api/items/"+it.ID+"/continue", "", nil); code != 204 {
			t.Fatalf("hide: %d", code)
		}
	}
	if got := list(); len(got) != 0 {
		t.Fatalf("still there: %v", got)
	}
	if ws, _ := d.GetWatchState(ctx, f.owner.ID, film.ID); ws == nil || ws.Position != 600 {
		t.Errorf("lost its place: %+v", ws)
	}
	// Watching again brings it back.
	if _, err := d.ExecContext(ctx, `UPDATE continue_hidden SET hidden_at=hidden_at-30`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SetProgress(ctx, f.owner.ID, film.ID, 900, 6000, 0.9); err != nil {
		t.Fatal(err)
	}
	if got := list(); !slices.Equal(got, []string{"Film"}) {
		t.Errorf("after watching again: %v", got)
	}
}
