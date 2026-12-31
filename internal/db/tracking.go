package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// TrackerAccount is a user's linked tracker account.
type TrackerAccount struct {
	UserID       string `json:"-"`
	AccessToken  string `json:"-"`
	RefreshToken string `json:"-"`
	ExpiresAt    int64  `json:"-"`
	Username     string `json:"username"`
	Scrobble     bool   `json:"scrobble"`
	// Watchlist keeps the watchlist here and the tracker's the same.
	Watchlist      bool   `json:"watchlist"`
	LinkedAt       int64  `json:"linkedAt"`
	ImportStatus   string `json:"importStatus"` // "", "running", "done" or an error
	ImportAt       int64  `json:"importAt,omitempty"`
	ImportMovies   int    `json:"importMovies"`
	ImportEpisodes int    `json:"importEpisodes"`
	// HistorySent: what was watched here before linking has been sent.
	HistorySent bool `json:"-"`
	// Ref is the tracker's own ID for the account.
	Ref string `json:"-"`
}

// SimklAccount is a user's linked Simkl account.
type SimklAccount = TrackerAccount

// Trackers, each with an accounts table ("simkl_accounts").
const (
	Simkl    = "simkl"
	Trakt    = "trakt"
	MDBList  = "mdblist"
	Bingecat = "bingecat"
)

// Trackers lists every tracker, in the order they're shown.
var Trackers = []string{Simkl, Trakt, MDBList, Bingecat}

func trackerTable(tracker string) string {
	switch tracker {
	case Trakt, MDBList, Bingecat:
		return tracker + "_accounts"
	}
	return "simkl_accounts"
}

