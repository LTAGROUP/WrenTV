package tracking

import (
	"context"
	"strings"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// One Simkl account can't feed two profiles of an account, but a different
// account on the server may use it.
func TestOneSimklAccountPerProfile(t *testing.T) {
	s, _, d, u, _ := setup(t)
	ctx := context.Background()
	link := func(id string) {
		t.Helper()
		if _, err := s.LinkSimkl(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	link(u.ID)
	waitFor(t, func() bool { a, _ := d.GetSimkl(ctx, u.ID); return a != nil && a.ImportStatus == "done" })
	mia := &db.User{ProfileFields: db.ProfileFields{AccountID: u.ID, ProfileName: "Mia"}}
	if err := d.CreateProfile(ctx, mia); err != nil {
		t.Fatal(err)
	}
	link(mia.ID)
	var st SimklStatus
	waitFor(t, func() bool { st, _ = s.SimklStatus(ctx, mia.ID); return st.Pending != nil && st.Pending.Error != "" })
	if st.Linked || !strings.Contains(st.Pending.Error, "already linked to Alex") {
		t.Fatalf("status: %+v %+v", st, st.Pending)
	}
	other := &db.User{Username: "b", DisplayName: "Bo"}
	if err := d.CreateUser(ctx, other); err != nil {
		t.Fatal(err)
	}
	link(other.ID)
	waitFor(t, func() bool { a, _ := d.GetSimkl(ctx, other.ID); return a != nil && a.ImportStatus == "done" })
}
