package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

// ---------- events and problems ----------

// ServerEvent is one thing that happened on the server.
type ServerEvent struct {
	ID    int64  `json:"id"`
	At    int64  `json:"at"`
	Level string `json:"level"` // info, warn, error
	Area  string `json:"area"`
	Kind  string `json:"kind"`
	// Key groups repeats of one problem (a source's id, a release's key).
	Key     string `json:"key,omitempty"`
	Message string `json:"message"`
	// Fix is what the owner can do about it, and Link the console page to do it on.
	Fix       string         `json:"fix,omitempty"`
	Link      string         `json:"link,omitempty"`
	Detail    map[string]any `json:"detail,omitempty"`
	UserID    string         `json:"userId,omitempty"`
	ItemID    string         `json:"itemId,omitempty"`
	SessionID string         `json:"sessionId,omitempty"`
	// Resolves closes the open problem with this kind and the event's key.
	Resolves string `json:"-"`
	// IfOpen drops the event when there was no such problem to close.
	IfOpen bool `json:"-"`
}

// Problem is a warning or error that happened once or more, until it's
// resolved.
type Problem struct {
	ID        string         `json:"id"`
	Kind      string         `json:"kind"`
	Key       string         `json:"key"`
	Area      string         `json:"area"`
	Level     string         `json:"level"`
	Message   string         `json:"message"`
	Fix       string         `json:"fix,omitempty"`
	Link      string         `json:"link,omitempty"`
	Detail    map[string]any `json:"detail,omitempty"`
	FirstSeen int64          `json:"firstSeen"`
	LastSeen  int64          `json:"lastSeen"`
	Count     int            `json:"count"`
	Users     int            `json:"users"`
	Status    string         `json:"status"` // open, resolved, muted
}

