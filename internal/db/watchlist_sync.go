package db

import (
	"context"
	"strings"
)

// How a title on a watchlist stood with a tracker's when they last met.
const (
	WatchlistBoth = "both" // on both lists
	// WatchlistSent was added to the tracker, which hasn't listed it since.
	WatchlistSent = "sent"
	// WatchlistKept is on the list here and not the tracker's, on purpose: it
	// left that one by being watched, or the tracker doesn't know it.
	WatchlistKept = "kept"
	// WatchlistRemoved was taken off here, and the tracker is still to be told.
	WatchlistRemoved = "removed"
)

// TitleRef names a movie or show ("movie" or "show") the way trackers do.
type TitleRef struct {
	Kind   string
	TMDBID int
	IMDBID string
}

// WatchlistTitle is a title on someone's watchlist.
type WatchlistTitle struct {
	TitleRef
	ItemID string
	Title  string
	Year   int
	// Started: they've watched some of it.
	Started bool
}

// WatchlistTitles lists a user's watchlist, newest first, leaving out titles
// no tracker could know.
func (d *DB) WatchlistTitles(ctx context.Context, userID string) ([]WatchlistTitle, error) {
	rows, err := d.QueryContext(ctx, `SELECT i.id, i.kind, COALESCE(i.tmdb_id,0), TRIM(COALESCE(i.imdb_id,'')), i.title, COALESCE(i.year,0),
		EXISTS (SELECT 1 FROM watch_state w WHERE w.user_id=l.user_id AND w.item_id=i.id AND (w.watched=1 OR w.position>0))
		OR (i.kind='show' AND EXISTS (SELECT 1 FROM watch_state w JOIN items e ON e.id=w.item_id
			WHERE w.user_id=l.user_id AND e.show_id=i.id AND (w.watched=1 OR w.position>0)))
		FROM watchlist l JOIN items i ON i.id=l.item_id
		WHERE l.user_id=? AND i.kind IN ('movie','show') AND (COALESCE(i.tmdb_id,0)>0 OR TRIM(COALESCE(i.imdb_id,''))<>'')
		ORDER BY l.added_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WatchlistTitle
	for rows.Next() {
		var t WatchlistTitle
		if err := rows.Scan(&t.ItemID, &t.Kind, &t.TMDBID, &t.IMDBID, &t.Title, &t.Year, &t.Started); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (d *DB) setWatchlist(ctx context.Context, userID, itemID string, on bool, at int64) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	const title = ` WHERE user_id=?1 AND EXISTS (SELECT 1 FROM items i WHERE i.id=?2 AND i.kind=watchlist_sync.kind
		AND ((watchlist_sync.tmdb_id>0 AND i.tmdb_id=watchlist_sync.tmdb_id) OR (watchlist_sync.imdb_id<>'' AND i.imdb_id=watchlist_sync.imdb_id)))`
	if on {
		if _, err := tx.ExecContext(ctx, `INSERT INTO watchlist (user_id, item_id, added_at) VALUES (?,?,?) ON CONFLICT DO NOTHING`, userID, itemID, at); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM watchlist_sync`+title+` AND state='removed'`, userID, itemID)
	} else {
		if _, err := tx.ExecContext(ctx, `DELETE FROM watchlist WHERE user_id=? AND item_id=?`, userID, itemID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE watchlist_sync SET state='removed'`+title, userID, itemID)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// AddToWatchlistAt adds an item a tracker listed, dated when it was put there.
func (d *DB) AddToWatchlistAt(ctx context.Context, userID, itemID string, at int64) error {
	if at <= 0 {
		at = Now()
	}
	return d.setWatchlist(ctx, userID, itemID, true, at)
}

// SyncedTitle is a title and how it stood at the last sync.
type SyncedTitle struct {
	TitleRef
	State string
}

func (d *DB) WatchlistSync(ctx context.Context, tracker, userID string) ([]SyncedTitle, error) {
	rows, err := d.QueryContext(ctx, `SELECT kind, tmdb_id, imdb_id, state FROM watchlist_sync WHERE user_id=? AND tracker=?`, userID, tracker)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SyncedTitle
	for rows.Next() {
		var t SyncedTitle
		if err := rows.Scan(&t.Kind, &t.TMDBID, &t.IMDBID, &t.State); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetWatchlistSync notes how a title stands with a tracker; an empty state
// forgets it. A title taken off the list while the sync was running stays to
// be removed.
func (d *DB) SetWatchlistSync(ctx context.Context, tracker, userID string, t TitleRef, state string) error {
	if state == "" {
		_, err := d.ExecContext(ctx, `DELETE FROM watchlist_sync WHERE user_id=? AND tracker=? AND kind=? AND tmdb_id=? AND imdb_id=?`,
			userID, tracker, t.Kind, t.TMDBID, t.IMDBID)
		return err
	}
	_, err := d.ExecContext(ctx, `INSERT INTO watchlist_sync (user_id, tracker, kind, tmdb_id, imdb_id, state)
		SELECT ?1, ?2, ?3, ?4, ?5, CASE WHEN EXISTS (SELECT 1 FROM watchlist l JOIN items i ON i.id=l.item_id WHERE l.user_id=?1 AND i.kind=?3
			AND ((?4>0 AND i.tmdb_id=?4) OR (?5<>'' AND i.imdb_id=?5))) THEN ?6 ELSE 'removed' END
		WHERE true ON CONFLICT DO UPDATE SET state=excluded.state`, userID, tracker, t.Kind, t.TMDBID, strings.TrimSpace(t.IMDBID), state)
	return err
}

// ForgetWatchlistSync drops what was in step with a tracker, so the next sync
// only merges.
func (d *DB) ForgetWatchlistSync(ctx context.Context, tracker, userID string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM watchlist_sync WHERE user_id=? AND tracker=?`, userID, tracker)
	return err
}
