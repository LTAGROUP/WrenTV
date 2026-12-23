package db

import "context"

// HasPrefs says whether a viewer has ever saved preferences of their own.
// GetPrefs fills in defaults either way, so it can't tell.
func (d *DB) HasPrefs(ctx context.Context, userID string) bool {
	var n int
	err := d.QueryRowContext(ctx, `SELECT 1 FROM user_prefs WHERE user_id=?`, userID).Scan(&n)
	return err == nil
}
