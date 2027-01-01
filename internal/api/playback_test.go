package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/auth"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/library"
	"github.com/LTAGROUP/wrentv/internal/livetv"
	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/stream"
	"github.com/LTAGROUP/wrentv/internal/streaming"
)

type playHarness struct {
	t             *testing.T
	dir           string
	cfg           *config.Config
	d             *db.DB
	s             *Server
	h             http.Handler
	admin, viewer *db.User
	lib           *db.Library
	tokens        map[string]string // user id → sign-in
}

func newPlayHarness(t *testing.T) *playHarness {
	t.Helper()
	ctx := context.Background()
	o := &playHarness{t: t, dir: t.TempDir(), tokens: map[string]string{}}
	var err error
	if o.cfg, err = config.Load(o.dir); err != nil {
		t.Fatal(err)
	}
	if o.d, err = db.Open(o.dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { o.d.Close() })
	o.admin = &db.User{Username: "owner", DisplayName: "Owner", IsAdmin: true, PasswordHash: "x"}
	o.viewer = &db.User{Username: "kid", DisplayName: "Kid", PasswordHash: "x"}
	for _, u := range []*db.User{o.admin, o.viewer} {
		if err := o.d.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	o.lib = &db.Library{Name: "Movies", Type: "movies"}
	if err := o.d.CreateLibrary(ctx, o.lib); err != nil {
		t.Fatal(err)
	}
	if err := o.d.SetLibraryAccess(ctx, o.viewer.ID, []string{o.lib.ID}); err != nil {
		t.Fatal(err)
	}
	o.start()
	return o
}

// start runs a server on the harness's data, as after a (re)start.
func (o *playHarness) start() {
	local := auth.NewLocal(o.d, "test-key")
	tm, hub := tmdb.New("", "en", o.d), library.NewHub()
	s := &Server{Version: "test", Cfg: o.cfg, DB: o.d, Local: local, Auth: local, TMDB: tm, Hub: hub,
		Streaming: streaming.New(streaming.Deps{Cfg: o.cfg, DB: o.d, TMDB: tm, Hub: hub}),
		LiveTV:    livetv.New(o.cfg, o.dir)}
	s.Devices = auth.NewDevices(o.d, "test-key", local, nil)
	s.Streams = stream.NewManager(stream.Config{ScratchDir: filepath.Join(o.dir, "scratch"), OnEnd: s.SessionEnded})
	o.t.Cleanup(s.Streams.Close)
	o.s, o.h = s, s.Router()
	for _, u := range []*db.User{o.admin, o.viewer} {
		token, err := local.Issue(u, "test")
		if err != nil {
			o.t.Fatal(err)
		}
		o.tokens[u.ID] = token
	}
}

func (o *playHarness) restart() {
	o.s.PrepareShutdown(context.Background())
	o.s.Streams.Close()
	o.start()
}

func (o *playHarness) movie(title, rating string) *db.Item {
	o.t.Helper()
	ctx := context.Background()
	it := &db.Item{LibraryID: o.lib.ID, Kind: "movie", Title: title, MatchKey: strings.ToLower(title), ContentRating: rating}
	if err := o.d.InsertItem(ctx, it); err != nil {
		o.t.Fatal(err)
	}
	path := filepath.Join(o.dir, it.ID+".mp4")
	if err := os.WriteFile(path, bytes.Repeat([]byte("v"), 4096), 0o644); err != nil {
		o.t.Fatal(err)
	}
	f := &db.MediaFile{ItemID: it.ID, LibraryID: o.lib.ID, Path: path, Size: 4096}
	if err := o.d.InsertFile(ctx, f); err != nil {
		o.t.Fatal(err)
	}
	library.ApplyProbe(f, &media.Info{Container: "mp4", Duration: 6000,
		Video: []media.Stream{{Codec: "h264", Width: 1920, Height: 1080}}, Audio: []media.Stream{{Codec: "aac", Channels: 2}}})
	if err := o.d.UpdateFileProbe(ctx, f); err != nil {
		o.t.Fatal(err)
	}
	return it
}

func (o *playHarness) call(u *db.User, method, path string, body any) (int, []byte) {
	var b bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&b).Encode(body)
	}
	req := httptest.NewRequest(method, path, &b)
	req.RemoteAddr = "192.168.1.20:5000"
	req.Header.Set("Authorization", "Bearer "+o.tokens[u.ID])
	req.Header.Set("X-WrenTV-Client", "Test TV")
	req.Header.Set("X-WrenTV-Device", "tv-1")
	rec := httptest.NewRecorder()
	o.h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func (o *playHarness) want(code int, u *db.User, method, path string, body any) []byte {
	o.t.Helper()
	got, out := o.call(u, method, path, body)
	if got != code {
		o.t.Fatalf("%s %s: %d %s", method, path, got, out)
	}
	return out
}

