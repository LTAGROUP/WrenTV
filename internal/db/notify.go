package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// NotificationChannel is somewhere to send alerts. Config holds secrets, so
// it never goes to a client as it is.
type NotificationChannel struct {
	ID        string
	Name      string
	Kind      string
	Config    map[string]string
	Events    []string
	Enabled   bool
	CreatedAt int64
}

// NotificationEntry is one attempt to send an alert.
type NotificationEntry struct {
	ID        int64  `json:"id"`
	ChannelID string `json:"channelId"`
	Channel   string `json:"channel"`
	At        int64  `json:"at"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
}

func scanChannel(s interface{ Scan(...any) error }) (*NotificationChannel, error) {
	var c NotificationChannel
	var cfg, events string
	if err := s.Scan(&c.ID, &c.Name, &c.Kind, &cfg, &events, &c.Enabled, &c.CreatedAt); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(cfg), &c.Config)
	_ = json.Unmarshal([]byte(events), &c.Events)
	if c.Config == nil {
		c.Config = map[string]string{}
	}
	if c.Events == nil {
		c.Events = []string{}
	}
	return &c, nil
}

const channelCols = `id, name, kind, config, events, enabled, created_at`

func (d *DB) NotificationChannels(ctx context.Context) ([]*NotificationChannel, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+channelCols+` FROM notification_channels ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*NotificationChannel{}
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *DB) NotificationChannel(ctx context.Context, id string) (*NotificationChannel, error) {
	c, err := scanChannel(d.QueryRowContext(ctx, `SELECT `+channelCols+` FROM notification_channels WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// SaveNotificationChannel inserts a channel without an id, else replaces it.
func (d *DB) SaveNotificationChannel(ctx context.Context, c *NotificationChannel) error {
	if c.ID == "" {
		c.ID, c.CreatedAt = NewID(), Now()
	}
	cfg, _ := json.Marshal(c.Config)
	events, _ := json.Marshal(c.Events)
	_, err := d.ExecContext(ctx, `INSERT INTO notification_channels (`+channelCols+`) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, config=excluded.config, events=excluded.events, enabled=excluded.enabled`,
		c.ID, c.Name, c.Kind, string(cfg), string(events), c.Enabled, c.CreatedAt)
	return err
}

func (d *DB) DeleteNotificationChannel(ctx context.Context, id string) error {
	res, err := d.ExecContext(ctx, `DELETE FROM notification_channels WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// LogNotification records a send and keeps the log to its latest 2000.
func (d *DB) LogNotification(ctx context.Context, e NotificationEntry) error {
	if _, err := d.ExecContext(ctx, `INSERT INTO notification_log (channel_id, at, kind, title, ok, error) VALUES (?,?,?,?,?,?)`,
		e.ChannelID, e.At, e.Kind, e.Title, e.OK, e.Error); err != nil {
		return err
	}
	_, err := d.ExecContext(ctx, `DELETE FROM notification_log WHERE id <= (SELECT MAX(id) FROM notification_log) - 2000`)
	return err
}

// NotificationLog lists sends, the latest first.
func (d *DB) NotificationLog(ctx context.Context, channelID string, limit int) ([]NotificationEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := d.QueryContext(ctx, `SELECT l.id, l.channel_id, c.name, l.at, l.kind, l.title, l.ok, l.error
		FROM notification_log l JOIN notification_channels c ON c.id=l.channel_id
		WHERE (?='' OR l.channel_id=?) ORDER BY l.id DESC LIMIT ?`, channelID, channelID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NotificationEntry{}
	for rows.Next() {
		var e NotificationEntry
		if err := rows.Scan(&e.ID, &e.ChannelID, &e.Channel, &e.At, &e.Kind, &e.Title, &e.OK, &e.Error); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
