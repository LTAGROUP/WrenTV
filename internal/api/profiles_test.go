package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// profile adds a profile to an account and opens it.
func (o *playHarness) profile(acct *db.User, body map[string]any) *db.User {
	o.t.Helper()
	var v profileView
	if err := json.Unmarshal(o.want(201, acct, "POST", "/api/me/profiles", body), &v); err != nil {
		o.t.Fatal(err)
	}
	u, err := o.d.UserByID(context.Background(), v.ID)
	if err != nil {
		o.t.Fatal(err)
	}
	o.open(acct, u, body["pin"])
	return u
}

// open switches from one profile to another, keeping the token it gets.
func (o *playHarness) open(from, to *db.User, pin any) {
	o.t.Helper()
	var r struct {
		Token   string      `json:"token"`
		Profile profileView `json:"profile"`
	}
	out := o.want(200, from, "POST", "/api/me/profiles/"+to.ID+"/open", map[string]any{"pin": pin})
	if err := json.Unmarshal(out, &r); err != nil || r.Profile.ID != to.ID {
		o.t.Fatalf("open: %s", out)
	}
	o.tokens[to.ID] = r.Token
}

func (o *playHarness) profiles(u *db.User) profileList {
	o.t.Helper()
	var l profileList
	if err := json.Unmarshal(o.want(200, u, "GET", "/api/me/profiles", nil), &l); err != nil {
		o.t.Fatal(err)
	}
	return l
}

func (o *playHarness) has(u *db.User, path string, want bool, texts ...string) {
	o.t.Helper()
	out := string(o.want(200, u, "GET", path, nil))
	for _, x := range texts {
		if strings.Contains(out, x) != want {
			o.t.Errorf("GET %s: %q there = %v: %s", path, x, !want, out)
		}
	}
}

// What one profile watches never shows on another.
func TestProfilesKeepApart(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Heat", "")
	mia, jo := o.profile(o.viewer, map[string]any{"name": " Mia ", "avatar": "oogle"}), o.profile(o.viewer, map[string]any{"name": "Jo"})
	o.want(204, mia, "POST", "/api/items/"+it.ID+"/progress", map[string]any{"position": 900, "duration": 6000, "state": "playing"})
	if code, out := o.call(mia, "PUT", "/api/items/"+it.ID+"/watchlist", nil); code >= 300 {
		t.Fatalf("watchlist: %d %s", code, out)
	}
	o.want(200, mia, "PATCH", "/api/me/prefs", map[string]any{"watchedAt": 80})
	o.has(mia, "/api/watchlist", true, it.ID)
	for _, other := range []*db.User{o.viewer, jo} {
		o.has(other, "/api/watchlist", false, it.ID)
		ws, _ := o.d.GetWatchState(context.Background(), other.ID, it.ID)
		if ws != nil && ws.Position > 0 {
			t.Errorf("%s has Mia's position", other.ProfileTitle())
		}
	}
	if ws, err := o.d.GetWatchState(context.Background(), mia.ID, it.ID); err != nil || ws == nil || ws.Position != 900 {
		t.Fatalf("Mia's position: %+v %v", ws, err)
	}
	l := o.profiles(mia)
	if len(l.Profiles) != 3 || l.CanManage || !l.Profiles[0].Main || l.Profiles[0].Avatar != "egg" || l.Profiles[1].Name != "Mia" ||
		!l.Profiles[1].Current || l.Profiles[0].Current {
		t.Fatalf("list: %+v", l)
	}
	// Another account's profiles are out of reach.
	o.want(404, o.admin, "POST", "/api/me/profiles/"+mia.ID+"/open", nil)
	o.want(404, mia, "POST", "/api/me/profiles/"+o.admin.ID+"/open", nil)
	o.want(404, o.admin, "DELETE", "/api/me/profiles/"+mia.ID, nil)
}

