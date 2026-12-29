package db

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

// Upgrading a library asks for each matched title to be checked once, and for
// unmatched ones to be looked up again.
func TestAdultMigration(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	raw, err := sql.Open("sqlite", fmt.Sprintf("file:%s?_pragma=foreign_keys(ON)", filepath.Join(dir, "wrentv.db")))
	if err != nil {
		t.Fatal(err)
	}
	old := &DB{DB: raw}
	at := slices.Index(migrations, adultSQL)
	exec := func(q string) {
		t.Helper()
		if _, err := old.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`CREATE TABLE schema_version (v INTEGER NOT NULL)`)
	for i := range at {
		if err := old.apply(ctx, i+1, migrations[i]); err != nil {
			t.Fatal(i+1, err)
		}
	}
	exec(`INSERT INTO libraries (id, name, type, created_at) VALUES ('lib','Movies','movies',1)`)
	for _, v := range []string{`'known','movie','matched',7`, `'unknown','movie','unmatched',0`, `'season','season','matched',7`} {
		exec(`INSERT INTO items (id, kind, match_state, tmdb_id, library_id, match_key, title, sort_title, added_at, updated_at) VALUES (` + v + `,'lib',hex(randomblob(4)),'T','t',1,1)`)
	}
	exec(`INSERT INTO collections (id, name, kind, synced_at, created_at, updated_at) VALUES ('c','C','tmdb',5,1,1)`)
	raw.Close()

	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for id, want := range map[string]string{"known": "-1 matched", "unknown": "0 pending", "season": "0 matched"} {
		var adult int
		var state string
		if err := d.QueryRowContext(ctx, `SELECT adult, match_state FROM items WHERE id=?`, id).Scan(&adult, &state); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(adult, " ", state); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	var synced int
	d.QueryRowContext(ctx, `SELECT synced_at FROM collections`).Scan(&synced)
	if synced != 0 {
		t.Error("the list isn't due again")
	}
	if l, err := d.UncheckedAdult(ctx, 10); err != nil || len(l) != 1 || l[0].ID != "known" {
		t.Fatal(l, err)
	}
}
