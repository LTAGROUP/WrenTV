package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// ---------- releases known to be bad ----------

// BadRelease is a release that isn't to be picked again for now. Key is its
// info hash, or a digest of its link; ExpiresAt 0 never expires.
type BadRelease struct {
	Key       string `json:"key"`
	Kind      string `json:"kind"` // torrent, usenet, addon
	Name      string `json:"name"`
	Reason    string `json:"reason"`
	Class     string `json:"class"` // missing, corrupt, wrong_title, failed_playback, owner, cdn
	Source    string `json:"-"`     // for missing: which news servers said so
	ItemID    string `json:"itemId,omitempty"`
	Auto      bool   `json:"auto"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
}

// PutBadRelease adds or renews an entry. What the owner blocked stays as it
// is: an automatic entry mustn't give it an end.
func (d *DB) PutBadRelease(ctx context.Context, b BadRelease) error {
	_, err := d.ExecContext(ctx, `INSERT INTO bad_releases (key, kind, name, reason, class, source, item_id, auto, created_at, expires_at)
		VALUES (?,?,?,?,?,?,?,?,?,?) ON CONFLICT(key) DO UPDATE SET kind=excluded.kind, name=excluded.name, reason=excluded.reason,
		class=excluded.class, source=excluded.source, item_id=excluded.item_id, auto=excluded.auto, created_at=excluded.created_at,
		expires_at=excluded.expires_at WHERE bad_releases.auto=1 OR excluded.auto=0`,
		b.Key, b.Kind, b.Name, b.Reason, b.Class, b.Source, b.ItemID, b.Auto, b.CreatedAt, b.ExpiresAt)
	return err
}

// BadReleases lists the entries still in force, newest first.
func (d *DB) BadReleases(ctx context.Context) ([]BadRelease, error) {
	rows, err := d.QueryContext(ctx, `SELECT key, kind, name, reason, class, source, item_id, auto, created_at, expires_at
		FROM bad_releases WHERE expires_at=0 OR expires_at>? ORDER BY created_at DESC`, Now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BadRelease{}
	for rows.Next() {
		var b BadRelease
		if err := rows.Scan(&b.Key, &b.Kind, &b.Name, &b.Reason, &b.Class, &b.Source, &b.ItemID, &b.Auto, &b.CreatedAt, &b.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// DeleteBadRelease removes an entry and says whether there was one.
func (d *DB) DeleteBadRelease(ctx context.Context, key string) (bool, error) {
	res, err := d.ExecContext(ctx, `DELETE FROM bad_releases WHERE key=?`, key)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DeleteExpiredBadReleases drops entries that have run out.
func (d *DB) DeleteExpiredBadReleases(ctx context.Context) error {
	_, err := d.ExecContext(ctx, `DELETE FROM bad_releases WHERE expires_at>0 AND expires_at<=?`, Now())
	return err
}

// DeleteMissingExcept forgets what other news servers were missing: the ones
// in use now may still have it.
func (d *DB) DeleteMissingExcept(ctx context.Context, servers string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM bad_releases WHERE class='missing' AND source<>?`, servers)
	return err
}

// ---------- pinned releases ----------

// PinnedRelease is the owner's choice of release for one movie or episode.
type PinnedRelease struct {
	ItemID    string `json:"itemId"`
	Key       string `json:"key"`
	Name      string `json:"name"`
	Mode      string `json:"mode"` // strict or prefer
	CreatedAt int64  `json:"createdAt"`
	Title     string `json:"title,omitempty"`
}

func (d *DB) PutPinnedRelease(ctx context.Context, p PinnedRelease) error {
	_, err := d.ExecContext(ctx, `INSERT INTO pinned_releases (item_id, key, name, mode, created_at) VALUES (?,?,?,?,?)
		ON CONFLICT(item_id) DO UPDATE SET key=excluded.key, name=excluded.name, mode=excluded.mode, created_at=excluded.created_at`,
		p.ItemID, p.Key, p.Name, p.Mode, p.CreatedAt)
	return err
}

