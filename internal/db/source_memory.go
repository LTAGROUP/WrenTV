package db

import (
	"context"
	"database/sql"
	"errors"
)

// viewerRequestsSQL: which release each profile last played of a title on each
// device, and the one they picked by hand; watchlists that follow a tracker's;
// linked MDBList and Bingecat accounts; and the catalogs people add for
// themselves.
var viewerRequestsSQL = `CREATE TABLE source_memory (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	device_id TEXT NOT NULL,
	item_id TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
	show_id TEXT NOT NULL DEFAULT '',
	last_key TEXT NOT NULL DEFAULT '',
	last_name TEXT NOT NULL DEFAULT '',
	last_quality TEXT NOT NULL DEFAULT '',
	last_at INTEGER NOT NULL DEFAULT 0,
	asked TEXT NOT NULL DEFAULT '',
	pick_key TEXT NOT NULL DEFAULT '',
	pick_name TEXT NOT NULL DEFAULT '',
	pick_quality TEXT NOT NULL DEFAULT '',
	pick_at INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (user_id, device_id, item_id)
);
CREATE INDEX source_memory_show ON source_memory(user_id, device_id, show_id);
CREATE INDEX source_memory_item ON source_memory(item_id);
CREATE INDEX source_memory_shows ON source_memory(show_id);
CREATE TABLE watchlist_sync (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	tracker TEXT NOT NULL,
	kind TEXT NOT NULL,
	tmdb_id INTEGER NOT NULL DEFAULT 0,
	imdb_id TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL,
	PRIMARY KEY (user_id, tracker, kind, tmdb_id, imdb_id)
);
ALTER TABLE collections ADD COLUMN owner_id TEXT REFERENCES users(id) ON DELETE CASCADE;
CREATE INDEX collections_owner ON collections(owner_id) WHERE owner_id IS NOT NULL;
ALTER TABLE simkl_accounts ADD COLUMN watchlist INTEGER NOT NULL DEFAULT 1;
ALTER TABLE trakt_accounts ADD COLUMN watchlist INTEGER NOT NULL DEFAULT 1;` + trackerAccountsSQL("mdblist_accounts") + trackerAccountsSQL("bingecat_accounts")

// trackerAccountsSQL is a tracker's accounts table, as Simkl's and Trakt's
// are after their migrations.
func trackerAccountsSQL(table string) string {
	return `
CREATE TABLE ` + table + ` (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	access_token TEXT NOT NULL,
	refresh_token TEXT NOT NULL DEFAULT '',
	expires_at INTEGER NOT NULL DEFAULT 0,
	username TEXT NOT NULL DEFAULT '',
	account_ref TEXT NOT NULL DEFAULT '',
	scrobble INTEGER NOT NULL DEFAULT 1,
	watchlist INTEGER NOT NULL DEFAULT 1,
	linked_at INTEGER NOT NULL,
	import_status TEXT NOT NULL DEFAULT '',
	import_at INTEGER NOT NULL DEFAULT 0,
	import_movies INTEGER NOT NULL DEFAULT 0,
	import_episodes INTEGER NOT NULL DEFAULT 0
);`
}

// SourceRef names a release or file so it's known again after its stored copy
// was replaced: Key is its digest ("file:" and an ID for a file).
type SourceRef struct{ Key, Name, Quality string }

// SourceMemory is what one profile played of a title on one device.
type SourceMemory struct {
	UserID, DeviceID, ItemID, ShowID string
	// Last is what played last. Asked is the size and speed limits the player
	// had asked for, under which Last was the best choice.
	Last   SourceRef
	LastAt int64
	Asked  string
	// Pick is the one chosen by hand, if any.
	Pick   SourceRef
	PickAt int64
}

const sourceMemoryCols = `user_id, device_id, item_id, show_id, last_key, last_name, last_quality, last_at, asked, pick_key, pick_name, pick_quality, pick_at`

