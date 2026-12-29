package api

import (
	"bytes"
	"context"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
)

// Off by default, for the owner too; on, everything is there at once.
func TestAdultSetting(t *testing.T) {
	ctx := context.Background()
	o := newPlayHarness(t)
	tm := tmdb.New("key", "en-US", contentTMDB{paths: map[string]string{
		"/search/multi": `{"results":[{"id":1,"media_type":"movie","title":"Fine","poster_path":"/a"},{"id":2,"media_type":"movie","title":"Blue","poster_path":"/b","adult":true}]}`,
	}})
	tm.AllowAdult = func() bool { return o.cfg.Snapshot().Metadata.AllowAdult }
	o.s.TMDB = tm

	fine, blue := o.movie("Fine", ""), o.movie("Blue", "")
	if err := o.d.SetAdult(ctx, blue.ID, db.AdultYes); err != nil {
		t.Fatal(err)
	}
	// An episode goes by its show.
	show := &db.Item{LibraryID: o.lib.ID, Kind: "show", Title: "Blue Show", MatchKey: "bs", Adult: db.AdultYes}
	if err := o.d.InsertItem(ctx, show); err != nil {
		t.Fatal(err)
	}
	ep := &db.Item{LibraryID: o.lib.ID, Kind: "episode", ShowID: show.ID, ParentID: show.ID, Title: "E1", SeasonNumber: 1, EpisodeNumber: 1}
	if err := o.d.InsertItem(ctx, ep); err != nil {
		t.Fatal(err)
	}
	list := &db.Collection{Name: "Mixed", Kind: "tmdb", Titles: []db.CollectionTitle{
		{TMDBID: 1, MediaType: "movie", Title: "Fine"}, {TMDBID: 2, MediaType: "movie", Title: "BlueOnList", Adult: true}},
		SyncedAt: db.Now(), Rules: db.CollectionRules{Source: "list", SourceID: 1}, ShowMissing: true}
	only := &db.Collection{Name: "OnlyBlue", Kind: "tmdb", Titles: list.Titles[1:], SyncedAt: db.Now(), Rules: db.CollectionRules{Source: "list", SourceID: 2}, ShowMissing: true}
	for _, c := range []*db.Collection{list, only} {
		if err := o.d.SaveCollection(ctx, c); err != nil {
			t.Fatal(err)
		}
	}

	check := func(on bool) {
		t.Helper()
		code := 404
		if on {
			code = 200
		}
		for _, u := range []*db.User{o.admin, o.viewer} {
			for _, p := range []string{"/api/search?q=blue", "/api/libraries/" + o.lib.ID + "/items"} {
				c, out := o.call(u, "GET", p, nil)
				if c != 200 || bytes.Contains(out, []byte(blue.ID)) != on || (p[:11] == "/api/search" && bytes.Contains(out, []byte(show.ID)) != on) {
					t.Errorf("on=%v %s as %s: %d %s", on, p, u.Username, c, out)
				}
			}
			for _, id := range []string{blue.ID, show.ID, ep.ID} {
				if c, _ := o.call(u, "GET", "/api/items/"+id, nil); c != code {
					t.Errorf("on=%v item: %d", on, c)
				}
			}
			if c, _ := o.call(u, "GET", "/api/items/"+fine.ID, nil); c != 200 {
				t.Errorf("the ordinary film: %d", c)
			}
		}
		if _, out := o.call(o.admin, "GET", "/api/discover/search?q=x", nil); bytes.Contains(out, []byte("Blue")) != on || !bytes.Contains(out, []byte("Fine")) {
			t.Errorf("on=%v discover: %s", on, out)
		}
		if _, out := o.call(o.admin, "GET", "/api/collections", nil); bytes.Contains(out, []byte("OnlyBlue")) != on || !bytes.Contains(out, []byte("Mixed")) {
			t.Errorf("on=%v collections: %s", on, out)
		}
		if _, out := o.call(o.admin, "GET", "/api/collections/"+list.ID, nil); bytes.Contains(out, []byte("BlueOnList")) != on || !bytes.Contains(out, []byte("Fine")) {
			t.Errorf("on=%v collection page: %s", on, out)
		}
		if _, out := o.call(o.admin, "GET", "/api/admin/settings", nil); !bytes.Contains(out, []byte(map[bool]string{true: `"allowAdult":true`, false: `"allowAdult":false`}[on])) {
			t.Errorf("settings don't say %v", on)
		}
	}
	check(false)
	for _, on := range []bool{true, false} {
		if c, out := o.call(o.admin, "PATCH", "/api/admin/settings", map[string]any{"allowAdult": on}); c != 200 {
			t.Fatalf("patch: %d %s", c, out)
		}
		check(on)
	}
}