// Setup is asked of a new account until it's done or skipped; /api/me keeps
// its shape.
func TestProfileSetup(t *testing.T) {
	o := newPlayHarness(t)
	if !o.profiles(o.viewer).Setup {
		t.Fatal("a new account isn't asked to set up")
	}
	o.want(200, o.viewer, "PATCH", "/api/me/profiles/"+o.viewer.ID, map[string]any{"name": "Pat", "avatar": "chomp", "color": "#3B79F7"})
	if l := o.profiles(o.viewer); l.Setup || l.Profiles[0].Name != "Pat" || l.Profiles[0].Color != "#3B79F7" {
		t.Fatalf("after setup: %+v", l)
	}
	// Signing in writes the account's name again; the profile's stays.
	if err := o.d.UpdateUserProfile(context.Background(), o.viewer.ID, "Kid Smith", "", false); err != nil {
		t.Fatal(err)
	}
	if l := o.profiles(o.viewer); l.Profiles[0].Name != "Pat" {
		t.Fatalf("a sign-in undid the rename: %+v", l)
	}
	var me struct {
		User    map[string]any `json:"user"`
		Profile profileView    `json:"profile"`
	}
	if err := json.Unmarshal(o.want(200, o.viewer, "GET", "/api/me", nil), &me); err != nil {
		t.Fatal(err)
	}
	if me.User["id"] != o.viewer.ID || me.User["displayName"] != "Kid Smith" || me.User["role"] != "user" || me.Profile.Name != "Pat" {
		t.Fatalf("me: %+v", me)
	}
	for _, bad := range []map[string]any{{"name": " "}, {"name": strings.Repeat("x", 41)}, {"avatar": "../x"}, {"color": "red"}, {"pin": "12a4"}, {"pin": "123"},
		{"kids": true}, {"kidsRating": "nope"}} {
		o.want(400, o.viewer, "PATCH", "/api/me/profiles/"+o.viewer.ID, bad)
	}
}

// Only the main profile manages the others; anyone changes their own look.
func TestWhoMayChangeProfiles(t *testing.T) {
	o := newPlayHarness(t)
	mia, jo := o.profile(o.admin, map[string]any{"name": "Mia"}), o.profile(o.admin, map[string]any{"name": "Jo"})
	o.want(200, mia, "PATCH", "/api/me/profiles/"+mia.ID, map[string]any{"name": "Mimi", "avatar": "fang", "pin": "1234"})
	o.want(403, mia, "PATCH", "/api/me/profiles/"+mia.ID, map[string]any{"kids": false})
	o.want(403, mia, "PATCH", "/api/me/profiles/"+jo.ID, map[string]any{"name": "X"})
	o.want(403, mia, "PATCH", "/api/me/profiles/"+o.admin.ID, map[string]any{"pin": ""})
	o.want(403, mia, "POST", "/api/me/profiles", map[string]any{"name": "X"})
	o.want(403, mia, "DELETE", "/api/me/profiles/"+jo.ID, nil)
	o.want(403, mia, "DELETE", "/api/me/profiles/"+mia.ID, nil)
	o.want(400, o.admin, "DELETE", "/api/me/profiles/"+o.admin.ID, nil)
	// A profile on the owner's account doesn't run the server.
	for _, path := range []string{"/api/users", "/api/admin/settings", "/api/admin/viewers"} {
		o.want(403, mia, "GET", path, nil)
	}
	// But sees what the owner sees.
	it := o.movie("Heat", "R")
	o.want(200, mia, "GET", "/api/items/"+it.ID, nil)
	// Signing everyone out is the main profile's to do.
	o.want(403, mia, "POST", "/api/me/signout-everywhere", nil)
	// The main profile can take a PIN away.
	o.want(200, o.admin, "PATCH", "/api/me/profiles/"+mia.ID, map[string]any{"pin": ""})
	o.open(jo, mia, nil)
}