var mpvCaps = map[string]any{"caps": map[string]any{"engines": []string{"mpv"}}}

func (o *playHarness) play(u *db.User, it *db.Item) playResponse {
	o.t.Helper()
	var r playResponse
	if err := json.Unmarshal(o.want(200, u, "POST", "/api/items/"+it.ID+"/play", mpvCaps), &r); err != nil {
		o.t.Fatal(err)
	}
	return r
}

func (o *playHarness) attempts(it *db.Item) []*db.PlayAttempt {
	o.t.Helper()
	o.s.flushAttempts(context.Background())
	list, _, err := o.d.Attempts(context.Background(), db.AttemptQuery{ItemID: it.ID, Limit: 20})
	if err != nil {
		o.t.Fatal(err)
	}
	return list
}

func (o *playHarness) one(it *db.Item) *db.PlayAttempt {
	o.t.Helper()
	list := o.attempts(it)
	if len(list) != 1 {
		o.t.Fatalf("attempts: %d", len(list))
	}
	return list[0]
}

func TestAttemptFollowsAPlayToItsEnd(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Heat", "R")
	r := o.play(o.viewer, it)
	if a := o.one(it); a.Outcome != outPlaying || a.SessionID != r.SessionID || a.Method != "direct" || a.Client != "Test TV" {
		t.Fatalf("after play: %+v", a)
	}
	o.want(204, o.viewer, "POST", "/api/items/"+it.ID+"/progress", map[string]any{"position": 40, "duration": 6000, "state": "playing",
		"sessionId": r.SessionID, "firstFrameMs": 1500, "stalls": 2, "stallMs": 800})
	o.want(204, o.viewer, "DELETE", "/api/sessions/"+r.SessionID, nil)
	a := o.one(it)
	if a.Outcome != outStopped || a.FirstFrameMs != 1500 || a.Stalls != 2 || a.StallMs != 800 || a.EndedAt == 0 {
		t.Fatalf("after stop: %+v", a)
	}
	out := o.want(200, o.admin, "GET", "/api/admin/experience?days=7", nil)
	var e struct {
		Attempts      int     `json:"attempts"`
		StartMedianMs int64   `json:"startMedianMs"`
		DirectPct     float64 `json:"directPct"`
		ByDevice      []experienceGroup
	}
	if err := json.Unmarshal(out, &e); err != nil || e.Attempts != 1 || e.StartMedianMs != 1500 || e.DirectPct != 100 || len(e.ByDevice) != 1 {
		t.Fatalf("experience: %s", out)
	}
	if out = o.want(200, o.admin, "GET", "/api/admin/attempts/"+a.ID, nil); !bytes.Contains(out, []byte(`"userName":"Kid"`)) {
		t.Fatalf("detail: %s", out)
	}
	o.want(200, o.admin, "GET", "/api/admin/attempts?outcome=stopped", nil)
	o.want(403, o.viewer, "GET", "/api/admin/attempts", nil)
}

// Signing someone out ends what they're watching, and nobody else's.
func TestSignOutStopsStreams(t *testing.T) {
	o := newPlayHarness(t)
	theirs := o.play(o.viewer, o.movie("Theirs", ""))
	mine := o.play(o.admin, o.movie("Mine", ""))
	o.want(200, o.admin, "POST", "/api/users/"+o.viewer.ID+"/signout", nil)
	if o.s.Streams.Get(theirs.SessionID) != nil {
		t.Error("the signed-out viewer is still playing")
	}
	if o.s.Streams.Get(mine.SessionID) == nil {
		t.Error("the admin's own stream stopped too")
	}
}

