package api

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

func (o *playHarness) nowPlaying() map[string]nowPlaying {
	o.t.Helper()
	var r struct {
		Sessions []nowPlaying `json:"sessions"`
	}
	if err := json.Unmarshal(o.want(200, o.admin, "GET", "/api/admin/activity", nil), &r); err != nil {
		o.t.Fatal(err)
	}
	out := map[string]nowPlaying{}
	for _, n := range r.Sessions {
		out[n.SessionID] = n
	}
	return out
}

func (o *playHarness) progress(u *db.User, it *db.Item, sid string, pos float64, state string) {
	o.t.Helper()
	o.want(204, u, "POST", "/api/items/"+it.ID+"/progress", map[string]any{"position": pos, "duration": 6000, "state": state, "sessionId": sid})
}

// quietAfter shortens how long a silent player stays listed.
func quietAfter(t *testing.T, playing, paused time.Duration) {
	a, b := goneAfter, pausedGoneAfter
	goneAfter, pausedGoneAfter = playing, paused
	t.Cleanup(func() { goneAfter, pausedGoneAfter = a, b })
}

func TestActivityDropsAPlayerThatWentAway(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Night Ferry", "PG")
	r := o.play(o.viewer, it)
	o.progress(o.viewer, it, r.SessionID, 100, "playing")
	if n, ok := o.nowPlaying()[r.SessionID]; !ok || n.State != "playing" || n.Position != 100 {
		t.Fatalf("while playing: %v %+v", ok, n)
	}

	quietAfter(t, 20*time.Millisecond, time.Hour)
	time.Sleep(40 * time.Millisecond)
	if n, ok := o.nowPlaying()[r.SessionID]; ok {
		t.Fatalf("still listed after its player went away: %+v", n)
	}
	// The session is kept, and is listed again once its player is back.
	o.progress(o.viewer, it, r.SessionID, 110, "paused")
	time.Sleep(40 * time.Millisecond)
	if n, ok := o.nowPlaying()[r.SessionID]; !ok || n.State != "paused" {
		t.Fatalf("paused player: %v %+v", ok, n)
	}
	goneAfter, pausedGoneAfter = 20*time.Millisecond, 20*time.Millisecond
	if _, ok := o.nowPlaying()[r.SessionID]; ok {
		t.Fatal("a pause nobody came back to is still listed")
	}
}

func TestActivityDropsAPlayNeverReported(t *testing.T) {
	o := newPlayHarness(t)
	r := o.play(o.viewer, o.movie("Quiet Orbit", "PG"))
	if _, ok := o.nowPlaying()[r.SessionID]; !ok {
		t.Fatal("a play just started isn't listed")
	}
	quietAfter(t, 20*time.Millisecond, time.Hour)
	time.Sleep(40 * time.Millisecond)
	if _, ok := o.nowPlaying()[r.SessionID]; ok {
		t.Fatal("still listed")
	}
}

// A title left open and started again: the reports of the second playback
// don't keep the first one going.
func TestActivityTellsTwoPlaysOfATitleApart(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Salt Road", "PG")
	first := o.play(o.viewer, it)
	o.progress(o.viewer, it, first.SessionID, 50, "playing")
	second := o.play(o.viewer, it)
	quietAfter(t, 60*time.Millisecond, time.Hour)
	time.Sleep(90 * time.Millisecond)
	o.progress(o.viewer, it, second.SessionID, 200, "playing")
	now := o.nowPlaying()
	if _, ok := now[first.SessionID]; ok {
		t.Fatalf("the first is kept alive by the second: %+v", now[first.SessionID])
	}
	if n, ok := now[second.SessionID]; !ok || n.Position != 200 || n.State != "playing" {
		t.Fatalf("the second: %v %+v", ok, n)
	}
}

// Older players don't name their session, and don't report while paused.
func TestActivityFollowsPlayersThatDontNameTheirSession(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Low Tide", "PG")
	r := o.play(o.viewer, it)
	o.progress(o.viewer, it, "", 70, "")
	quietAfter(t, 20*time.Millisecond, time.Hour)
	time.Sleep(40 * time.Millisecond)
	if n, ok := o.nowPlaying()[r.SessionID]; !ok || n.Position != 70 {
		t.Fatalf("%v %+v", ok, n)
	}
}