func TestProfilePINs(t *testing.T) {
	o := newPlayHarness(t)
	mia := o.profile(o.viewer, map[string]any{"name": "Mia", "pin": "4321"})
	jo := o.profile(o.viewer, map[string]any{"name": "Jo"})
	open := "/api/me/profiles/" + mia.ID + "/open"
	if out := o.want(200, jo, "GET", "/api/me/profiles", nil); strings.Contains(string(out), "$2a$") || !strings.Contains(string(out), `"hasPin":true`) {
		t.Fatalf("list: %s", out)
	}
	if out := o.want(403, jo, "POST", open, nil); !strings.Contains(string(out), `"pinRequired":true`) {
		t.Fatalf("no PIN: %s", out)
	}
	// Asked for again even by the profile that's open.
	o.want(403, mia, "POST", open, nil)
	now := time.Now()
	o.s.loginThrottle().now = func() time.Time { return now }
	for i := 0; i < throttlePairFree; i++ {
		o.want(403, jo, "POST", open, map[string]any{"pin": "0000"})
	}
	o.want(429, jo, "POST", open, map[string]any{"pin": "4321"}) // even the right one waits
	now = now.Add(throttleBase + time.Second)
	o.open(jo, mia, "4321")
	o.want(403, jo, "POST", open, map[string]any{"pin": "0000"}) // and the count started over
	o.open(jo, mia, "4321")
}

// Tries sent together all count.
func TestPINTriesTogether(t *testing.T) {
	th := newLoginThrottle()
	got := make(chan bool, 50)
	for i := 0; i < 50; i++ {
		go func() { got <- th.tryPIN("p") == 0 }()
	}
	n := 0
	for i := 0; i < 50; i++ {
		if <-got {
			n++
		}
	}
	if n != throttlePairFree {
		t.Fatalf("%d tries got through", n)
	}
}

func TestForgottenMainPIN(t *testing.T) {
	_, call, u := signinServer(t)
	_, out := call("POST", "/api/auth/login", map[string]string{"username": "ann", "password": "correct horse"}, "", "")
	tok := out["token"].(string)
	if st, out := call("PATCH", "/api/me/profiles/"+u.ID, map[string]string{"pin": "1111"}, tok, ""); st != 200 || out["hasPin"] != true {
		t.Fatalf("set: %d %v", st, out)
	}
	_, p := call("POST", "/api/me/profiles", map[string]string{"name": "Jo"}, tok, "")
	_, out = call("POST", "/api/me/profiles/"+p["id"].(string)+"/open", nil, tok, "")
	jo := out["token"].(string)
	if st, _ := call("POST", "/api/me/profiles/"+u.ID+"/open", nil, jo, ""); st != 403 {
		t.Fatalf("opened without the PIN: %d", st)
	}
	if st, _ := call("POST", "/api/me/profiles/reset-pin", map[string]string{"password": "nope"}, jo, ""); st != 403 {
		t.Fatalf("wrong password: %d", st)
	}
	st, out := call("POST", "/api/me/profiles/reset-pin", map[string]string{"password": "correct horse"}, jo, "")
	if st != 200 || out["profile"].(map[string]any)["hasPin"] != false {
		t.Fatalf("reset: %d %v", st, out)
	}
	if st, out := call("GET", "/api/me/profiles", nil, out["token"].(string), ""); st != 200 || out["canManage"] != true {
		t.Fatalf("the main profile wasn't opened: %d %v", st, out)
	}
	// Approving a TV from Jo's profile signs it in as Jo, not as the owner.
	_, pair := call("POST", "/api/pair", nil, "", "")
	code := pair["code"].(string)
	call("POST", "/api/pair/"+code+"/approve", nil, jo, "")
	_, polled := call("POST", "/api/pair/"+code+"/poll", map[string]any{"secret": pair["secret"]}, "", "")
	if st, _ := call("GET", "/api/users", nil, polled["token"].(string), ""); st != 403 {
		t.Fatalf("a TV approved by Jo runs the server: %d", st)
	}
}