func (d *DB) GetPinnedRelease(ctx context.Context, itemID string) (*PinnedRelease, error) {
	p := &PinnedRelease{ItemID: itemID}
	err := d.QueryRowContext(ctx, `SELECT key, name, mode, created_at FROM pinned_releases WHERE item_id=?`, itemID).
		Scan(&p.Key, &p.Name, &p.Mode, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (d *DB) PinnedReleases(ctx context.Context) ([]PinnedRelease, error) {
	rows, err := d.QueryContext(ctx, `SELECT p.item_id, p.key, p.name, p.mode, p.created_at, COALESCE(i.title,'')
		FROM pinned_releases p LEFT JOIN items i ON i.id=p.item_id ORDER BY p.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PinnedRelease{}
	for rows.Next() {
		var p PinnedRelease
		if err := rows.Scan(&p.ItemID, &p.Key, &p.Name, &p.Mode, &p.CreatedAt, &p.Title); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) DeletePinnedRelease(ctx context.Context, itemID string) (bool, error) {
	res, err := d.ExecContext(ctx, `DELETE FROM pinned_releases WHERE item_id=?`, itemID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ---------- lookup history ----------

// Candidate is one release a lookup considered. Outcome is "chosen" (stored
// for playing), "kept" (passed the filters but wasn't needed) or "rejected".
type Candidate struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Source  string `json:"source"`
	Size    int64  `json:"size"`
	Quality string `json:"quality"`
	Score   int    `json:"score"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
}

// LookupRecord is one stream lookup.
type LookupRecord struct {
	ID      int64  `json:"id"`
	At      int64  `json:"at"`
	ItemID  string `json:"itemId"`
	Title   string `json:"title"`
	Trigger string `json:"trigger"` // play or background
	MS      int64  `json:"ms"`
	Found   int    `json:"found"`
	Winner  string `json:"winner,omitempty"`
	Error   string `json:"error,omitempty"`
	// Candidates is only filled by LookupByID.
	Candidates []Candidate `json:"candidates,omitempty"`
}

const (
	lookupRowsKept = 5000
	lookupDaysKept = 60
)

// AddLookup stores a lookup and drops the old ones past what is kept.
func (d *DB) AddLookup(ctx context.Context, l LookupRecord) (int64, error) {
	if l.Candidates == nil {
		l.Candidates = []Candidate{}
	}
	c, err := json.Marshal(l.Candidates)
	if err != nil {
		return 0, err
	}
	res, err := d.ExecContext(ctx, `INSERT INTO lookup_history (at, item_id, title, trigger, ms, found, winner, error, candidates)
		VALUES (?,?,?,?,?,?,?,?,?)`, l.At, l.ItemID, l.Title, l.Trigger, l.MS, l.Found, l.Winner, l.Error, string(c))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	_, err = d.ExecContext(ctx, `DELETE FROM lookup_history WHERE id<=? OR id IN (SELECT id FROM lookup_history WHERE at<? LIMIT 500)`,
		id-lookupRowsKept, Now()-lookupDaysKept*86400)
	return id, err
}

// Lookups lists lookups newest first, without their candidates. before is an
// id, for paging; search matches the title.
func (d *DB) Lookups(ctx context.Context, itemID, search string, before int64, limit int) ([]LookupRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	where, args := []string{"1=1"}, []any{}
	if itemID != "" {
		where, args = append(where, "item_id=?"), append(args, itemID)
	}
	if search != "" {
		where, args = append(where, "title LIKE ?"), append(args, "%"+search+"%")
	}
	if before > 0 {
		where, args = append(where, "id<?"), append(args, before)
	}
	rows, err := d.QueryContext(ctx, `SELECT id, at, item_id, title, trigger, ms, found, winner, error FROM lookup_history
		WHERE `+strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LookupRecord{}
	for rows.Next() {
		var l LookupRecord
		if err := rows.Scan(&l.ID, &l.At, &l.ItemID, &l.Title, &l.Trigger, &l.MS, &l.Found, &l.Winner, &l.Error); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (d *DB) LookupByID(ctx context.Context, id int64) (*LookupRecord, error) {
	l := &LookupRecord{}
	var c string
	err := d.QueryRowContext(ctx, `SELECT id, at, item_id, title, trigger, ms, found, winner, error, candidates FROM lookup_history WHERE id=?`, id).
		Scan(&l.ID, &l.At, &l.ItemID, &l.Title, &l.Trigger, &l.MS, &l.Found, &l.Winner, &l.Error, &c)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(c), &l.Candidates)
	return l, nil
}

// ---------- source health and usage ----------

// SourceHealth is a source's breaker as last saved. Source is "kind:name".
type SourceHealth struct {
	Source, Kind, Name, State string
	Failures                  int
	Until                     int64
	LastError                 string
	LastOK, LastFail          int64
	Paused                    bool
}

// PutSourceHealth saves a breaker's state; whether it's paused is left be.
func (d *DB) PutSourceHealth(ctx context.Context, h SourceHealth) error {
	_, err := d.ExecContext(ctx, `INSERT INTO source_health (source, kind, name, state, failures, until, last_error, last_ok, last_fail)
		VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT(source) DO UPDATE SET kind=excluded.kind, name=excluded.name, state=excluded.state,
		failures=excluded.failures, until=excluded.until, last_error=excluded.last_error, last_ok=excluded.last_ok, last_fail=excluded.last_fail`,
		h.Source, h.Kind, h.Name, h.State, h.Failures, h.Until, h.LastError, h.LastOK, h.LastFail)
	return err
}

func (d *DB) SourceHealths(ctx context.Context) ([]SourceHealth, error) {
	rows, err := d.QueryContext(ctx, `SELECT source, kind, name, state, failures, until, last_error, last_ok, last_fail, paused FROM source_health`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SourceHealth
	for rows.Next() {
		var h SourceHealth
		if err := rows.Scan(&h.Source, &h.Kind, &h.Name, &h.State, &h.Failures, &h.Until, &h.LastError, &h.LastOK, &h.LastFail, &h.Paused); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (d *DB) SetSourcePaused(ctx context.Context, source, kind, name string, paused bool) error {
	_, err := d.ExecContext(ctx, `INSERT INTO source_health (source, kind, name, paused) VALUES (?,?,?,?)
		ON CONFLICT(source) DO UPDATE SET paused=excluded.paused`, source, kind, name, paused)
	return err
}

// RenameSource carries a source's pause and history over to its new id.
func (d *DB) RenameSource(ctx context.Context, from, to string) error {
	for _, q := range []string{`UPDATE OR REPLACE source_health SET source=? WHERE source=?`,
		`UPDATE OR REPLACE source_usage SET source=? WHERE source=?`} {
		if _, err := d.ExecContext(ctx, q, to, from); err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) DeleteSourceHealth(ctx context.Context, source string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM source_health WHERE source=?`, source)
	return err
}

// SourceUsage counts what one source did on one day for one purpose.
type SourceUsage struct {
	Day     string `json:"day"`
	Source  string `json:"source"`
	Purpose string `json:"purpose"` // play, open, prefetch, background, check
	OK      int64  `json:"ok"`
	Failed  int64  `json:"failed"`
	MS      int64  `json:"ms"` // total over the ok and failed requests
	Bytes   int64  `json:"bytes"`
}

// AddSourceUsage adds counts to their days.
func (d *DB) AddSourceUsage(ctx context.Context, rows []SourceUsage) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, u := range rows {
		if _, err := tx.ExecContext(ctx, `INSERT INTO source_usage (day, source, purpose, ok, failed, ms, bytes) VALUES (?,?,?,?,?,?,?)
			ON CONFLICT(day, source, purpose) DO UPDATE SET ok=ok+excluded.ok, failed=failed+excluded.failed, ms=ms+excluded.ms,
			bytes=bytes+excluded.bytes`, u.Day, u.Source, u.Purpose, u.OK, u.Failed, u.MS, u.Bytes); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SourceUsageSince returns counts from a day (2006-01-02) on, oldest first.
func (d *DB) SourceUsageSince(ctx context.Context, day string) ([]SourceUsage, error) {
	rows, err := d.QueryContext(ctx, `SELECT day, source, purpose, ok, failed, ms, bytes FROM source_usage WHERE day>=?
		ORDER BY day, source, purpose`, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SourceUsage{}
	for rows.Next() {
		var u SourceUsage
		if err := rows.Scan(&u.Day, &u.Source, &u.Purpose, &u.OK, &u.Failed, &u.MS, &u.Bytes); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (d *DB) PruneSourceUsage(ctx context.Context, before string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM source_usage WHERE day<?`, before)
	return err
}

// ---------- quality profiles ----------

// ProfileRow is a stored quality profile; Applies and Spec are JSON.
type ProfileRow struct {
	ID, Name, Applies, Spec string
	Position                int
	CreatedAt               int64
}

func (d *DB) ProfileRows(ctx context.Context) ([]ProfileRow, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, name, position, applies, spec, created_at FROM quality_profiles ORDER BY position, created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProfileRow
	for rows.Next() {
		var p ProfileRow
		if err := rows.Scan(&p.ID, &p.Name, &p.Position, &p.Applies, &p.Spec, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) PutProfileRow(ctx context.Context, p ProfileRow) error {
	_, err := d.ExecContext(ctx, `INSERT INTO quality_profiles (id, name, position, applies, spec, created_at) VALUES (?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, position=excluded.position, applies=excluded.applies, spec=excluded.spec`,
		p.ID, p.Name, p.Position, p.Applies, p.Spec, p.CreatedAt)
	return err
}

func (d *DB) DeleteProfileRow(ctx context.Context, id string) (bool, error) {
	res, err := d.ExecContext(ctx, `DELETE FROM quality_profiles WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ---------- stored streams, across items ----------

// AllStreams lists every stored stream, for matching releases across titles.
func (d *DB) AllStreams(ctx context.Context) ([]*Stream, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+streamCols+` FROM streams`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Stream
	for rows.Next() {
		st, err := scanStream(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// StreamNZBs are the NZB links stored streams play from.
func (d *DB) StreamNZBs(ctx context.Context) ([]string, error) {
	rows, err := d.QueryContext(ctx, `SELECT DISTINCT nzb FROM streams WHERE nzb<>''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