func TestAttemptOutcomes(t *testing.T) {
	o := newPlayHarness(t)

	// Stopped before anything was shown.
	left := o.movie("Left", "")
	r := o.play(o.viewer, left)
	o.want(204, o.viewer, "DELETE", "/api/sessions/"+r.SessionID, nil)
	if a := o.one(left); a.Outcome != outGaveUp {
		t.Errorf("left early: %s", a.Outcome)
	}

	// The player says it broke: no position to keep.
	broke := o.movie("Broke", "")
	r = o.play(o.viewer, broke)
	o.want(204, o.viewer, "POST", "/api/items/"+broke.ID+"/progress",
		map[string]any{"position": 0, "duration": 6000, "sessionId": r.SessionID, "error": "decoder failed"})
	if a := o.one(broke); a.Outcome != outFailed || a.ErrorClass != errUnreadable {
		t.Errorf("player error: %+v", a)
	}

	// Asked to wait, asked again, then never again.
	wait := &db.Item{LibraryID: o.lib.ID, Kind: "movie", Title: "Wait", MatchKey: "wait"}
	if err := o.d.InsertItem(context.Background(), wait); err != nil {
		t.Fatal(err)
	}
	o.want(202, o.viewer, "POST", "/api/items/"+wait.ID+"/play", mpvCaps)
	o.want(202, o.viewer, "POST", "/api/items/"+wait.ID+"/play", mpvCaps)
	if a := o.one(wait); a.Outcome != outStarting {
		t.Errorf("pending: %s", a.Outcome)
	}
	l := o.s.pb().attempts
	l.mu.Lock()
	for _, a := range l.byID {
		a.asked = time.Now().Add(-2 * gaveUpAfter)
	}
	l.mu.Unlock()
	o.s.sweepAttempts()
	if a := o.one(wait); a.Outcome != outGaveUp || a.ErrorClass != errNoStream {
		t.Errorf("abandoned: %+v", a)
	}

	// Refusals are recorded too.
	o.want(404, o.viewer, "POST", "/api/items/nothing/play", mpvCaps)

	// A retry marks the one before it.
	again := o.movie("Again", "")
	o.play(o.viewer, again)
	o.want(200, o.viewer, "POST", "/api/items/"+again.ID+"/play",
		map[string]any{"retry": true, "caps": mpvCaps["caps"]})
	list := o.attempts(again)
	if len(list) != 2 {
		t.Fatalf("retry: %d attempts", len(list))
	}
	got := map[string]*db.PlayAttempt{list[0].Outcome: list[0], list[1].Outcome: list[1]}
	if got[outSwitched] == nil || got[outPlaying] == nil || got[outPlaying].PrevID != got[outSwitched].ID {
		t.Errorf("retry: %+v %+v", list[0], list[1])
	}
}

func TestRatingRuleHoldsEverywhere(t *testing.T) {
	o := newPlayHarness(t)
	adult, child := o.movie("Heat", "R"), o.movie("Heidi", "G")
	rules := "/api/admin/viewers/" + o.viewer.ID + "/rules"
	o.want(400, o.admin, "PUT", rules, map[string]any{"maxRating": "whatever"})
	o.want(200, o.admin, "PUT", rules, map[string]any{"maxRating": "PG-13"})
	o.want(404, o.viewer, "GET", "/api/items/"+adult.ID, nil)
	o.want(404, o.viewer, "POST", "/api/items/"+adult.ID+"/play", mpvCaps)
	o.want(200, o.viewer, "GET", "/api/items/"+child.ID, nil)
	for _, path := range []string{"/api/libraries/" + o.lib.ID + "/items", "/api/search?q=He", "/api/home"} {
		out := o.want(200, o.viewer, "GET", path, nil)
		if bytes.Contains(out, []byte(adult.ID)) || !bytes.Contains(out, []byte(child.ID)) {
			t.Errorf("%s: %s", path, out)
		}
	}
	o.want(200, o.admin, "GET", "/api/items/"+adult.ID, nil)
}