// A kids' profile stays under its rating by every route, even on the
// owner's account, and an account's own rules still hold on its profiles.
func TestKidsProfile(t *testing.T) {
	o := newPlayHarness(t)
	adult, child, unrated := o.movie("Heat", "R"), o.movie("Heidi", "PG"), o.movie("Hero", "")
	kid := o.profile(o.admin, map[string]any{"name": "Theo", "kids": true})
	for _, it := range []*db.Item{adult, unrated} {
		o.want(404, kid, "GET", "/api/items/"+it.ID, nil)
		o.want(404, kid, "POST", "/api/items/"+it.ID+"/play", mpvCaps)
		o.want(404, kid, "POST", "/api/items/"+it.ID+"/download", nil)
	}
	for _, path := range []string{"/api/libraries/" + o.lib.ID + "/items", "/api/search?q=He", "/api/home"} {
		o.has(kid, path, false, adult.ID, unrated.ID)
		o.has(kid, path, true, child.ID)
	}
	for _, path := range []string{"channels", "guide", "search?q=x", "overview"} {
		o.want(403, kid, "GET", "/api/livetv/"+path, nil)
	}
	o.want(403, kid, "POST", "/api/livetv/channels/x/play", nil)
	o.want(200, o.admin, "GET", "/api/items/"+adult.ID, nil)

	// Turning it on stops what was playing before.
	jo := o.profile(o.admin, map[string]any{"name": "Jo"})
	r := o.play(jo, adult)
	o.want(200, o.admin, "PATCH", "/api/me/profiles/"+jo.ID, map[string]any{"kids": true, "kidsRating": "G"})
	if o.s.Streams.Get(r.SessionID) != nil {
		t.Error("still playing an R film on a kids' profile")
	}
	o.want(404, jo, "GET", "/api/items/"+child.ID, nil)

	// The viewer's account is limited to PG: no profile gets past it.
	o.want(200, o.admin, "PUT", "/api/admin/viewers/"+o.viewer.ID+"/rules", map[string]any{"maxRating": "PG"})
	free := o.profile(o.viewer, map[string]any{"name": "Free"})
	loose := o.profile(o.viewer, map[string]any{"name": "Loose", "kids": true, "kidsRating": "R"})
	for _, u := range []*db.User{free, loose} {
		o.want(404, u, "GET", "/api/items/"+adult.ID, nil)
		o.want(200, u, "GET", "/api/items/"+child.ID, nil)
	}
	// And one profile can be limited by itself.
	o.want(200, o.admin, "PUT", "/api/admin/viewers/"+free.ID+"/rules", map[string]any{"maxRating": "G"})
	o.want(404, free, "GET", "/api/items/"+child.ID, nil)
	o.want(200, o.viewer, "GET", "/api/items/"+child.ID, nil)
}

func TestStricterRules(t *testing.T) {
	no := false
	hours := func(tz, from, to string) db.ViewerRules {
		m := map[string][]db.HourRange{}
		for _, d := range weekdays {
			m[d] = []db.HourRange{{From: from, To: to}}
		}
		return db.ViewerRules{Timezone: tz, AllowedHours: m}
	}
	a, b := hours("UTC", "08:00", "12:00"), hours("America/New_York", "06:00", "20:00") // 11:00 to 01:00 UTC in winter
	at := func(h int) time.Time { return time.Date(2026, 12, 21, h, 30, 0, 0, time.UTC) }
	for _, r := range []db.ViewerRules{stricter(a, b), stricter(b, a)} {
		if allowedHours(r, at(9)) || !allowedHours(r, at(11)) || allowedHours(r, at(13)) {
			t.Error("hours aren't the overlap of both")
		}
	}
	r := stricter(db.ViewerRules{MaxRating: "R", Unrated: "allow", MaxHeight: 1080}, db.ViewerRules{MaxRating: "PG", MaxHeight: 0, LocalOnly: true, AllowTranscode: &no})
	if r.MaxRating != "PG" || r.Unrated != "block" || r.MaxHeight != 1080 || !r.LocalOnly || r.AllowTranscode == nil {
		t.Errorf("%+v", r)
	}
	if r = stricter(db.ViewerRules{}, db.ViewerRules{MaxRating: "PG"}); r.MaxRating != "PG" || r.Unrated == "allow" {
		t.Errorf("%+v", r)
	}
}

