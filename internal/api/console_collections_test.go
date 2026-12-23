package api

import (
	"encoding/json"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/db"
)

func TestPreviewManualSortsCapsAndNamesExclusions(t *testing.T) {
	f := newContentFixture(t, contentTMDB{})
	b := f.item(f.films, &db.Item{Title: "Beta", Year: 2001, TMDBID: 2, PosterPath: "/b.jpg"})
	a := f.item(f.films, &db.Item{Title: "Alpha", Year: 1999, TMDBID: 1, PosterPath: "/a.jpg"})
	c := f.item(f.films, &db.Item{Title: "Gamma", Year: 2003, TMDBID: 3})
	var out collectionPreview
	f.must(f.owner, "POST", "/api/admin/collections/preview",
		`{"name":"X","kind":"manual","sort":"title","itemLimit":1,"itemIds":["`+b.ID+`","`+a.ID+`","`+c.ID+`"],"options":{"exclude":{"items":["movie:3","nope"]}}}`, &out)
	if out.Count != 1 || out.Items[0].Title != "Alpha" {
		t.Fatalf("count %d items %+v", out.Count, out.Items)
	}
	if len(out.Excluded) != 2 || out.Excluded[0].Title != "Gamma" || out.Excluded[1].Key != "nope" {
		t.Fatalf("excluded %+v", out.Excluded)
	}

	f.must(f.owner, "POST", "/api/collections", `{"name":"Mine","kind":"manual","itemIds":["`+b.ID+`","`+a.ID+`"]}`, nil)
	var list []adminCollection
	f.must(f.owner, "GET", "/api/admin/collections", "", &list)
	if len(list) != 1 || len(list[0].Art) != 2 {
		t.Fatalf("art %+v", list)
	}
}

func TestPreviewLayoutDraft(t *testing.T) {
	f := newContentFixture(t, contentTMDB{})
	f.item(f.films, &db.Item{Title: "Alpha", TMDBID: 1})
	var out struct {
		Rows    []layoutRow  `json:"rows"`
		Skipped []skippedRow `json:"skipped"`
	}
	body := `{"entries":[{"type":"shelf","ref":"recentlyAdded","options":{"title":"Fresh"}},{"type":"shelf","ref":"unwatched","hidden":true}]}`
	for _, who := range []string{"default", f.kid.ID} {
		f.must(f.owner, "POST", "/api/admin/layouts/home/preview?user="+who, body, &out)
		if len(out.Rows) != 1 || out.Rows[0].Title != "Fresh" || len(out.Skipped) != 1 {
			b, _ := json.Marshal(out)
			t.Fatalf("%s: %s", who, b)
		}
	}
	// Looking mustn't save.
	if _, saved, _ := f.d.Layout(f.ctx, "home", ""); saved {
		t.Fatal("preview saved the layout")
	}
}

func TestUpdateHubReplacesShelves(t *testing.T) {
	f := newContentFixture(t, contentTMDB{})
	f.mux.Patch("/api/hubs/{id}", f.s.handleUpdateHub)
	h := &db.Hub{Name: "H", Kind: "custom", Shelves: []db.ShelfDef{{ID: "s1", Source: "library", Ranked: true, GenreIDs: []int{28}, Rules: db.CollectionRules{YearFrom: 1990}}}}
	if err := f.d.SaveHub(f.ctx, h); err != nil {
		t.Fatal(err)
	}
	var out db.Hub
	f.must(f.owner, "PATCH", "/api/hubs/"+h.ID, `{"name":"Renamed"}`, &out)
	if len(out.Shelves) != 1 || !out.Shelves[0].Ranked {
		t.Fatalf("shelves lost: %+v", out.Shelves)
	}
	out = db.Hub{} // decoding over the last answer would hide what was dropped
	f.must(f.owner, "PATCH", "/api/hubs/"+h.ID, `{"shelves":[{"id":"s1","source":"library"}]}`, &out)
	if sh := out.Shelves[0]; sh.Ranked || len(sh.GenreIDs) > 0 || sh.Rules.YearFrom != 0 {
		t.Fatalf("old values kept: %+v", sh)
	}
}

func TestSearchPeople(t *testing.T) {
	f := newContentFixture(t, contentTMDB{paths: map[string]string{"/search/person": `{"results":[{"id":7,"name":"Ann"}]}`}})
	var out []map[string]any
	f.must(f.owner, "GET", "/api/admin/collections/people?q=ann", "", &out)
	if len(out) != 1 || out[0]["name"] != "Ann" {
		t.Fatalf("%v", out)
	}
}
