package auth

import (
	"context"
	"errors"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// ProfileGoneError: the token is good, but the profile it names was deleted.
// The app should show the account's other profiles, not sign out.
type ProfileGoneError struct {
	ProfileID string
	Account   *db.User
}

func (e *ProfileGoneError) Error() string { return "this profile was deleted" }

// tokenUser is who a token this server signed names.
func tokenUser(ctx context.Context, d *db.DB, c *claims) (*db.User, error) {
	u, err := d.UserByID(ctx, c.Subject)
	if errors.Is(err, db.ErrNotFound) && c.Account != "" {
		if acct, err := d.UserByID(ctx, c.Account); err == nil && !revoked(c, acct) {
			return nil, &ProfileGoneError{ProfileID: c.Subject, Account: acct}
		}
	}
	if err != nil || revoked(c, u) {
		return nil, ErrUnauthorized
	}
	return u, nil
}

// withProfile is what a user may reach, where principal answers for an
// account. An added profile gets its account's libraries, but is never an
// admin: only the server owner's main profile manages the server.
func withProfile(ctx context.Context, d *db.DB, u *db.User, principal func(context.Context, *db.User) (*Principal, error)) (*Principal, error) {
	if !u.IsProfile() {
		return principal(ctx, u)
	}
	acct, err := d.UserByID(ctx, u.AccountID)
	if err != nil {
		return nil, ErrUnauthorized
	}
	p, err := principal(ctx, acct)
	if err != nil {
		return nil, err
	}
	return &Principal{User: u, Role: "user", LibraryIDs: p.LibraryIDs}, nil
}