func scanSourceMemory(row interface{ Scan(...any) error }) (*SourceMemory, error) {
	m := &SourceMemory{}
	err := row.Scan(&m.UserID, &m.DeviceID, &m.ItemID, &m.ShowID, &m.Last.Key, &m.Last.Name, &m.Last.Quality, &m.LastAt, &m.Asked,
		&m.Pick.Key, &m.Pick.Name, &m.Pick.Quality, &m.PickAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return m, err
}

// RememberSource saves what a profile played; a zero Pick leaves an earlier
// pick alone.
func (d *DB) RememberSource(ctx context.Context, m SourceMemory) error {
	_, err := d.ExecContext(ctx, `INSERT INTO source_memory (`+sourceMemoryCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(user_id, device_id, item_id) DO UPDATE SET show_id=excluded.show_id, last_key=excluded.last_key, last_name=excluded.last_name,
		last_quality=excluded.last_quality, last_at=excluded.last_at, asked=excluded.asked,
		pick_key=CASE WHEN excluded.pick_at>0 THEN excluded.pick_key ELSE pick_key END,
		pick_name=CASE WHEN excluded.pick_at>0 THEN excluded.pick_name ELSE pick_name END,
		pick_quality=CASE WHEN excluded.pick_at>0 THEN excluded.pick_quality ELSE pick_quality END,
		pick_at=CASE WHEN excluded.pick_at>0 THEN excluded.pick_at ELSE pick_at END`,
		m.UserID, m.DeviceID, m.ItemID, m.ShowID, m.Last.Key, m.Last.Name, m.Last.Quality, m.LastAt, m.Asked,
		m.Pick.Key, m.Pick.Name, m.Pick.Quality, m.PickAt)
	return err
}

// SourceMemoryFor is what a profile played of a title on a device, or nil.
func (d *DB) SourceMemoryFor(ctx context.Context, userID, deviceID, itemID string) (*SourceMemory, error) {
	return scanSourceMemory(d.QueryRowContext(ctx, `SELECT `+sourceMemoryCols+` FROM source_memory WHERE user_id=? AND device_id=? AND item_id=?`,
		userID, deviceID, itemID))
}

// ShowSourceMemory is what a profile last played of a show on a device, and
// the last episode they picked a source for; either can be nil.
func (d *DB) ShowSourceMemory(ctx context.Context, userID, deviceID, showID string) (last, pick *SourceMemory, err error) {
	if showID == "" {
		return nil, nil, nil
	}
	const q = `SELECT ` + sourceMemoryCols + ` FROM source_memory WHERE user_id=? AND device_id=? AND show_id=?`
	if last, err = scanSourceMemory(d.QueryRowContext(ctx, q+` ORDER BY last_at DESC, rowid DESC LIMIT 1`, userID, deviceID, showID)); err != nil {
		return nil, nil, err
	}
	pick, err = scanSourceMemory(d.QueryRowContext(ctx, q+` AND pick_at>0 ORDER BY pick_at DESC, rowid DESC LIMIT 1`, userID, deviceID, showID))
	return last, pick, err
}

// ForgetSource goes back to Auto for a title on a device: what was picked and
// played of it is forgotten, and for an episode, of its whole show.
func (d *DB) ForgetSource(ctx context.Context, userID, deviceID, itemID, showID string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM source_memory WHERE user_id=? AND device_id=? AND (item_id=? OR (?<>'' AND show_id=?))`,
		userID, deviceID, itemID, showID, showID)
	return err
}

// WantedSources are the releases people played of a title, and the latest of
// other episodes of its show, so a new lookup can find them again.
func (d *DB) WantedSources(ctx context.Context, itemID, showID string) (same, show []SourceRef, err error) {
	read := func(q string, args ...any) (out []SourceRef, err error) {
		rows, err := d.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var last, pick SourceRef
			if err := rows.Scan(&last.Key, &last.Name, &last.Quality, &pick.Key, &pick.Name, &pick.Quality); err != nil {
				return nil, err
			}
			if pick.Key != "" {
				out = append(out, pick)
			}
			if last.Key != "" && last.Key != pick.Key {
				out = append(out, last)
			}
		}
		return out, rows.Err()
	}
	const cols = `SELECT last_key, last_name, last_quality, pick_key, pick_name, pick_quality FROM source_memory`
	if same, err = read(cols+` WHERE item_id=? ORDER BY last_at DESC LIMIT 10`, itemID); err != nil || showID == "" {
		return same, nil, err
	}
	show, err = read(cols+` WHERE show_id=? AND item_id<>? ORDER BY last_at DESC LIMIT 5`, showID, itemID)
	return same, show, err
}
