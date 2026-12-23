package db

import (
	"context"
	"database/sql"
	"errors"
)

// APIKey is a named key for scripts and other programs. Only its hash is
// kept.
type APIKey struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Prefix     string `json:"prefix"`
	Scope      string `json:"scope"`
	CreatedAt  int64  `json:"createdAt"`
	LastUsedAt int64  `json:"lastUsedAt,omitempty"`
	ExpiresAt  int64  `json:"expiresAt,omitempty"`
}

const apiKeyCols = `id, name, prefix, scope, created_at, last_used_at, expires_at`

func scanAPIKey(s interface{ Scan(...any) error }) (*APIKey, error) {
	var k APIKey
	if err := s.Scan(&k.ID, &k.Name, &k.Prefix, &k.Scope, &k.CreatedAt, &k.LastUsedAt, &k.ExpiresAt); err != nil {
		return nil, err
	}
	return &k, nil
}

func (d *DB) CreateAPIKey(ctx context.Context, k *APIKey, hash string) error {
	k.ID, k.CreatedAt = NewID(), Now()
	_, err := d.ExecContext(ctx, `INSERT INTO api_keys (id, name, prefix, hash, scope, created_at, expires_at) VALUES (?,?,?,?,?,?,?)`,
		k.ID, k.Name, k.Prefix, hash, k.Scope, k.CreatedAt, k.ExpiresAt)
	return err
}

func (d *DB) APIKeys(ctx context.Context) ([]*APIKey, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+apiKeyCols+` FROM api_keys ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*APIKey{}
	for rows.Next() {
		k, err := scanAPIKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (d *DB) APIKeyByHash(ctx context.Context, hash string) (*APIKey, error) {
	k, err := scanAPIKey(d.QueryRowContext(ctx, `SELECT `+apiKeyCols+` FROM api_keys WHERE hash=?`, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return k, err
}

// TouchAPIKey notes that a key was used, at most once a minute.
func (d *DB) TouchAPIKey(ctx context.Context, id string) error {
	now := Now()
	_, err := d.ExecContext(ctx, `UPDATE api_keys SET last_used_at=? WHERE id=? AND last_used_at<?`, now, id, now-60)
	return err
}

func (d *DB) DeleteAPIKey(ctx context.Context, id string) error {
	res, err := d.ExecContext(ctx, `DELETE FROM api_keys WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
