package db

import (
	"context"
	"database/sql"
	"errors"
)

// SchemaVersion is the newest schema this build understands, so a backup
// from a newer server is refused instead of half read.
func SchemaVersion() int { return len(migrations) }

// MaintenanceRun is the last time an upkeep task ran.
type MaintenanceRun struct {
	Task      string
	StartedAt int64
	EndedAt   int64
	OK        bool
	Message   string
}

// MaintenanceRuns is the last run of every task that has run.
func (d *DB) MaintenanceRuns(ctx context.Context) (map[string]MaintenanceRun, error) {
	rows, err := d.QueryContext(ctx, `SELECT task, started_at, ended_at, ok, message FROM maintenance_runs`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]MaintenanceRun{}
	for rows.Next() {
		var r MaintenanceRun
		if err := rows.Scan(&r.Task, &r.StartedAt, &r.EndedAt, &r.OK, &r.Message); err != nil {
			return nil, err
		}
		out[r.Task] = r
	}
	return out, rows.Err()
}

func (d *DB) SaveMaintenanceRun(ctx context.Context, r MaintenanceRun) error {
	_, err := d.ExecContext(ctx, `INSERT INTO maintenance_runs (task, started_at, ended_at, ok, message) VALUES (?,?,?,?,?)
		ON CONFLICT(task) DO UPDATE SET started_at=excluded.started_at, ended_at=excluded.ended_at, ok=excluded.ok, message=excluded.message`,
		r.Task, r.StartedAt, r.EndedAt, r.OK, r.Message)
	return err
}

// Optimize refreshes the query planner's figures and folds the write-ahead
// log back into the database, so it doesn't grow without end.
func (d *DB) Optimize(ctx context.Context) error {
	if _, err := d.ExecContext(ctx, `PRAGMA optimize`); err != nil {
		return err
	}
	_, err := d.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// QuickCheck looks for damage in the database file.
func (d *DB) QuickCheck(ctx context.Context) error {
	var result string
	if err := d.QueryRowContext(ctx, `PRAGMA quick_check(1)`).Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New("the database is damaged: " + result)
	}
	return nil
}

// ProblemByID is one problem, for its detail page.
func (d *DB) ProblemByID(ctx context.Context, id string) (*Problem, error) {
	var p Problem
	var detail string
	err := d.QueryRowContext(ctx, `SELECT p.id, p.kind, p.key, p.area, p.level, p.message, p.fix, p.link, p.detail, p.first_seen, p.last_seen, p.count, p.status,
		(SELECT COUNT(DISTINCT e.user_id) FROM server_events e WHERE e.kind=p.kind AND e.key=p.key AND e.user_id<>'' AND e.at>=p.first_seen)
		FROM problems p WHERE p.id=?`, id).
		Scan(&p.ID, &p.Kind, &p.Key, &p.Area, &p.Level, &p.Message, &p.Fix, &p.Link, &detail, &p.FirstSeen, &p.LastSeen, &p.Count, &p.Status, &p.Users)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.Detail = jsonMap(detail)
	return &p, nil
}

// SourceHealthSummary counts the saved sources by state and names those
// that aren't well.
func (d *DB) SourceHealthSummary(ctx context.Context) (total int, bad []string, err error) {
	rows, err := d.QueryContext(ctx, `SELECT source, name, state FROM source_health ORDER BY source`)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var source, name, state string
		if err := rows.Scan(&source, &name, &state); err != nil {
			return 0, nil, err
		}
		total++
		if state != "ok" && state != "off" && state != "" {
			if name == "" {
				name = source
			}
			bad = append(bad, name)
		}
	}
	return total, bad, rows.Err()
}

// PlayedTitles and AccountNames are what a support download removes.
func (d *DB) PlayedTitles(ctx context.Context) ([]string, error) {
	return d.strings(ctx, `SELECT title FROM items WHERE kind IN ('movie','show') AND length(title)>2
		UNION SELECT title FROM play_attempts WHERE length(title)>2 LIMIT 100000`)
}

// AccountNames is every name an account goes by.
func (d *DB) AccountNames(ctx context.Context) ([]string, error) {
	return d.strings(ctx, `SELECT username FROM users WHERE length(username)>1
		UNION SELECT display_name FROM users WHERE length(display_name)>1
		UNION SELECT profile_name FROM users WHERE length(profile_name)>1
		UNION SELECT email FROM users WHERE length(email)>1`)
}

func (d *DB) strings(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := d.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s sql.NullString
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		if s.String != "" {
			out = append(out, s.String)
		}
	}
	return out, rows.Err()
}