func TestViewingRules(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Heidi", "G")
	rules := "/api/admin/viewers/" + o.viewer.ID + "/rules"
	// Some day has hours, but never today or yesterday.
	never := weekdays[(int(time.Now().Weekday())+3)%7]
	o.want(200, o.admin, "PUT", rules, map[string]any{"allowedHours": map[string]any{never: []any{map[string]string{"from": "07:00", "to": "08:00"}}}})
	out := o.want(403, o.viewer, "POST", "/api/items/"+it.ID+"/play", mpvCaps)
	if !bytes.Contains(out, []byte("viewing hours")) {
		t.Errorf("hours: %s", out)
	}
	if a := o.one(it); a.Outcome != outFailed || a.ErrorClass != errDenied {
		t.Errorf("refusal: %+v", a)
	}
	o.want(200, o.admin, "PUT", rules, map[string]any{"allowTranscode": false})
	o.want(403, o.viewer, "POST", "/api/items/"+it.ID+"/play", map[string]any{"caps": map[string]any{"forceTranscode": true}})
	o.play(o.viewer, it)
	o.play(o.admin, it)

	at := func(h, m int) time.Time { return time.Date(2026, 12, 21, h, m, 0, 0, time.UTC) } // a Monday
	late := db.ViewerRules{Timezone: "UTC", AllowedHours: map[string][]db.HourRange{"sun": {{From: "22:00", To: "01:00"}}}}
	if !allowedHours(late, at(0, 30)) || allowedHours(late, at(1, 30)) || allowedHours(late, at(22, 30)) {
		t.Error("a range past midnight belongs to the day it started")
	}
}

func TestPlaybackSurvivesARestart(t *testing.T) {
	o := newPlayHarness(t)
	it, gone, kids := o.movie("Heat", "R"), o.movie("Stopped", ""), o.movie("Ronin", "R")
	r := o.play(o.viewer, it)
	stopped := o.play(o.viewer, gone)
	later := o.play(o.viewer, kids)
	o.want(204, o.viewer, "DELETE", "/api/sessions/"+stopped.SessionID, nil)
	o.want(204, o.viewer, "POST", "/api/items/"+it.ID+"/progress",
		map[string]any{"position": 120, "duration": 6000, "state": "playing", "sessionId": r.SessionID})
	o.restart()
	if err := o.d.CloseAbandonedAttempts(context.Background()); err != nil {
		t.Fatal(err)
	}

	get := func(url string) (int, int) {
		rec := httptest.NewRecorder()
		o.h.ServeHTTP(rec, httptest.NewRequest("GET", url, nil))
		return rec.Code, rec.Body.Len()
	}
	if code, n := get(r.URL); code != 200 || n != 4096 {
		t.Fatalf("after a restart: %d %d bytes", code, n)
	}
	if s := o.s.Streams.Get(r.SessionID); s == nil || s.UserID != o.viewer.ID {
		t.Fatal("the session didn't come back under its id")
	}
	if a := o.one(it); a.Outcome != outPlaying {
		t.Errorf("attempt: %s %s", a.Outcome, a.Error)
	}
	if code, _ := get(stopped.URL); code == 200 {
		t.Error("a stopped session came back")
	}
	// Rules made while it was down apply.
	if err := o.d.SetViewerRules(context.Background(), o.viewer.ID, db.ViewerRules{MaxRating: "G"}); err != nil {
		t.Fatal(err)
	}
	if code, _ := get(later.URL); code == 200 {
		t.Error("a title the viewer may no longer watch came back")
	}
}

