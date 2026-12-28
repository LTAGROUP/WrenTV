package auth

import (
	"context"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// PrincipalOf is what another account may do here, for admin views that
// show the server as that account sees it. It doesn't sign anyone in.
func (s *Supabase) PrincipalOf(ctx context.Context, u *db.User) (*Principal, error) {
	return withProfile(ctx, s.db, u, s.principal)
}
