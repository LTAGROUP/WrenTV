package auth

import (
	"context"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// PrincipalOf is what a user may reach right now, without a token of theirs:
// for work carried on for them, such as a playback picked up after a restart.
func (d *Devices) PrincipalOf(ctx context.Context, u *db.User) (*Principal, error) {
	if d.supa != nil && u.ExternalID != "" {
		return d.supa.principal(ctx, u)
	}
	if d.local == nil || u.PasswordHash == "" {
		return nil, ErrForbidden
	}
	return d.local.principal(ctx, u)
}
