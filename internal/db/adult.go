package db

import "context"

// What's known about whether a movie or show is adult. Seasons and episodes
// go by their show's.
const (
	AdultUnknown = -1 // in the library before this was recorded
	AdultNo      = 0
	AdultYes     = 1
)

// adultSQL records which titles are adult. Matched ones are looked up again
// (UncheckedAdult), unmatched ones go back in the queue since a search now
// also finds adult titles, and lists are due so theirs get marked too.
const adultSQL = `ALTER TABLE items ADD COLUMN adult INTEGER NOT NULL DEFAULT 0;
	UPDATE items SET adult=-1 WHERE kind IN ('movie','show') AND match_state='matched' AND tmdb_id>0;
	UPDATE items SET match_state='pending' WHERE kind IN ('movie','show') AND match_state='unmatched';
	CREATE INDEX items_adult ON items(adult) WHERE adult<>0;
	UPDATE collections SET synced_at=0 WHERE kind='tmdb';`

type hideAdultKey struct{}

// WithoutAdult makes every item read with this context leave out adult
// titles. Every signed-in request carries it while they're turned off, so no
// list, search or page has to remember to. Scans and other upkeep don't.
func WithoutAdult(ctx context.Context) context.Context {
	return context.WithValue(ctx, hideAdultKey{}, true)
}

// AdultHidden reports whether ctx leaves out adult titles.
func AdultHidden(ctx context.Context) bool { return ctx.Value(hideAdultKey{}) != nil }

// adultCond is the SQL that leaves out adult rows of the items table named
// alias, or "" when they're allowed.
func adultCond(ctx context.Context, alias string) string {
	if !AdultHidden(ctx) {
		return ""
	}
	return `(` + alias + `.adult<>1 AND NOT EXISTS (SELECT 1 FROM items ad WHERE ad.id=` + alias + `.show_id AND ad.adult=1))`
}

func andAdult(ctx context.Context, alias string) string {
	if c := adultCond(ctx, alias); c != "" {
		return " AND " + c
	}
	return ""
}

// UncheckedAdult lists matched movies and shows not yet known to be adult or not.
func (d *DB) UncheckedAdult(ctx context.Context, limit int) ([]*Item, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+itemCols+` FROM items i WHERE i.adult=-1 AND i.kind IN ('movie','show') LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (d *DB) SetAdult(ctx context.Context, id string, adult int) error {
	_, err := d.ExecContext(ctx, `UPDATE items SET adult=? WHERE id=?`, adult, id)
	return err
}

// AnyPath is the path of one of a movie's or show's files, or "".
func (d *DB) AnyPath(ctx context.Context, id string) string {
	var p string
	_ = d.QueryRowContext(ctx, `SELECT f.path FROM items i JOIN media_files f ON f.item_id=i.id WHERE i.id=?1 OR i.show_id=?1 LIMIT 1`, id).Scan(&p)
	return p
}
