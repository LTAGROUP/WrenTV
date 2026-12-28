package auth

import (
	"context"
	"fmt"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// PrincipalOf is what a user may reach right now, without a token of theirs:
// for work carried on for them, such as a playback picked up after a restart.
func (d *Devices) PrincipalOf(ctx context.Context, u *db.User) (*Principal, error) {
	return withProfile(ctx, d.db, u, func(ctx context.Context, acct *db.User) (*Principal, error) {
		if d.supa != nil && acct.ExternalID != "" {
			return d.supa.principal(ctx, acct)
		}
		if d.local == nil || acct.PasswordHash == "" {
			return nil, errNoSignIn
		}
		return d.local.principal(ctx, acct)
	})
}

// errNoSignIn: nobody can sign in as this user (any more).
var errNoSignIn = fmt.Errorf("%w: the account has no sign-in", ErrForbidden)
