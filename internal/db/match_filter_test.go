package db

import (
	"context"
	"testing"
)

// The console's "not matched" list is only the titles nothing was found for.
func TestQueryItemsByMatchState(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	lib := &Library{Name: "Films", Type: "movies", Source: "stream"}
	if err := d.CreateLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	for title, state := range map[string]string{"Found": "matched", "Lost": "unmatched"} {
		if err := d.InsertItem(ctx, &Item{LibraryID: lib.ID, Kind: "movie", Title: title, MatchKey: title, MatchState: state}); err != nil {
			t.Fatal(err)
		}
	}
	items, total, err := d.QueryItems(ctx, ItemQuery{LibraryID: lib.ID, Kind: "movie", MatchState: "unmatched"})
	if err != nil || total != 1 || len(items) != 1 || items[0].Title != "Lost" {
		t.Fatalf("got %d items (total %d), %v", len(items), total, err)
	}
}
