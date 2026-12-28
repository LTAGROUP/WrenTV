package db

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

// A database from before profiles keeps everything, on the main profile.
func TestProfilesMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	raw, err := sql.Open("sqlite", fmt.Sprintf("file:%s?_pragma=foreign_keys(ON)", filepath.Join(dir, "wrentv.db")))
	if err != nil {
		t.Fatal(err)
	}
	old := &DB{DB: raw}
	if _, err := old.ExecContext(ctx, `CREATE TABLE schema_version (v INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for i := range slices.Index(migrations, profilesSQL) {
		if err := old.apply(ctx, i+1, migrations[i]); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`INSERT INTO libraries (id, name, type, created_at) VALUES ('lib','Movies','movies',1)`,
		`INSERT INTO items (id, library_id, kind, match_key, title, sort_title, added_at, updated_at) VALUES ('m1','lib','movie','a','Heat','heat',1,1)`,
		`INSERT INTO users (id, username, display_name, created_at, max_streams) VALUES ('u1','me','Me',1,2)`,
		`INSERT INTO watch_state (user_id, item_id, position, duration, updated_at) VALUES ('u1','m1',50,100,1)`,
		`INSERT INTO simkl_accounts (user_id, access_token, username, linked_at) VALUES ('u1','tok','sam',1)`,
	} {
		if _, err := old.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	raw.Close()

	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	u, err := d.UserByID(ctx, "u1")
	if err != nil || u.IsProfile() || !u.ProfileReady || u.MaxStreams != 2 || u.ProfileTitle() != "Me" {
		t.Fatalf("user: %+v %v", u, err)
	}
	if ws, err := d.GetWatchState(ctx, "u1", "m1"); err != nil || ws == nil || ws.Position != 50 {
		t.Fatalf("history: %+v %v", ws, err)
	}
	if a, err := d.GetSimkl(ctx, "u1"); err != nil || a == nil || a.Username != "sam" {
		t.Fatalf("simkl: %+v %v", a, err)
	}
	p := &User{ProfileFields: ProfileFields{AccountID: "u1", ProfileName: "Mia"}}
	if err := d.CreateProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	// Never a profile on a profile, or on nobody.
	for _, id := range []string{p.ID, "nobody"} {
		if err := d.CreateProfile(ctx, &User{ProfileFields: ProfileFields{AccountID: id, ProfileName: "X"}}); err != ErrNotFound {
			t.Errorf("on %s: %v", id, err)
		}
	}
	if got, _ := d.UserByID(ctx, p.ID); got == nil || got.MaxStreams != 2 || got.Label() != "Mia (Me)" || d.UserNames(ctx)[p.ID] != "Mia (Me)" {
		t.Fatalf("profile: %+v, %v", got, d.UserNames(ctx))
	}
	if n, _ := d.CountUsers(ctx); n != 1 {
		t.Errorf("%d accounts", n)
	}
	// A link from before trackers' own IDs were kept is told apart by name.
	if name, err := d.TrackerElsewhere(ctx, Simkl, p.ID, "42", "sam"); err != nil || name != "Me" {
		t.Errorf("same Simkl account: %q %v", name, err)
	}
	if name, err := d.TrackerElsewhere(ctx, Simkl, p.ID, "42", "mia"); err != nil || name != "" {
		t.Errorf("another Simkl account: %q %v", name, err)
	}
}