func TestDevicesRememberWhatFailedAndTakeOverrides(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Heat", "")
	r := o.play(o.viewer, it)
	o.want(204, o.viewer, "POST", "/api/items/"+it.ID+"/progress",
		map[string]any{"position": 0, "duration": 6000, "sessionId": r.SessionID, "error": "codec not supported"})
	var list []db.Device
	if err := json.Unmarshal(o.want(200, o.admin, "GET", "/api/admin/viewers/"+o.viewer.ID+"/devices", nil), &list); err != nil ||
		len(list) != 1 || len(list[0].Failures) != 1 || list[0].Failures[0].What != "video:h264:1080" {
		t.Fatalf("devices: %+v %v", list, err)
	}
	// It's converted for this device now.
	got := o.play(o.viewer, it)
	if got.Method != media.MethodTranscode {
		t.Errorf("after a decode failure: %s", got.Method)
	}
	dev := "/api/admin/playback/devices/" + list[0].ID
	o.want(200, o.admin, "PATCH", dev, map[string]any{"clearFailures": true, "overrides": map[string]any{"forceTranscode": true}})
	if got = o.play(o.viewer, it); got.Method != media.MethodTranscode {
		t.Errorf("forced: %s", got.Method)
	}
	o.want(200, o.admin, "PATCH", dev, map[string]any{"overrides": map[string]any{"forceTranscode": false}})
	if got = o.play(o.viewer, it); got.Method != media.MethodDirect {
		t.Errorf("cleared: %s", got.Method)
	}
	o.want(200, o.admin, "GET", "/api/admin/playback", nil)
	o.want(200, o.admin, "GET", "/api/admin/viewers/"+o.viewer.ID+"/usage", nil)
	o.want(204, o.admin, "DELETE", "/api/admin/viewers/"+o.viewer.ID+"/devices/"+list[0].ID, nil)
	if o.s.Streams.Get(got.SessionID) != nil {
		t.Error("forgetting a device left it playing")
	}
}

func TestBrokenSourceAsksThePlayerToReplay(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Heat", "")
	r := o.play(o.viewer, it)
	// The first failure may be a hiccup, and two requests can see it.
	o.s.SourceFailed(o.s.Streams.Get(r.SessionID), context.DeadlineExceeded)
	o.s.SourceFailed(o.s.Streams.Get(r.SessionID), context.DeadlineExceeded)
	rec0 := httptest.NewRecorder()
	if o.h.ServeHTTP(rec0, httptest.NewRequest("GET", r.URL, nil)); rec0.Code != 200 {
		t.Fatalf("one failure ended it: %d", rec0.Code)
	}
	o.failedEarlier(r.SessionID)
	o.s.SourceFailed(o.s.Streams.Get(r.SessionID), context.DeadlineExceeded)
	req := httptest.NewRequest("GET", r.URL, nil)
	rec := httptest.NewRecorder()
	o.h.ServeHTTP(rec, req)
	if rec.Code != 410 || rec.Header().Get("X-WrenTV-Next") != "replay" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
}

func TestManyRequestsRestoreOneSession(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Heat", "")
	r := o.play(o.viewer, it)
	o.restart()
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			o.h.ServeHTTP(rec, httptest.NewRequest("GET", r.URL, nil))
			if rec.Code != 200 {
				t.Errorf("status %d", rec.Code)
			}
		}()
	}
	wg.Wait()
	if n := len(o.s.Streams.List()); n != 1 {
		t.Errorf("sessions: %d", n)
	}
}

