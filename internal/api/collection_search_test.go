package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/db"
)

func searchTMDB() contentTMDB {
	part := func(id, title, date string) string {
		return `{"id":` + id + `,"title":"` + title + `","release_date":"` + date + `","poster_path":"/` + id + `.jpg"}`
	}
	return contentTMDB{paths: map[string]string{
		"/search/collection?harry": `{"results":[{"id":20,"name":"Harry Hound Collection"},{"id":10,"name":"Harry Potter Collection"},{"id":30,"name":"Harry Alone Collection"}]}`,
		"/search/multi?chamber":    `{"results":[{"id":102,"media_type":"movie","title":"Harry Potter and the Chamber of Secrets"}]}`,
		"/movie/102":               `{"id":102,"title":"Harry Potter and the Chamber of Secrets","belongs_to_collection":{"id":10,"name":"Harry Potter Collection"}}`,
		"/collection/10":           `{"id":10,"name":"Harry Potter Collection","overview":"Wizards.","parts":[` + part("102", "Chamber", "2002-11-13") + `,` + part("101", "Stone", "2001-11-16") + `]}`,
		"/collection/20":           `{"id":20,"name":"Harry Hound Collection","parts":[` + part("201", "Hound", "1999-01-01") + `,` + part("202", "Hound 2", "2000-01-01") + `]}`,
		"/collection/30":           `{"id":30,"name":"Harry Alone Collection","parts":[` + part("301", "Alone", "1999-01-01") + `]}`,
		"/movie/101/release_dates": `{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"PG"}]}]}`,
	}}
}

func names(cs []db.Collection) (out []string) {
	for _, c := range cs {
		out = append(out, c.Name)
	}
	return out
}

func TestSearchFindsTMDBCollections(t *testing.T) {
	f := newContentFixture(t, searchTMDB())
	search := func(u *db.User, q string) []db.Collection {
		var cs []db.Collection
		f.must(u, "GET", "/api/collections?q="+q, "", &cs)
		return cs
	}
	// Without streaming, one nothing here belongs to isn't offered.
	if got := search(f.kid, "harry+potter"); len(got) != 0 {
		t.Fatalf("nothing in the library, got %v", names(got))
	}
	f.item(f.films, &db.Item{Title: "Stone", Year: 2001, TMDBID: 101})
	got := search(f.kid, "harry+potter")
	if len(got) != 1 || got[0].ID != "tmdb-10" || got[0].ItemCount != 1 || got[0].Group != "Franchises" || !got[0].Active {
		t.Fatalf("harry potter: %+v", got)
	}
	// By the name of a movie in it.
	if got := search(f.kid, "chamber+of+secrets"); len(got) != 1 || got[0].ID != "tmdb-10" {
		t.Fatalf("by a movie's name: %v", names(got))
	}
	// Listing collections stays the server's own.
	var all []db.Collection
	if f.must(f.kid, "GET", "/api/collections", "", &all); len(all) != 0 {
		t.Fatalf("listed: %v", names(all))
	}
	// It opens like any other: oldest first, what's missing after.
	var page struct {
		Collection db.Collection `json:"collection"`
		Entries    []titleView   `json:"entries"`
		Total      int           `json:"total"`
	}
	f.must(f.kid, "GET", "/api/collections/tmdb-10?limit=40", "", &page)
	if page.Collection.ID != "tmdb-10" || page.Collection.Description != "Wizards." || page.Total != 2 || page.Entries[0].Item == nil || page.Entries[1].TMDBID != 102 {
		t.Fatalf("page: %+v", page)
	}
	for _, id := range []string{"tmdb-30", "tmdb-x", "tmdb-", "tmdb--1", "tmdb-999"} {
		if code, _ := f.do(f.kid, "GET", "/api/collections/"+id, "", nil); code != http.StatusNotFound {
			t.Errorf("%s: %d", id, code)
		}
	}
	// Nothing was saved.
	if cs, _ := f.d.ListCollections(f.ctx); len(cs) != 0 {
		t.Fatalf("saved: %d", len(cs))
	}
}

// One the server already has is found once, as its own, and one kept from a
// viewer isn't offered to them again from TMDB.
func TestSearchKeepsSavedCollections(t *testing.T) {
	f := newContentFixture(t, searchTMDB())
	f.item(f.films, &db.Item{Title: "Stone", Year: 2001, TMDBID: 101})
	var c db.Collection
	f.must(f.owner, "POST", "/api/collections", `{"name":"Harry Potter","kind":"tmdb","rules":{"source":"collection","sourceId":10},
		"options":{"audience":{"mode":"only","userIds":["`+f.owner.ID+`"]}}}`, &c)
	var mine, theirs []db.Collection
	f.must(f.owner, "GET", "/api/collections?q=harry+potter", "", &mine)
	f.must(f.kid, "GET", "/api/collections?q=harry+potter", "", &theirs)
	if len(mine) != 1 || mine[0].ID != c.ID || len(theirs) != 0 {
		t.Fatalf("owner %v, viewer %v", names(mine), names(theirs))
	}
	if code, _ := f.do(f.kid, "GET", "/api/collections/tmdb-10", "", nil); code != http.StatusNotFound {
		t.Errorf("hidden one opened: %d", code)
	}
}

func TestTMDBCollectionFollowsRatingLimit(t *testing.T) {
	f := newContentFixture(t, searchTMDB())
	if c := f.s.tmdbCollection(f.ctx, 10); c == nil || len(c.Titles) != 2 {
		t.Fatalf("no limit: %+v", c)
	}
	// One title within the limit isn't a collection, and the other is unrated.
	limited := func(unrated bool) context.Context {
		return db.WithRatingLimit(f.ctx, db.RatingLimit{MaxAge: 13, AllowUnrated: unrated})
	}
	if c := f.s.tmdbCollection(limited(false), 10); c != nil {
		t.Fatalf("limited: %+v", c.Titles)
	}
	if c := f.s.tmdbCollection(limited(true), 10); c == nil || len(c.Titles) != 2 {
		t.Fatal("unrated allowed: not found")
	}
}

func TestNameRank(t *testing.T) {
	for name, want := range map[string]int{"Harry Potter Collection": 0, "Harry Potter": 0, "Harry Potter Fan Films": 1} {
		if nameRank(name, "harry potter") != want {
			t.Errorf("%s: not %d", name, want)
		}
	}
}