// The account's limit on streams counts all its profiles, also on one title.
func TestStreamLimitIsShared(t *testing.T) {
	o := newPlayHarness(t)
	it, other := o.movie("Heat", ""), o.movie("Heidi", "")
	mia := o.profile(o.viewer, map[string]any{"name": "Mia"})
	o.want(200, o.admin, "PATCH", "/api/users/"+o.viewer.ID, map[string]any{"limits": db.UserLimits{AllowStreaming: true, AllowDownloads: 0, MaxStreams: 1, MaxDownloads: -1}})
	o.play(o.viewer, it)
	o.want(429, mia, "POST", "/api/items/"+it.ID+"/play", mpvCaps)
	o.want(429, mia, "POST", "/api/items/"+other.ID+"/play", mpvCaps)
	o.play(o.viewer, it) // the same person again
	o.play(o.admin, it)
	o.want(403, mia, "POST", "/api/items/"+it.ID+"/download", nil)
	var me struct {
		Limits limits `json:"limits"`
	}
	_ = json.Unmarshal(o.want(200, mia, "GET", "/api/me", nil), &me)
	if me.Limits.MaxStreams != 1 || me.Limits.CanDownload {
		t.Errorf("limits: %+v", me.Limits)
	}
}

// Signing out or removing an account takes its profiles with it.
func TestAccountActionsCoverProfiles(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Heat", "")
	mia := o.profile(o.viewer, map[string]any{"name": "Mia"})
	r := o.play(mia, it)
	time.Sleep(1100 * time.Millisecond) // tokens carry the second they were made in
	o.want(200, o.admin, "POST", "/api/users/"+o.viewer.ID+"/signout", nil)
	if o.s.Streams.Get(r.SessionID) != nil {
		t.Error("the profile is still playing")
	}
	o.want(401, mia, "GET", "/api/me", nil)
	rec := httptest.NewRecorder()
	if o.h.ServeHTTP(rec, httptest.NewRequest("GET", r.URL, nil)); rec.Code == 200 {
		t.Error("the stream came back")
	}

	// Accounts are what's listed and changed; profiles sit beneath.
	jim := o.profile(o.admin, map[string]any{"name": "Jim"})
	var users []struct {
		ID       string        `json:"id"`
		Profiles []profileView `json:"profiles"`
	}
	_ = json.Unmarshal(o.want(200, o.admin, "GET", "/api/users", nil), &users)
	if len(users) != 2 || len(users[0].Profiles) != 1 || users[0].Profiles[0].ID != jim.ID {
		t.Fatalf("users: %+v", users)
	}
	o.want(400, o.admin, "PATCH", "/api/users/"+jim.ID, map[string]any{"isAdmin": true})
	o.want(400, o.admin, "DELETE", "/api/users/"+jim.ID, nil)
	o.has(o.admin, "/api/admin/viewers", true, `"Mia (Kid)"`, `"accountId":"`+o.viewer.ID+`"`)

	o.start() // fresh sign-ins
	o.open(o.viewer, mia, nil)
	o.play(mia, it)
	o.want(204, o.admin, "DELETE", "/api/users/"+o.viewer.ID, nil)
	if len(o.s.Streams.List()) != 0 {
		t.Error("a removed account's profile is still playing")
	}
	if _, err := o.d.UserByID(context.Background(), mia.ID); err == nil {
		t.Error("the profile outlived its account")
	}
	o.want(401, mia, "GET", "/api/me/profiles", nil)
}

