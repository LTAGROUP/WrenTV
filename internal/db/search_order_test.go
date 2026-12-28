package db

import (
	"context"
	"slices"
	"testing"
)

// Searching for a show lists the show before its episodes, even when there are
// more matching episodes than the search returns.
func TestSearchPutsTitlesBeforeEpisodes(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	lib := &Library{Name: "All", Type: "shows", Source: "stream"}
	if err := d.CreateLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	for _, it := range []*Item{
		{Kind: "episode", Title: "St. Lucifer", SortTitle: "00010011"},
		{Kind: "episode", Title: "Lucifer, Stay. Good Devil.", SortTitle: "00010002"},
		{Kind: "movie", Title: "Becoming Lucifer"},
		{Kind: "movie", Title: "Lucifer Rising"},
		{Kind: "show", Title: "Lucifer"},
	} {
		it.LibraryID, it.MatchKey = lib.ID, it.Title
		if err := d.InsertItem(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"Lucifer", "Lucifer Rising", "Becoming Lucifer", "Lucifer, Stay. Good Devil.", "St. Lucifer"}
	for _, limit := range []int{0, 1, 4} {
		items, _, err := d.QueryItems(ctx, ItemQuery{LibraryIDs: []string{lib.ID}, Kind: "movie,show,episode", Search: "lucifer", Sort: "match", Limit: limit, UserID: "u"})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, it := range items {
			got = append(got, it.Title)
		}
		exp := want
		if limit > 0 {
			exp = want[:limit]
		}
		if !slices.Equal(got, exp) {
			t.Errorf("limit %d: got %q, want %q", limit, got, exp)
		}
	}
}