// GetTracker returns the user's linked account on a tracker, or nil.
func (d *DB) GetTracker(ctx context.Context, tracker, userID string) (*TrackerAccount, error) {
	a := &TrackerAccount{UserID: userID}
	err := d.QueryRowContext(ctx, `SELECT access_token, refresh_token, expires_at, username, scrobble, watchlist, linked_at,
		import_status, import_at, import_movies, import_episodes, history_sent FROM `+trackerTable(tracker)+` WHERE user_id=?`, userID).
		Scan(&a.AccessToken, &a.RefreshToken, &a.ExpiresAt, &a.Username, &a.Scrobble, &a.Watchlist, &a.LinkedAt,
			&a.ImportStatus, &a.ImportAt, &a.ImportMovies, &a.ImportEpisodes, &a.HistorySent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return a, nil
}

// LinkTracker stores a newly approved account, replacing any earlier one.
func (d *DB) LinkTracker(ctx context.Context, tracker string, a *TrackerAccount) error {
	// It may be another account, so its watchlist is merged in afresh.
	if err := d.ForgetWatchlistSync(ctx, tracker, a.UserID); err != nil {
		return err
	}
	_, err := d.ExecContext(ctx, `INSERT INTO `+trackerTable(tracker)+` (user_id, access_token, refresh_token, expires_at, username, scrobble, linked_at, account_ref)
		VALUES (?,?,?,?,?,1,?,?) ON CONFLICT(user_id) DO UPDATE SET access_token=excluded.access_token, refresh_token=excluded.refresh_token,
		expires_at=excluded.expires_at, username=excluded.username, linked_at=excluded.linked_at, account_ref=excluded.account_ref, history_sent=0`,
		a.UserID, a.AccessToken, a.RefreshToken, a.ExpiresAt, a.Username, Now(), a.Ref)
	if err == nil && tracker == Simkl {
		_, err = d.ExecContext(ctx, `UPDATE simkl_accounts SET library='' WHERE user_id=?`, a.UserID)
	}
	return err
}

func (d *DB) SetTrackerTokens(ctx context.Context, tracker, userID, access, refresh string, expires int64) error {
	_, err := d.ExecContext(ctx, `UPDATE `+trackerTable(tracker)+` SET access_token=?, refresh_token=?, expires_at=? WHERE user_id=?`,
		access, refresh, expires, userID)
	return err
}

func (d *DB) SetTrackerScrobble(ctx context.Context, tracker, userID string, on bool) error {
	_, err := d.ExecContext(ctx, `UPDATE `+trackerTable(tracker)+` SET scrobble=? WHERE user_id=?`, on, userID)
	return err
}

// SetTrackerWatchlist turns watchlist sync on or off. What was in step is
// forgotten either way: turning it on again merges the two lists rather than
// taking everything that changed meanwhile for removals.
func (d *DB) SetTrackerWatchlist(ctx context.Context, tracker, userID string, on bool) error {
	res, err := d.ExecContext(ctx, `UPDATE `+trackerTable(tracker)+` SET watchlist=? WHERE user_id=? AND watchlist<>?`, on, userID, on)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	return d.ForgetWatchlistSync(ctx, tracker, userID)
}

func (d *DB) SetTrackerImport(ctx context.Context, tracker, userID, status string, movies, episodes int) error {
	_, err := d.ExecContext(ctx, `UPDATE `+trackerTable(tracker)+` SET import_status=?, import_at=?, import_movies=?, import_episodes=? WHERE user_id=?`,
		status, Now(), movies, episodes, userID)
	return err
}

// historySentSQL: whether what each person watched before linking a tracker
// has been sent to it. Accounts linked before this existed get theirs sent.
const historySentSQL = `ALTER TABLE simkl_accounts ADD COLUMN history_sent INTEGER NOT NULL DEFAULT 0;
ALTER TABLE trakt_accounts ADD COLUMN history_sent INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mdblist_accounts ADD COLUMN history_sent INTEGER NOT NULL DEFAULT 0;
ALTER TABLE bingecat_accounts ADD COLUMN history_sent INTEGER NOT NULL DEFAULT 0;`

// simklLibrarySQL: a copy of each linked account's Simkl lists, as JSON, and
// how far it's up to date.
const simklLibrarySQL = `ALTER TABLE simkl_accounts ADD COLUMN library TEXT NOT NULL DEFAULT '';`

func (d *DB) SimklLibrary(ctx context.Context, userID string) (string, error) {
	var l string
	err := d.QueryRowContext(ctx, `SELECT library FROM simkl_accounts WHERE user_id=?`, userID).Scan(&l)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return l, err
}

// SetSimklLibrary stores it for the account linked at linkedAt.
func (d *DB) SetSimklLibrary(ctx context.Context, userID string, linkedAt int64, library string) error {
	_, err := d.ExecContext(ctx, `UPDATE simkl_accounts SET library=? WHERE user_id=? AND linked_at=?`, library, userID, linkedAt)
	return err
}

// SetHistorySent notes that, for the account linked at linkedAt.
func (d *DB) SetHistorySent(ctx context.Context, tracker, userID string, linkedAt int64) error {
	_, err := d.ExecContext(ctx, `UPDATE `+trackerTable(tracker)+` SET history_sent=1 WHERE user_id=? AND linked_at=?`, userID, linkedAt)
	return err
}

// WatchedPlay is a movie or episode someone watched, by the movie's or the
// show's ids. Episode is 0 for a movie.
type WatchedPlay struct {
	TMDBID, Year    int
	IMDBID, Title   string
	Season, Episode int
	At              int64
}

// WatchedPlays lists what a user watched, oldest first, leaving out titles
// no tracker could know.
func (d *DB) WatchedPlays(ctx context.Context, userID string) ([]WatchedPlay, error) {
	rows, err := d.QueryContext(ctx, `SELECT COALESCE(t.tmdb_id,0), TRIM(COALESCE(t.imdb_id,'')), t.title, COALESCE(t.year,0),
		CASE i.kind WHEN 'episode' THEN COALESCE(i.season_number,0) ELSE 0 END, CASE i.kind WHEN 'episode' THEN COALESCE(i.episode_number,0) ELSE 0 END, w.updated_at
		FROM watch_state w JOIN items i ON i.id=w.item_id JOIN items t ON t.id=CASE i.kind WHEN 'episode' THEN i.show_id ELSE i.id END
		WHERE w.user_id=? AND w.watched=1 AND (i.kind='movie' OR (i.kind='episode' AND i.episode_number>0))
		AND (COALESCE(t.tmdb_id,0)>0 OR TRIM(COALESCE(t.imdb_id,''))<>'')
		ORDER BY w.updated_at, t.id, i.season_number, i.episode_number`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WatchedPlay
	for rows.Next() {
		var p WatchedPlay
		if err := rows.Scan(&p.TMDBID, &p.IMDBID, &p.Title, &p.Year, &p.Season, &p.Episode, &p.At); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// TrackerUsers lists the users who linked a tracker.
func (d *DB) TrackerUsers(ctx context.Context, tracker string) ([]string, error) {
	rows, err := d.QueryContext(ctx, `SELECT user_id FROM `+trackerTable(tracker))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (d *DB) UnlinkTracker(ctx context.Context, tracker, userID string) error {
	if err := d.ForgetWatchlistSync(ctx, tracker, userID); err != nil {
		return err
	}
	_, err := d.ExecContext(ctx, `DELETE FROM `+trackerTable(tracker)+` WHERE user_id=?`, userID)
	return err
}

// GetSimkl returns the user's linked Simkl account, or nil.
func (d *DB) GetSimkl(ctx context.Context, userID string) (*SimklAccount, error) {
	return d.GetTracker(ctx, Simkl, userID)
}

func (d *DB) LinkSimkl(ctx context.Context, a *SimklAccount) error {
	return d.LinkTracker(ctx, Simkl, a)
}

func (d *DB) SetSimklTokens(ctx context.Context, userID, access, refresh string, expires int64) error {
	return d.SetTrackerTokens(ctx, Simkl, userID, access, refresh, expires)
}

func (d *DB) SetSimklScrobble(ctx context.Context, userID string, on bool) error {
	return d.SetTrackerScrobble(ctx, Simkl, userID, on)
}

func (d *DB) SetSimklImport(ctx context.Context, userID, status string, movies, episodes int) error {
	return d.SetTrackerImport(ctx, Simkl, userID, status, movies, episodes)
}

func (d *DB) UnlinkSimkl(ctx context.Context, userID string) error {
	return d.UnlinkTracker(ctx, Simkl, userID)
}

// ExternalItem is a movie or show with the ids trackers know it by.
type ExternalItem struct {
	ID        string
	LibraryID string
	Kind      string
	TMDBID    int
	IMDBID    string
	Title     string
	Year      int
}

// ExternalItems lists every movie and show, for matching a tracker's history.
func (d *DB) ExternalItems(ctx context.Context) ([]ExternalItem, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, library_id, kind, tmdb_id, imdb_id, title, year FROM items WHERE kind IN ('movie','show')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExternalItem
	for rows.Next() {
		var e ExternalItem
		var imdb sql.NullString
		var tmdb sql.NullInt64
		var year sql.NullInt64
		if err := rows.Scan(&e.ID, &e.LibraryID, &e.Kind, &tmdb, &imdb, &e.Title, &year); err != nil {
			return nil, err
		}
		e.TMDBID, e.IMDBID, e.Year = int(tmdb.Int64), strings.TrimSpace(imdb.String), int(year.Int64)
		out = append(out, e)
	}
	return out, rows.Err()
}

// EpisodeIDs maps [season, episode] to the item id of each episode of a show.
func (d *DB) EpisodeIDs(ctx context.Context, showID string) (map[[2]int]string, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, season_number, episode_number FROM items WHERE show_id=? AND kind='episode'`, showID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[[2]int]string{}
	for rows.Next() {
		var id string
		var s, e int
		if err := rows.Scan(&id, &s, &e); err != nil {
			return nil, err
		}
		out[[2]int{s, e}] = id
	}
	return out, rows.Err()
}

// ImportWatched marks items watched (item id → when, unix seconds) without
// touching ones already watched. It returns how many changed.
func (d *DB) ImportWatched(ctx context.Context, userID string, marks map[string]int64) (int, error) {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	st, err := tx.PrepareContext(ctx, `INSERT INTO watch_state (user_id, item_id, position, duration, watched, updated_at) VALUES (?,?,0,0,1,?)
		ON CONFLICT(user_id, item_id) DO UPDATE SET watched=1, position=0 WHERE watch_state.watched=0`)
	if err != nil {
		return 0, err
	}
	defer st.Close()
	n := 0
	for id, at := range marks {
		if at <= 0 {
			at = Now()
		}
		res, err := st.ExecContext(ctx, userID, id, at)
		if err != nil {
			return n, err
		}
		if c, _ := res.RowsAffected(); c > 0 {
			n++
		}
	}
	return n, tx.Commit()
}

// ImportProgress records where a user paused an item (unix seconds) unless
// it's already watched or has newer progress here. It reports whether it
// changed anything.
func (d *DB) ImportProgress(ctx context.Context, userID, itemID string, pos, dur float64, at int64) (bool, error) {
	if at <= 0 {
		at = Now()
	}
	res, err := d.ExecContext(ctx, `INSERT INTO watch_state (user_id, item_id, position, duration, watched, updated_at) VALUES (?,?,?,?,0,?)
		ON CONFLICT(user_id, item_id) DO UPDATE SET position=excluded.position, duration=excluded.duration, updated_at=excluded.updated_at
		WHERE watch_state.watched=0 AND watch_state.updated_at < excluded.updated_at`, userID, itemID, pos, dur, at)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ExternalMark is something a tracker says a user watched, by TMDB id (the
// show's, for an episode). Season and Episode are -1 for a movie or show.
type ExternalMark struct {
	Kind      string
	TMDBID    int
	Season    int
	Episode   int
	WatchedAt int64
}

// ImportExternalWatched keeps marks for titles the server doesn't have.
func (d *DB) ImportExternalWatched(ctx context.Context, userID string, marks []ExternalMark) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := tx.PrepareContext(ctx, `INSERT INTO external_watched (user_id, kind, tmdb_id, season, episode, watched_at) VALUES (?,?,?,?,?,?)
		ON CONFLICT DO UPDATE SET watched_at=excluded.watched_at`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, m := range marks {
		if m.WatchedAt <= 0 {
			m.WatchedAt = Now()
		}
		if _, err := st.ExecContext(ctx, userID, m.Kind, m.TMDBID, m.Season, m.Episode, m.WatchedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ApplyExternalWatched turns marks for titles the server now has into
// watch state, then drops them, so unmarking a title later sticks.
// Episodes not added yet keep their marks.
func (d *DB) ApplyExternalWatched(ctx context.Context) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`INSERT INTO watch_state (user_id, item_id, position, duration, watched, updated_at)
			SELECT x.user_id, i.id, 0, 0, 1, x.watched_at FROM external_watched x
			JOIN items i ON i.kind='movie' AND i.tmdb_id=x.tmdb_id WHERE x.kind='movie'
			ON CONFLICT(user_id, item_id) DO UPDATE SET watched=1, position=0 WHERE watch_state.watched=0`,
		`INSERT INTO watch_state (user_id, item_id, position, duration, watched, updated_at)
			SELECT x.user_id, e.id, 0, 0, 1, x.watched_at FROM external_watched x
			JOIN items s ON s.kind='show' AND s.tmdb_id=x.tmdb_id
			JOIN items e ON e.show_id=s.id AND e.kind='episode' AND e.season_number=x.season AND e.episode_number=x.episode
			WHERE x.kind='episode'
			ON CONFLICT(user_id, item_id) DO UPDATE SET watched=1, position=0 WHERE watch_state.watched=0`,
		`DELETE FROM external_watched WHERE
			(kind IN ('movie','show') AND EXISTS (SELECT 1 FROM items i WHERE i.kind=external_watched.kind AND i.tmdb_id=external_watched.tmdb_id))
			OR (kind='episode' AND EXISTS (SELECT 1 FROM items s JOIN items e ON e.show_id=s.id AND e.kind='episode'
				WHERE s.kind='show' AND s.tmdb_id=external_watched.tmdb_id AND e.season_number=external_watched.season AND e.episode_number=external_watched.episode))`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ApplyExternalWatchedFor is ApplyExternalWatched for one title, by its kind
// ("movie" or "show") and TMDB id: what a title just added needs, without
// sweeping every user's marks.
func (d *DB) ApplyExternalWatchedFor(ctx context.Context, kind string, tmdbID int) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var qs []string
	switch kind {
	case "movie":
		qs = []string{
			`INSERT INTO watch_state (user_id, item_id, position, duration, watched, updated_at)
				SELECT x.user_id, i.id, 0, 0, 1, x.watched_at FROM external_watched x
				JOIN items i ON i.kind='movie' AND i.tmdb_id=x.tmdb_id WHERE x.kind='movie' AND x.tmdb_id=?1
				ON CONFLICT(user_id, item_id) DO UPDATE SET watched=1, position=0 WHERE watch_state.watched=0`,
			`DELETE FROM external_watched WHERE kind='movie' AND tmdb_id=?1
				AND EXISTS (SELECT 1 FROM items i WHERE i.kind='movie' AND i.tmdb_id=?1)`,
		}
	case "show":
		qs = []string{
			`INSERT INTO watch_state (user_id, item_id, position, duration, watched, updated_at)
				SELECT x.user_id, e.id, 0, 0, 1, x.watched_at FROM external_watched x
				JOIN items s ON s.kind='show' AND s.tmdb_id=x.tmdb_id
				JOIN items e ON e.show_id=s.id AND e.kind='episode' AND e.season_number=x.season AND e.episode_number=x.episode
				WHERE x.kind='episode' AND x.tmdb_id=?1
				ON CONFLICT(user_id, item_id) DO UPDATE SET watched=1, position=0 WHERE watch_state.watched=0`,
			`DELETE FROM external_watched WHERE tmdb_id=?1 AND (
				(kind='show' AND EXISTS (SELECT 1 FROM items i WHERE i.kind='show' AND i.tmdb_id=?1))
				OR (kind='episode' AND EXISTS (SELECT 1 FROM items s JOIN items e ON e.show_id=s.id AND e.kind='episode'
					WHERE s.kind='show' AND s.tmdb_id=?1 AND e.season_number=external_watched.season AND e.episode_number=external_watched.episode)))`,
		}
	default:
		return nil
	}
	for _, q := range qs {
		if _, err := tx.ExecContext(ctx, q, tmdbID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ExternalWatched reports which of these movies or shows (by TMDB id) a
// user watched elsewhere; a show counts once it's finished.
func (d *DB) ExternalWatched(ctx context.Context, userID, kind string, tmdbIDs []int) (map[int]bool, error) {
	out := map[int]bool{}
	if len(tmdbIDs) == 0 {
		return out, nil
	}
	args := []any{userID, kind}
	for _, id := range tmdbIDs {
		args = append(args, id)
	}
	rows, err := d.QueryContext(ctx, `SELECT tmdb_id FROM external_watched WHERE user_id=? AND kind=? AND tmdb_id IN (`+placeholders(len(tmdbIDs))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// ExternalProgress is where a tracker says a user paused a title the server
// doesn't have, by TMDB id (the show's, for an episode).
type ExternalProgress struct {
	Kind     string // "movie" or "episode"
	TMDBID   int
	Season   int
	Episode  int
	Percent  float64
	PausedAt int64
}

// ImportExternalProgress keeps pause points for titles the server doesn't
// have.
func (d *DB) ImportExternalProgress(ctx context.Context, userID string, ps []ExternalProgress) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := tx.PrepareContext(ctx, `INSERT INTO external_progress (user_id, kind, tmdb_id, season, episode, percent, paused_at) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT DO UPDATE SET percent=excluded.percent, paused_at=excluded.paused_at WHERE excluded.paused_at >= external_progress.paused_at`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, p := range ps {
		if p.PausedAt <= 0 {
			p.PausedAt = Now()
		}
		if _, err := st.ExecContext(ctx, userID, p.Kind, p.TMDBID, p.Season, p.Episode, p.Percent, p.PausedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// lengthOf is an item's length in seconds for turning a tracker's percentage
// into a position: its file's, else its runtime, else (an episode TMDB has
// no runtime for) its show's. i is the item's alias.
const lengthOf = `COALESCE(NULLIF((SELECT MAX(f.duration) FROM media_files f WHERE f.item_id=i.id),0),
	NULLIF(i.runtime_min,0)*60, NULLIF((SELECT p.runtime_min FROM items p WHERE p.id=i.show_id),0)*60, 0)`

// PlayLength is lengthOf for one item, 0 when nothing says.
func (d *DB) PlayLength(ctx context.Context, itemID string) (float64, error) {
	var n float64
	err := d.QueryRowContext(ctx, `SELECT `+lengthOf+` FROM items i WHERE i.id=?`, itemID).Scan(&n)
	return n, err
}

// ApplyExternalProgressFor turns pause points for one title just added (kind
// "movie" or "show", by TMDB id) into resume positions from its runtime,
// then drops them. A pause older than the user's own progress loses.
func (d *DB) ApplyExternalProgressFor(ctx context.Context, kind string, tmdbID int) error {
	var match string
	switch kind {
	case "movie":
		match = `JOIN items i ON i.kind='movie' AND i.tmdb_id=x.tmdb_id WHERE x.kind='movie'`
	case "show":
		match = `JOIN items s ON s.kind='show' AND s.tmdb_id=x.tmdb_id
			JOIN items i ON i.show_id=s.id AND i.kind='episode' AND i.season_number=x.season AND i.episode_number=x.episode
			WHERE x.kind='episode'`
	default:
		return nil
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`INSERT INTO watch_state (user_id, item_id, position, duration, watched, updated_at)
			SELECT x.user_id, i.id, ` + lengthOf + `*x.percent/100, ` + lengthOf + `, 0, x.paused_at FROM external_progress x
			` + match + ` AND x.tmdb_id=?1 AND ` + lengthOf + ` > 0
			ON CONFLICT(user_id, item_id) DO UPDATE SET position=excluded.position, duration=excluded.duration, updated_at=excluded.updated_at
			WHERE watch_state.watched=0 AND watch_state.updated_at < excluded.updated_at`,
		`DELETE FROM external_progress WHERE rowid IN (SELECT x.rowid FROM external_progress x ` + match + ` AND x.tmdb_id=?1)`,
	} {
		if _, err := tx.ExecContext(ctx, q, tmdbID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
