package api

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/auth"
	"github.com/LTAGROUP/wrentv/internal/db"
)

func jsonBody(s string) *strings.Reader { return strings.NewReader(s) }

// The home page shows people the server is shared with its libraries, not
// where they are on its disks.
func TestHomeHidesPaths(t *testing.T) {
	f := newLayoutFixture(t)
	ctx := context.Background()
	lib := &db.Library{Name: "Files", Type: "movies", Source: "files", Paths: []string{"/srv/private/media"}}
	if err := f.s.DB.CreateLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	it := &db.Item{LibraryID: lib.ID, Kind: "movie", Title: "Z", MatchKey: "Z", Genres: []string{}}
	if err := f.s.DB.InsertItem(ctx, it); err != nil {
		t.Fatal(err)
	}
	if err := f.s.DB.InsertFile(ctx, &db.MediaFile{ItemID: it.ID, LibraryID: lib.ID, Path: "/srv/private/media/z.mkv", Size: 1}); err != nil {
		t.Fatal(err)
	}
	for role, shown := range map[string]bool{"user": false, "admin": true} {
		p := &auth.Principal{User: f.user, Role: role, LibraryIDs: []string{lib.ID}}
		req := httptest.NewRequest("GET", "/api/home", nil)
		req = req.WithContext(context.WithValue(req.Context(), principalKey, p))
		w := httptest.NewRecorder()
		f.s.handleHome(w, req)
		if !strings.Contains(w.Body.String(), `"title":"Z"`) {
			t.Fatalf("%s: the library's shelf is missing: %s", role, w.Body)
		}
		if got := strings.Contains(w.Body.String(), "/srv/private/media"); got != shown {
			t.Errorf("%s: path shown = %v, want %v", role, got, shown)
		}
	}
}
