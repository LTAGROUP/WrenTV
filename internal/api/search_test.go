package api

import (
	"context"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/db"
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
