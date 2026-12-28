package db

import "context"

// OnlineSubtitle is a subtitle fetched from a subtitle site for an item.
type OnlineSubtitle struct {
	ItemID   string
	Key      string
	Provider string
	Language string
	Name     string
}

func (d *DB) AddOnlineSubtitle(ctx context.Context, s OnlineSubtitle) error {
	_, err := d.ExecContext(ctx, `INSERT INTO online_subtitles (item_id, key, provider, language, name, created_at) VALUES (?,?,?,?,?,?)
		ON CONFLICT DO NOTHING`, s.ItemID, s.Key, s.Provider, s.Language, s.Name, Now())
	return err
}

// OnlineSubtitles lists an item's fetched subtitles, oldest first, so their
// track numbers stay put as more are added.
func (d *DB) OnlineSubtitles(ctx context.Context, itemID string) ([]OnlineSubtitle, error) {
	rows, err := d.QueryContext(ctx, `SELECT item_id, key, provider, language, name FROM online_subtitles WHERE item_id=? ORDER BY created_at, rowid`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OnlineSubtitle
	for rows.Next() {
		var s OnlineSubtitle
		if err := rows.Scan(&s.ItemID, &s.Key, &s.Provider, &s.Language, &s.Name); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// OnlineSubtitleKeys lists every fetched subtitle file still in use.
func (d *DB) OnlineSubtitleKeys(ctx context.Context) (map[string]bool, error) {
	rows, err := d.QueryContext(ctx, `SELECT DISTINCT key FROM online_subtitles`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

// SetSubtitleFit remembers whether a fetched subtitle fits a file.
func (d *DB) SetSubtitleFit(ctx context.Context, fileID, key, language string, fits bool) error {
	_, err := d.ExecContext(ctx, `INSERT INTO subtitle_fits (file_id, key, language, fits, checked_at) VALUES (?,?,?,?,?)
		ON CONFLICT(file_id, key) DO UPDATE SET fits=excluded.fits, checked_at=excluded.checked_at`, fileID, key, language, fits, Now())
	return err
}

// SubtitleFits says which fetched subtitles were found to fit a file (true)
// or not (false), by key.
func (d *DB) SubtitleFits(ctx context.Context, fileID string) (map[string]bool, error) {
	rows, err := d.QueryContext(ctx, `SELECT key, fits FROM subtitle_fits WHERE file_id=?`, fileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var k string
		var fits bool
		if err := rows.Scan(&k, &fits); err != nil {
			return nil, err
		}
		out[k] = fits
	}
	return out, rows.Err()
}
