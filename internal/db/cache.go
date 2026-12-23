package db

import "context"

// LookupSize is how many lookups are remembered and roughly the room they take.
func (d *DB) LookupSize(ctx context.Context) (rows int, bytes int64, err error) {
	err = d.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(LENGTH(candidates)+LENGTH(title)+LENGTH(winner)+LENGTH(error)),0)
		FROM lookup_history`).Scan(&rows, &bytes)
	return rows, bytes, err
}

// ClearLookups forgets why releases were chosen. Stored streams and pins stay.
func (d *DB) ClearLookups(ctx context.Context) (int64, error) {
	res, err := d.ExecContext(ctx, `DELETE FROM lookup_history`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