func TestBrokenConversionCarriesOnFromAnotherVersion(t *testing.T) {
	o := newPlayHarness(t)
	ctx := context.Background()
	it := o.movie("Heat", "")
	first, _ := o.d.FilesForItem(ctx, it.ID)
	other := *first[0]
	other.ID, other.Path = "", filepath.Join(o.dir, "other.mp4")
	if err := os.WriteFile(other.Path, []byte("v"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := o.d.InsertFile(ctx, &other); err != nil {
		t.Fatal(err)
	}
	other.Probe = first[0].Probe
	if err := o.d.UpdateFileProbe(ctx, &other); err != nil {
		t.Fatal(err)
	}
	var r playResponse
	_ = json.Unmarshal(o.want(200, o.viewer, "POST", "/api/items/"+it.ID+"/play",
		map[string]any{"caps": map[string]any{"forceTranscode": true}}), &r)
	sess := o.s.Streams.Get(r.SessionID)
	if !o.s.SourceFailed(sess, context.DeadlineExceeded) {
		t.Fatal("the source wasn't replaced")
	}
	if _, _, id := sess.Current(); id == r.FileID {
		t.Fatal("still reading the broken file")
	}
	// Its player knows the first file's timeline and tracks, so it isn't
	// rebuilt from the other: the player asks to play again.
	o.restart()
	rec := httptest.NewRecorder()
	if o.h.ServeHTTP(rec, httptest.NewRequest("GET", r.URL, nil)); rec.Code != 410 {
		t.Fatalf("after a restart: %d", rec.Code)
	}
}

func (o *playHarness) failedEarlier(sid string) {
	st := o.s.pb()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.broke[sid] = time.Now().Add(-10 * time.Second)
}

// While the server stops, nothing new starts and no stream is called gone.
func TestStoppingServerStartsNothing(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Heat", "")
	r := o.play(o.viewer, it)
	o.s.PrepareShutdown(context.Background())
	o.s.Streams.Close()
	rec := httptest.NewRecorder()
	if o.h.ServeHTTP(rec, httptest.NewRequest("GET", r.URL, nil)); rec.Code != 503 {
		t.Fatalf("stream: %d", rec.Code)
	}
	if code, out := o.call(o.viewer, "POST", "/api/items/"+it.ID+"/play", mpvCaps); code != 503 {
		t.Fatalf("play: %d %s", code, out)
	}
	if n := len(o.s.Streams.List()); n != 0 {
		t.Fatalf("%d sessions after closing", n)
	}
}

// Limits set while the server was down hold for what it picks up again.
func TestRestoreFollowsNewLimits(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Heat", "")
	r := o.play(o.viewer, it)
	o.restart()
	if err := o.d.SetViewerRules(context.Background(), o.viewer.ID, db.ViewerRules{MaxHeight: 720}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if o.h.ServeHTTP(rec, httptest.NewRequest("GET", r.URL, nil)); rec.Code != 410 {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestNearTheEndTheNextEpisodeIsGotReady(t *testing.T) {
	o := newPlayHarness(t)
	ctx := context.Background()
	show := &db.Item{LibraryID: o.lib.ID, Kind: "show", Title: "Show", MatchKey: "show"}
	if err := o.d.InsertItem(ctx, show); err != nil {
		t.Fatal(err)
	}
	ep := o.movie("Episode", "")
	if _, err := o.d.ExecContext(ctx, `UPDATE items SET kind='episode', show_id=?, season_number=1, episode_number=1 WHERE id=?`,
		show.ID, ep.ID); err != nil {
		t.Fatal(err)
	}
	report := func(pos int) bool {
		o.want(204, o.viewer, "POST", "/api/items/"+ep.ID+"/progress", map[string]any{"position": pos, "duration": 2000, "state": "playing"})
		st := o.s.pb()
		st.mu.Lock()
		defer st.mu.Unlock()
		return !st.nextDone[o.viewer.ID+"|"+ep.ID].IsZero()
	}
	if report(600) {
		t.Error("got ready far too early")
	}
	if !report(1750) {
		t.Error("the next episode wasn't got ready")
	}
}

// Copied audio of another kind can't be swapped in underneath a player: it's
// told to ask to play again.
func TestVersionThatCannotBeSwappedAsksForReplay(t *testing.T) {
	o := newPlayHarness(t)
	ctx := context.Background()
	it := o.movie("Heat", "")
	files, _ := o.d.FilesForItem(ctx, it.ID)
	other := *files[0]
	other.ID, other.Path = "", filepath.Join(o.dir, "other.mp4")
	if err := os.WriteFile(other.Path, []byte("v"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := o.d.InsertFile(ctx, &other); err != nil {
		t.Fatal(err)
	}
	// A picture that must be converted, with sound that needn't be.
	library.ApplyProbe(files[0], &media.Info{Container: "mkv", Duration: 6000,
		Video: []media.Stream{{Codec: "mpeg2video", Width: 1920, Height: 1080}}, Audio: []media.Stream{{Codec: "aac", Channels: 2}}})
	if err := o.d.UpdateFileProbe(ctx, files[0]); err != nil {
		t.Fatal(err)
	}
	library.ApplyProbe(&other, &media.Info{Container: "mp4", Duration: 6000,
		Video: []media.Stream{{Codec: "h264", Width: 1920, Height: 1080}}, Audio: []media.Stream{{Codec: "aac", Channels: 6}}})
	if err := o.d.UpdateFileProbe(ctx, &other); err != nil {
		t.Fatal(err)
	}
	var r playResponse
	_ = json.Unmarshal(o.want(200, o.viewer, "POST", "/api/items/"+it.ID+"/play",
		map[string]any{"fileId": files[0].ID, "caps": map[string]any{"engines": []string{"avplayer"}, "nativeAudio": []string{"aac"}}}), &r)
	sess := o.s.Streams.Get(r.SessionID)
	if !sess.Decision.AudioCopy {
		t.Fatalf("expected copied audio: %+v", sess.Decision)
	}
	if o.s.SourceFailed(sess, context.DeadlineExceeded) {
		t.Fatal("swapped to audio the player can't carry on with")
	}
	o.failedEarlier(r.SessionID)
	o.s.SourceFailed(sess, context.DeadlineExceeded)
	rec := httptest.NewRecorder()
	o.h.ServeHTTP(rec, httptest.NewRequest("GET", "/stream/"+r.SessionID+"/v/0.m4s", nil))
	if rec.Code != 410 {
		t.Fatalf("status %d", rec.Code)
	}
}

// Live updates end when the server begins to stop, so a restart doesn't wait
// for every open app.
func TestLiveUpdatesEndWithTheServer(t *testing.T) {
	o := newPlayHarness(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		r := httptest.NewRequest("GET", "/api/events", nil)
		r.Header.Set("Authorization", "Bearer "+o.tokens[o.viewer.ID])
		o.h.ServeHTTP(httptest.NewRecorder(), r)
	}()
	select {
	case <-done:
		t.Fatal("live updates ended by themselves")
	case <-time.After(100 * time.Millisecond):
	}
	o.s.PrepareShutdown(context.Background())
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("live updates held up the stop")
	}
}

// A source that can't be reached isn't held against the version, and the
// viewer gets another one meanwhile.
func TestUnreachableSourceGivesWayToAnotherVersion(t *testing.T) {
	o := newPlayHarness(t)
	ctx := context.Background()
	it := o.movie("Heat", "")
	dead := httptest.NewServer(nil)
	dead.Close()
	f := &db.MediaFile{ItemID: it.ID, LibraryID: o.lib.ID, Size: 100}
	st := &db.Stream{ItemID: it.ID, Quality: "1080p", Link: dead.URL + "/film.mkv", Addon: "a"}
	if err := o.d.PutStream(ctx, st, f); err != nil {
		t.Fatal(err)
	}
	files, _ := o.d.FilesForItem(ctx, it.ID)
	for _, x := range files {
		if x.StreamID == st.ID {
			f = x
		}
	}
	ask := map[string]any{"fileId": f.ID, "caps": mpvCaps["caps"]}
	o.want(202, o.viewer, "POST", "/api/items/"+it.ID+"/play", ask)
	var r playResponse
	if err := json.Unmarshal(o.want(200, o.viewer, "POST", "/api/items/"+it.ID+"/play", ask), &r); err != nil || r.FileID == f.ID {
		t.Fatalf("%+v %v", r, err)
	}
	if got, err := o.d.GetStream(ctx, st.ID); err != nil || got.Failures != 0 {
		t.Fatalf("the unreachable stream: %+v %v", got, err)
	}
}

// Why a device couldn't play the original sound is kept with the play, but
// only when it is about the sound being converted.
func TestAudioProblemIsRecorded(t *testing.T) {
	info := &media.Info{Audio: []media.Stream{{Codec: "truehd"}, {Codec: "dts", TypeIdx: 1}}}
	why := "truehd: ERROR_CODE_AUDIO_TRACK_INIT_FAILED (tried twice)"
	if !aboutAudio(why, info, 0) || aboutAudio(why, info, 1) || aboutAudio("", info, 0) || aboutAudio(why, info, -1) {
		t.Fatal("matched the wrong track")
	}

	o := newPlayHarness(t)
	it := o.movie("Loud", "")
	body := map[string]any{"audioProblem": "aac: refused", "caps": map[string]any{"engines": []string{"avplayer"}, "forceTranscode": true,
		"nativeVideo": []string{"h264"}, "nativeAudio": []string{"ac3"}}}
	o.want(200, o.viewer, "POST", "/api/items/"+it.ID+"/play", body)
	if a := o.one(it); !strings.Contains(a.Reasons, "aac: refused") || a.Outcome != outPlaying {
		t.Fatalf("attempt: %+v", a)
	}
}
