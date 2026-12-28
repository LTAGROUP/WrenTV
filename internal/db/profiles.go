package db

import (
	"context"
	"database/sql"
)

// Profiles let several people share one account. Each is a row in users that
// belongs to the account's own row (account_id), so everything kept per user
// (history, watchlist, Simkl, layouts…) is kept per profile without knowing
// about them. The account's row is its main profile, which is why accounts
// made before profiles existed needed no change.
//
// A profile's row holds no sign-in, role, library access or limits: those are
// the account's. userCols reads the limits and "signed out since" time from
// the account, so nobody can forget to.

// profilesSQL is the migration. Accounts that already exist count as set up:
// only new ones are asked for a name and avatar.
const profilesSQL = `ALTER TABLE users ADD COLUMN account_id TEXT REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE users ADD COLUMN profile_name TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN avatar TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN color TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN is_kids INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN kids_rating TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN pin_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN profile_ready INTEGER NOT NULL DEFAULT 0;
UPDATE users SET profile_ready=1;
CREATE INDEX users_account ON users(account_id) WHERE account_id IS NOT NULL;
-- Who a linked tracker account is, as the tracker numbers them: display names
-- aren't unique, and one account must not feed two profiles.
ALTER TABLE simkl_accounts ADD COLUMN account_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE trakt_accounts ADD COLUMN account_ref TEXT NOT NULL DEFAULT '';`

// ProfileFields is the part of a User that is about its profile.
type ProfileFields struct {
	// AccountID is the account a profile belongs to; empty on the account's
	// own row, which is the main profile.
	AccountID string `json:"-"`
	// AccountName is that account's name; empty on the account's own row.
	AccountName string `json:"-"`
	// ProfileName is what the person calls their profile. It's apart from
	// DisplayName because every sign-in sets that to the account's name.
	ProfileName string `json:"-"`
	Avatar      string `json:"-"` // a name such as "oogle"; the apps draw it
	Color       string `json:"-"` // "#rrggbb", or empty for the avatar's own
	Kids        bool   `json:"-"`
	KidsRating  string `json:"-"` // the highest certificate a kids' profile sees
	PINHash     string `json:"-"`
	// ProfileReady: the main profile has been set up, or its setup skipped.
	ProfileReady bool `json:"-"`
}

// IsProfile reports whether this is one of an account's added profiles, not
// the account itself.
func (u *User) IsProfile() bool { return u.AccountID != "" }

// AccountKey is the ID of the account this user is part of: what limits
// shared by everyone on an account are counted under.
func (u *User) AccountKey() string {
	if u.AccountID != "" {
		return u.AccountID
	}
	return u.ID
}

// ProfileTitle is the name shown on the profile itself.
func (u *User) ProfileTitle() string {
	for _, n := range []string{u.ProfileName, u.DisplayName, u.Username} {
		if n != "" {
			return n
		}
	}
	return "Main"
}

// Label is the name an admin sees: an added profile says whose it is.
func (u *User) Label() string {
	n := u.DisplayName
	for _, v := range []string{u.Username, u.Email, u.ID} {
		if n == "" {
			n = v
		}
	}
	if u.AccountName != "" {
		n += " (" + u.AccountName + ")"
	}
	return n
}

// Profiles lists an account's profiles, the main one first.
func (d *DB) Profiles(ctx context.Context, accountID string) ([]*User, error) {
	return d.users(ctx, `WHERE id=? OR account_id=? ORDER BY account_id IS NOT NULL, created_at, rowid`, accountID, accountID)
}

// ListPeople is everyone who watches: every account and every added profile,
// each account's together.
func (d *DB) ListPeople(ctx context.Context) ([]*User, error) {
	return d.users(ctx, `ORDER BY COALESCE((SELECT a.created_at FROM users a WHERE a.id=users.account_id), created_at),
		COALESCE(account_id, id), account_id IS NOT NULL, created_at, rowid`)
}

// AccountOf is the account a user is part of: their own ID unless they're an
// added profile.
func (d *DB) AccountOf(ctx context.Context, userID string) string {
	var id string
	if err := d.QueryRowContext(ctx, `SELECT COALESCE(account_id, id) FROM users WHERE id=?`, userID).Scan(&id); err != nil {
		return userID
	}
	return id
}

// AccountUserIDs is every user ID on an account: its own and its profiles'.
func (d *DB) AccountUserIDs(ctx context.Context, accountID string) ([]string, error) {
	return d.strings(ctx, `SELECT id FROM users WHERE id=? OR account_id=?`, accountID, accountID)
}

// CreateProfile adds a profile to an account.
func (d *DB) CreateProfile(ctx context.Context, u *User) error {
	if u.ID == "" {
		u.ID = NewID()
	}
	u.CreatedAt, u.DisplayName, u.ProfileReady = Now(), u.ProfileName, true
	// Only onto an account, never onto another profile.
	res, err := d.ExecContext(ctx, `INSERT INTO users (id, account_id, display_name, profile_name, avatar, color, is_kids, kids_rating, pin_hash,
		profile_ready, created_at) SELECT ?, a.id, ?, ?, ?, ?, ?, ?, ?, 1, ? FROM users a WHERE a.id=? AND a.account_id IS NULL`,
		u.ID, u.DisplayName, u.ProfileName, u.Avatar, u.Color, u.Kids, u.KidsRating, u.PINHash, u.CreatedAt, u.AccountID)
	return changedOne(res, err)
}

// SaveProfile writes a profile's own fields. An added profile's name is also
// its display name; the main one keeps the account's.
func (d *DB) SaveProfile(ctx context.Context, u *User) error {
	res, err := d.ExecContext(ctx, `UPDATE users SET profile_name=?, avatar=?, color=?, is_kids=?, kids_rating=?, pin_hash=?, profile_ready=1,
		display_name=CASE WHEN account_id IS NULL THEN display_name ELSE ? END WHERE id=?`,
		u.ProfileName, u.Avatar, u.Color, u.Kids, u.KidsRating, u.PINHash, u.ProfileName, u.ID)
	if err = changedOne(res, err); err == nil {
		u.ProfileReady = true
		if u.IsProfile() {
			u.DisplayName = u.ProfileName
		}
	}
	return err
}

func changedOne(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return ErrNotFound
	}
	return nil
}

// TrackerElsewhere is the name of another profile on the user's account that
// is linked to the same Simkl or Trakt account, or "". Links made before
// account_ref was kept are told apart by username.
func (d *DB) TrackerElsewhere(ctx context.Context, tracker, userID, ref, username string) (string, error) {
	rows, err := d.QueryContext(ctx, `SELECT COALESCE(NULLIF(u.profile_name,''), NULLIF(u.display_name,''), u.username, ''), t.account_ref, t.username
		FROM `+trackerTable(tracker)+` t JOIN users u ON u.id=t.user_id
		WHERE t.user_id<>? AND COALESCE(u.account_id, u.id)=?`, userID, d.AccountOf(ctx, userID))
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var name, r, n string
		if err := rows.Scan(&name, &r, &n); err != nil {
			return "", err
		}
		same := r == ref
		if r == "" || ref == "" {
			same = n != "" && n == username
		}
		if same {
			if name == "" {
				name = "another profile"
			}
			return name, nil
		}
	}
	return "", rows.Err()
}
