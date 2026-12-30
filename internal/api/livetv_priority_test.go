package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/livetv"
)

func TestLiveTVPrioritySettings(t *testing.T) {
	o := newPlayHarness(t)
	set := func(want int, live map[string]any) string {
		t.Helper()
		return string(o.want(want, o.admin, "PATCH", "/api/admin/settings", map[string]any{"liveTv": live}))
	}
	given := func() map[string]int { return o.cfg.Snapshot().LiveTV.Priority }
	kid, owner := o.viewer.ID, o.admin.ID

	set(400, map[string]any{"priority": map[string]int{kid: 1}}) // no limit to share out
	set(200, map[string]any{"maxStreams": 3, "priority": map[string]int{kid: 2, owner: 1}})
	set(400, map[string]any{"priority": map[string]int{kid: 2, owner: 2}})
	set(400, map[string]any{"priority": map[string]int{kid: -1}})
	set(400, map[string]any{"maxStreams": 2}) // three are promised
	set(400, map[string]any{"maxStreams": 0})
	if g := given(); g[kid] != 2 || g[owner] != 1 {
		t.Fatalf("a refused change was kept: %v", g)
	}
	set(200, map[string]any{"maxStreams": 2, "priority": map[string]int{kid: 2, owner: 0}})
	if g := given(); len(g) != 1 || g[kid] != 2 {
		t.Fatalf("priority: %v", g)
	}
	o.has(o.admin, "/api/admin/livetv", true, `"priority":{"`+kid+`":2}`, `"name":"Kid"`)

	// Someone who is removed doesn't keep their streams.
	o.want(204, o.admin, "DELETE", "/api/users/"+kid, nil)
	if g := given(); len(g) != 0 {
		t.Fatalf("priority after removing them: %v", g)
	}
	set(200, map[string]any{"priority": map[string]int{owner: 2}})
}

func TestLiveTVPriorityViewerTakesTheConnection(t *testing.T) {
	o := newPlayHarness(t)
	var up *httptest.Server
	up = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "#EXTM3U\n#EXTINF:-1,One\n%s/1.ts\n#EXTINF:-1,Two\n%s/2.ts\n", up.URL, up.URL)
	}))
	t.Cleanup(up.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	o.s.LiveTV.Start(ctx)
	o.want(200, o.admin, "PATCH", "/api/admin/settings", map[string]any{"liveTv": map[string]any{
		"enabled": true, "maxStreams": 1, "priority": map[string]int{o.viewer.ID: 1},
		"sources": []map[string]any{{"name": "P", "kind": "m3u", "enabled": true, "url": up.URL + "/list.m3u"}}}})
	for end := time.Now().Add(10 * time.Second); !o.s.LiveTV.Active(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no channels")
		}
	}
	chans := o.s.LiveTV.Channels()
	var r struct{ URL string }
	if err := json.Unmarshal(o.want(200, o.admin, "POST", "/api/livetv/channels/"+chans[0].ID+"/play", nil), &r); err != nil {
		t.Fatal(err)
	}
	// A profile has its account's priority.
	mia := o.profile(o.viewer, map[string]any{"name": "Mia"})
	o.want(200, mia, "POST", "/api/livetv/channels/"+chans[1].ID+"/play", nil)

	if code, out := o.call(o.admin, "GET", r.URL, nil); code != http.StatusGone || !strings.Contains(string(out), livetv.Bumped) {
		t.Errorf("the stream that was taken answers %d %s", code, out)
	}
	if out := o.want(429, o.admin, "POST", "/api/livetv/channels/"+chans[0].ID+"/play", nil); !strings.Contains(string(out), livetv.Bumped) {
		t.Errorf("playing it again: %s", out)
	}
}