func jsonText(v map[string]any) string {
	if len(v) == 0 {
		return ""
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func jsonMap(s string) map[string]any {
	if s == "" {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(s), &m)
	return m
}

// AddEvents stores events and folds warnings and errors into problems. A
// muted problem stays muted; a resolved one that happens again reopens.
func (d *DB) AddEvents(ctx context.Context, evs []ServerEvent) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, e := range evs {
		detail := jsonText(e.Detail)
		if e.Resolves != "" {
			closed, err := tx.ExecContext(ctx, `UPDATE problems SET status='resolved', resolved_at=? WHERE kind=? AND key=? AND status='open'`,
				e.At, e.Resolves, e.Key)
			if err != nil {
				return err
			}
			if n, _ := closed.RowsAffected(); n == 0 && e.IfOpen {
				continue
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO server_events (at, level, area, kind, key, message, detail, user_id, item_id, session_id)
			VALUES (?,?,?,?,?,?,?,?,?,?)`, e.At, e.Level, e.Area, e.Kind, e.Key, e.Message, detail, e.UserID, e.ItemID, e.SessionID); err != nil {
			return err
		}
		if e.Level != "warn" && e.Level != "error" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO problems (id, kind, key, area, level, message, fix, link, detail, first_seen, last_seen, count, status)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,1,'open')
			ON CONFLICT(kind, key) DO UPDATE SET level=excluded.level, message=excluded.message, fix=excluded.fix, link=excluded.link,
				detail=excluded.detail, last_seen=excluded.last_seen,
				count=CASE WHEN problems.status='resolved' THEN 1 ELSE problems.count+1 END,
				first_seen=CASE WHEN problems.status='resolved' THEN excluded.first_seen ELSE problems.first_seen END,
				status=CASE WHEN problems.status='muted' THEN 'muted' ELSE 'open' END`,
			NewID(), e.Kind, e.Key, e.Area, e.Level, e.Message, e.Fix, e.Link, detail, e.At, e.At); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// EventQuery filters Events; zero fields don't.
type EventQuery struct {
	Area, Kind, Level, SessionID, ItemID, Key string
	Since, Before                             int64 // Before is an event id, for paging
	Limit                                     int
	OldestFirst                               bool
}

func (d *DB) Events(ctx context.Context, q EventQuery) ([]ServerEvent, error) {
	where, args := []string{"1=1"}, []any{}
	add := func(col, v string) {
		if v != "" {
			where, args = append(where, col+"=?"), append(args, v)
		}
	}
	add("area", q.Area)
	add("kind", q.Kind)
	add("level", q.Level)
	add("session_id", q.SessionID)
	add("item_id", q.ItemID)
	add("key", q.Key)
	if q.Since > 0 {
		where, args = append(where, "at>=?"), append(args, q.Since)
	}
	if q.Before > 0 {
		where, args = append(where, "id<?"), append(args, q.Before)
	}
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 200
	}
	order := "DESC"
	if q.OldestFirst {
		order = "ASC"
	}
	rows, err := d.QueryContext(ctx, `SELECT id, at, level, area, kind, key, message, detail, user_id, item_id, session_id
		FROM server_events WHERE `+strings.Join(where, " AND ")+` ORDER BY id `+order+` LIMIT ?`, append(args, q.Limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ServerEvent{}
	for rows.Next() {
		var e ServerEvent
		var detail string
		if err := rows.Scan(&e.ID, &e.At, &e.Level, &e.Area, &e.Kind, &e.Key, &e.Message, &detail, &e.UserID, &e.ItemID, &e.SessionID); err != nil {
			return nil, err
		}
		e.Detail = jsonMap(detail)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Problems lists problems with a status ("" for all), the latest first.
func (d *DB) Problems(ctx context.Context, status string) ([]Problem, error) {
	rows, err := d.QueryContext(ctx, `SELECT p.id, p.kind, p.key, p.area, p.level, p.message, p.fix, p.link, p.detail, p.first_seen, p.last_seen, p.count, p.status,
		(SELECT COUNT(DISTINCT e.user_id) FROM server_events e WHERE e.kind=p.kind AND e.key=p.key AND e.user_id<>'' AND e.at>=p.first_seen)
		FROM problems p WHERE (?='' OR p.status=?) ORDER BY p.status='open' DESC, p.last_seen DESC LIMIT 500`, status, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Problem{}
	for rows.Next() {
		var p Problem
		var detail string
		if err := rows.Scan(&p.ID, &p.Kind, &p.Key, &p.Area, &p.Level, &p.Message, &p.Fix, &p.Link, &detail, &p.FirstSeen, &p.LastSeen, &p.Count, &p.Status, &p.Users); err != nil {
			return nil, err
		}
		p.Detail = jsonMap(detail)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) OpenProblemCount(ctx context.Context) (n int, err error) {
	err = d.QueryRowContext(ctx, `SELECT COUNT(*) FROM problems WHERE status='open'`).Scan(&n)
	return n, err
}

// SetProblemStatus is the owner resolving, reopening or muting a problem.
func (d *DB) SetProblemStatus(ctx context.Context, id, status string) error {
	res, err := d.ExecContext(ctx, `UPDATE problems SET status=?, resolved_at=CASE WHEN ?='resolved' THEN ? ELSE 0 END WHERE id=?`, status, status, Now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ---------- play attempts ----------

// PlayAttempt is one try at playing a title, whether or not it worked.
// Outcomes: "starting", "playing", "finished" (watched through), "stopped"
// (the viewer left), "failed", "gave_up" (left before the picture came),
// "switched" (another attempt took over).
type PlayAttempt struct {
	ID             string           `json:"id"`
	SessionID      string           `json:"sessionId,omitempty"`
	UserID         string           `json:"userId"`
	ItemID         string           `json:"itemId"`
	Kind           string           `json:"kind"`
	Title          string           `json:"title"`
	FileID         string           `json:"fileId,omitempty"`
	StreamID       string           `json:"streamId,omitempty"`
	Release        string           `json:"release,omitempty"`
	Client         string           `json:"client"`
	Device         string           `json:"device,omitempty"`
	IP             string           `json:"ip,omitempty"`
	Method         string           `json:"method,omitempty"`
	Height         int              `json:"height,omitempty"`
	Reasons        string           `json:"reasons,omitempty"`
	SourceKind     string           `json:"sourceKind,omitempty"`
	SourceProvider string           `json:"sourceProvider,omitempty"`
	SourceAddon    string           `json:"sourceAddon,omitempty"`
	StartedAt      int64            `json:"startedAt"`
	ReadyMs        int64            `json:"readyMs"`      // play pressed to session ready
	FirstFrameMs   int64            `json:"firstFrameMs"` // play pressed to picture, as the player says
	EndedAt        int64            `json:"endedAt,omitempty"`
	Outcome        string           `json:"outcome"`
	Error          string           `json:"error,omitempty"`
	ErrorClass     string           `json:"errorClass,omitempty"`
	Timings        map[string]int64 `json:"timings,omitempty"` // ms per step
	Stalls         int              `json:"stalls"`
	StallMs        int64            `json:"stallMs"`
	Bytes          int64            `json:"bytes"`
	PrevID         string           `json:"prevId,omitempty"` // the attempt this one took over from
}

const attemptCols = `id, session_id, user_id, item_id, kind, title, file_id, stream_id, release, client, device, ip, method, height, reasons,
	source_kind, source_provider, source_addon, started_at, ready_ms, first_frame_ms, ended_at, outcome, error, error_class, timings, stalls, stall_ms, bytes, prev_id`

func scanAttempt(s interface{ Scan(...any) error }) (*PlayAttempt, error) {
	var a PlayAttempt
	var timings string
	if err := s.Scan(&a.ID, &a.SessionID, &a.UserID, &a.ItemID, &a.Kind, &a.Title, &a.FileID, &a.StreamID, &a.Release, &a.Client, &a.Device, &a.IP,
		&a.Method, &a.Height, &a.Reasons, &a.SourceKind, &a.SourceProvider, &a.SourceAddon, &a.StartedAt, &a.ReadyMs, &a.FirstFrameMs, &a.EndedAt,
		&a.Outcome, &a.Error, &a.ErrorClass, &timings, &a.Stalls, &a.StallMs, &a.Bytes, &a.PrevID); err != nil {
		return nil, err
	}
	if timings != "" {
		_ = json.Unmarshal([]byte(timings), &a.Timings)
	}
	return &a, nil
}

// SaveAttempt inserts an attempt, or replaces the one with its id.
func (d *DB) SaveAttempt(ctx context.Context, a *PlayAttempt) error {
	timings := ""
	if len(a.Timings) > 0 {
		b, _ := json.Marshal(a.Timings)
		timings = string(b)
	}
	_, err := d.ExecContext(ctx, `INSERT INTO play_attempts (`+attemptCols+`) VALUES (?`+strings.Repeat(",?", 29)+`)
		ON CONFLICT(id) DO UPDATE SET session_id=excluded.session_id, file_id=excluded.file_id, stream_id=excluded.stream_id, release=excluded.release,
			method=excluded.method, height=excluded.height, reasons=excluded.reasons, source_kind=excluded.source_kind,
			source_provider=excluded.source_provider, source_addon=excluded.source_addon, ready_ms=excluded.ready_ms,
			first_frame_ms=excluded.first_frame_ms, ended_at=excluded.ended_at, outcome=excluded.outcome, error=excluded.error,
			error_class=excluded.error_class, timings=excluded.timings, stalls=excluded.stalls, stall_ms=excluded.stall_ms,
			bytes=excluded.bytes, prev_id=excluded.prev_id`,
		a.ID, a.SessionID, a.UserID, a.ItemID, a.Kind, a.Title, a.FileID, a.StreamID, a.Release, a.Client, a.Device, a.IP, a.Method, a.Height, a.Reasons,
		a.SourceKind, a.SourceProvider, a.SourceAddon, a.StartedAt, a.ReadyMs, a.FirstFrameMs, a.EndedAt, a.Outcome, a.Error, a.ErrorClass, timings,
		a.Stalls, a.StallMs, a.Bytes, a.PrevID)
	return err
}

func (d *DB) Attempt(ctx context.Context, id string) (*PlayAttempt, error) {
	return scanAttempt(d.QueryRowContext(ctx, `SELECT `+attemptCols+` FROM play_attempts WHERE id=?`, id))
}

// AttemptQuery filters Attempts; zero fields don't.
type AttemptQuery struct {
	UserID, ItemID, Outcome, Method, SessionID, Search string
	Since                                              int64
	Limit, Offset                                      int
}

// Attempts lists attempts, the latest first, and how many match in all.
func (d *DB) Attempts(ctx context.Context, q AttemptQuery) ([]*PlayAttempt, int, error) {
	where, args := []string{"started_at>=?"}, []any{q.Since}
	add := func(col, v string) {
		if v != "" {
			where, args = append(where, col+"=?"), append(args, v)
		}
	}
	add("user_id", q.UserID)
	add("item_id", q.ItemID)
	add("outcome", q.Outcome)
	add("method", q.Method)
	add("session_id", q.SessionID)
	if q.Search != "" {
		where, args = append(where, "(instr(lower(title), lower(?))>0 OR instr(lower(release), lower(?))>0)"), append(args, q.Search, q.Search)
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := d.QueryRowContext(ctx, `SELECT COUNT(*) FROM play_attempts WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 50
	}
	rows, err := d.QueryContext(ctx, `SELECT `+attemptCols+` FROM play_attempts WHERE `+cond+` ORDER BY started_at DESC, id LIMIT ? OFFSET ?`,
		append(args, q.Limit, q.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []*PlayAttempt{}
	for rows.Next() {
		a, err := scanAttempt(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}

// CloseOpenAttempts ends attempts a stopped server left open, and returns
// how many were playing.
func (d *DB) CloseOpenAttempts(ctx context.Context, why string) (int, error) {
	res, err := d.ExecContext(ctx, `UPDATE play_attempts SET outcome='failed', error=?, error_class='restart', ended_at=? WHERE outcome IN ('starting','playing')`, why, Now())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// ---------- audit log ----------

// AuditEntry is one change somebody made to the server.
type AuditEntry struct {
	ID       int64          `json:"id"`
	At       int64          `json:"at"`
	UserID   string         `json:"userId"`
	UserName string         `json:"userName"`
	Action   string         `json:"action"`
	Target   string         `json:"target,omitempty"`
	Detail   map[string]any `json:"detail,omitempty"`
	IP       string         `json:"ip,omitempty"`
}

func (d *DB) AddAudit(ctx context.Context, e AuditEntry) error {
	if e.At == 0 {
		e.At = Now()
	}
	_, err := d.ExecContext(ctx, `INSERT INTO audit_log (at, user_id, user_name, action, target, detail, ip) VALUES (?,?,?,?,?,?,?)`,
		e.At, e.UserID, e.UserName, e.Action, e.Target, jsonText(e.Detail), e.IP)
	return err
}

// Audit lists changes before an entry id (0 for the latest).
func (d *DB) Audit(ctx context.Context, search string, before int64, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := d.QueryContext(ctx, `SELECT id, at, user_id, user_name, action, target, detail, ip FROM audit_log
		WHERE (?=0 OR id<?) AND (?='' OR instr(lower(action||' '||target||' '||user_name), lower(?))>0) ORDER BY id DESC LIMIT ?`,
		before, before, search, search, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var detail string
		if err := rows.Scan(&e.ID, &e.At, &e.UserID, &e.UserName, &e.Action, &e.Target, &detail, &e.IP); err != nil {
			return nil, err
		}
		e.Detail = jsonMap(detail)
		out = append(out, e)
	}
	return out, rows.Err()
}

// PruneOps drops events and attempts older than days, resolved problems as
// old, and audit entries over a year, a thousand rows at a time so playback
// never waits on one long delete.
func (d *DB) PruneOps(ctx context.Context, days int) error {
	cut := Now() - int64(days)*86400
	for _, q := range []struct {
		sql string
		arg int64
	}{
		{`DELETE FROM server_events WHERE id IN (SELECT id FROM server_events WHERE at<? LIMIT 1000)`, cut},
		{`DELETE FROM play_attempts WHERE id IN (SELECT id FROM play_attempts WHERE started_at<? LIMIT 1000)`, cut},
		{`DELETE FROM problems WHERE id IN (SELECT id FROM problems WHERE status='resolved' AND last_seen<? LIMIT 1000)`, cut},
		{`DELETE FROM audit_log WHERE id IN (SELECT id FROM audit_log WHERE at<? LIMIT 1000)`, Now() - 365*86400},
	} {
		for {
			res, err := d.ExecContext(ctx, q.sql, q.arg)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n < 1000 {
				break
			}
		}
	}
	return nil
}