// A deleted profile's app is told so, and can still show the picker.
func TestDeletedProfile(t *testing.T) {
	o := newPlayHarness(t)
	ctx := context.Background()
	it := o.movie("Heat", "")
	mia := o.profile(o.viewer, map[string]any{"name": "Mia"})
	jo := o.profile(o.viewer, map[string]any{"name": "Jo", "pin": "1234"})
	o.want(204, mia, "POST", "/api/items/"+it.ID+"/progress", map[string]any{"position": 900, "duration": 6000, "state": "playing"})
	if err := o.d.SetLayout(ctx, "home", mia.ID, []db.LayoutEntry{{Type: "shelf", Ref: "unwatched"}}); err != nil {
		t.Fatal(err)
	}
	r := o.play(mia, it)
	o.want(204, o.viewer, "DELETE", "/api/me/profiles/"+mia.ID, nil)
	if o.s.Streams.Get(r.SessionID) != nil {
		t.Error("still playing")
	}
	for _, table := range []string{"watch_state", "play_history", "layouts", "play_attempts"} {
		var n int
		_ = o.d.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE user_id=?`, mia.ID).Scan(&n)
		if n != 0 {
			t.Errorf("%s keeps %d rows", table, n)
		}
	}
	if out := o.want(410, mia, "GET", "/api/home", nil); !strings.Contains(string(out), `"profileGone":true`) {
		t.Fatalf("gone: %s", out)
	}
	o.want(410, mia, "PATCH", "/api/me/profiles/"+jo.ID, map[string]any{"pin": ""})
	o.want(410, mia, "POST", "/api/me/profiles", map[string]any{"name": "X"})
	if l := o.profiles(mia); len(l.Profiles) != 2 || l.CanManage || slices.ContainsFunc(l.Profiles, func(p profileView) bool { return p.Current }) {
		t.Fatalf("list: %+v", l)
	}
	o.want(403, mia, "POST", "/api/me/profiles/"+jo.ID+"/open", nil)
	o.open(mia, jo, "1234")
	o.want(200, jo, "GET", "/api/home", nil)
}

// Naming an account in an audience means everyone on it; a profile, only them.
func TestAudienceAndProfiles(t *testing.T) {
	only := func(id string) *db.Audience { return &db.Audience{Mode: "only", UserIDs: []string{id}} }
	except := func(id string) *db.Audience { return &db.Audience{Mode: "except", UserIDs: []string{id}} }
	for _, c := range []struct {
		a    *db.Audience
		ids  []string
		want bool
	}{
		{only("acct"), []string{"mia", "acct"}, true}, {only("mia"), []string{"mia", "acct"}, true}, {only("mia"), []string{"acct", ""}, false},
		{only("mia"), []string{"jo", "acct"}, false}, {except("acct"), []string{"mia", "acct"}, false}, {except("mia"), []string{"acct", ""}, true},
		{only(""), []string{"acct", ""}, false}, {nil, []string{"x"}, true},
	} {
		if got := c.a.Includes(c.ids...); got != c.want {
			t.Errorf("%+v %v: %v", c.a, c.ids, got)
		}
	}
}

// An API key has no account, so no profiles.
func TestProfilesNeedAPerson(t *testing.T) {
	o := newPlayHarness(t)
	var k struct {
		Key string `json:"secret"`
	}
	_, out := o.call(o.admin, "POST", "/api/admin/apikeys", map[string]any{"name": "x", "scope": "full"})
	_ = json.Unmarshal(out, &k)
	if k.Key == "" {
		t.Fatalf("no key: %s", out)
	}
	req := httptest.NewRequest("GET", "/api/me/profiles", nil)
	req.Header.Set("X-Api-Key", k.Key)
	rec := httptest.NewRecorder()
	if o.h.ServeHTTP(rec, req); rec.Code != 403 {
		t.Fatalf("status %d", rec.Code)
	}
}
