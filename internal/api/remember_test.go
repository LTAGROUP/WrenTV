package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/library"
	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/metadata/tmdb"
	"github.com/LTAGROUP/wrentv/internal/streaming"
)

func (o *playHarness) version(it *db.Item, name string, height int, size int64) *db.MediaFile {
	o.t.Helper()
	ctx := context.Background()
	path := filepath.Join(o.dir, it.ID, name)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, bytes.Repeat([]byte("v"), 4096), 0o644); err != nil {
		o.t.Fatal(err)
	}
	f := &db.MediaFile{ItemID: it.ID, LibraryID: o.lib.ID, Path: path, Size: size}
	if err := o.d.InsertFile(ctx, f); err != nil {
		o.t.Fatal(err)
	}
	library.ApplyProbe(f, &media.Info{Container: "mp4", Duration: 6000,
		Video: []media.Stream{{Codec: "h264", Width: height * 16 / 9, Height: height}}, Audio: []media.Stream{{Codec: "aac", Channels: 2}}})
	if err := o.d.UpdateFileProbe(ctx, f); err != nil {
		o.t.Fatal(err)
	}
	return f
}

func (o *playHarness) title(it *db.Item) *db.Item {
	o.t.Helper()
	it.LibraryID = o.lib.ID
	if it.MatchKey == "" {
		it.MatchKey = it.Title
	}
	if err := o.d.InsertItem(context.Background(), it); err != nil {
		o.t.Fatal(err)
	}
	return it
}

func (o *playHarness) playFile(u *db.User, it *db.Item, fileID string) string {
	o.t.Helper()
	var r playResponse
	body := map[string]any{"caps": mpvCaps["caps"], "fileId": fileID}
	if err := json.Unmarshal(o.want(200, u, "POST", "/api/items/"+it.ID+"/play", body), &r); err != nil {
		o.t.Fatal(err)
	}
	return r.FileID
}

func (o *playHarness) pickedFile(u *db.User, it *db.Item) string {
	o.t.Helper()
	var r struct {
		PickedFileID string `json:"pickedFileId"`
	}
	if err := json.Unmarshal(o.want(200, u, "GET", "/api/items/"+it.ID, nil), &r); err != nil {
		o.t.Fatal(err)
	}
	return r.PickedFileID
}

func TestPickedVersionIsRemembered(t *testing.T) {
	o := newPlayHarness(t)
	it := o.title(&db.Item{Kind: "movie", Title: "Heat"})
	big := o.version(it, "Heat.1995.1080p.BluRay-AAA.mp4", 1080, 9000)
	small := o.version(it, "Heat.1995.720p.WEB-DL-BBB.mp4", 720, 4000)

	if got := o.playFile(o.viewer, it, ""); got != big.ID {
		t.Fatal("the best version should play first")
	}
	// Starting the one already playing again (another sound track) isn't a pick.
	o.playFile(o.viewer, it, big.ID)
	if got := o.pickedFile(o.viewer, it); got != "" {
		t.Fatalf("picked %q without anyone picking", got)
	}
	o.playFile(o.viewer, it, small.ID)
	if got := o.playFile(o.viewer, it, ""); got != small.ID {
		t.Fatal("the picked version should play again")
	}
	if got := o.pickedFile(o.viewer, it); got != small.ID {
		t.Fatalf("picked = %q", got)
	}
	// Someone else's choice is their own.
	if got := o.playFile(o.admin, it, ""); got != big.ID {
		t.Fatal("a pick must not follow to another person")
	}
	// Auto forgets it.
	if got := o.playFile(o.viewer, it, "auto"); got != big.ID {
		t.Fatal("Auto should go back to the best version")
	}
	if got := o.playFile(o.viewer, it, ""); got != big.ID || o.pickedFile(o.viewer, it) != "" {
		t.Fatal("Auto should stick")
	}
	// A picked version that's gone gives way to the usual choice.
	o.playFile(o.viewer, it, small.ID)
	if err := o.d.DeleteFile(context.Background(), small.ID); err != nil {
		t.Fatal(err)
	}
	if got := o.playFile(o.viewer, it, ""); got != big.ID {
		t.Fatal("with the pick gone, Auto takes over")
	}
}

// What the server chose is kept while a title is being watched, even once
// something better turns up.
func TestResumeKeepsTheVersion(t *testing.T) {
	o := newPlayHarness(t)
	it := o.title(&db.Item{Kind: "movie", Title: "Heat"})
	first := o.version(it, "Heat.1995.720p.WEB-DL-BBB.mp4", 720, 4000)
	o.playFile(o.viewer, it, "")
	better := o.version(it, "Heat.1995.1080p.BluRay-AAA.mp4", 1080, 9000)
	if got := o.playFile(o.viewer, it, ""); got != better.ID {
		t.Fatal("nothing was watched, so the better version should play")
	}
	o.playFile(o.viewer, it, first.ID)
	o.want(204, o.viewer, "POST", "/api/items/"+it.ID+"/progress", map[string]any{"position": 900, "duration": 6000})
	if _, err := o.d.ExecContext(context.Background(), `UPDATE source_memory SET pick_key='', pick_at=0`); err != nil {
		t.Fatal(err)
	}
	if got := o.playFile(o.viewer, it, ""); got != first.ID {
		t.Fatal("resuming should play the version it was left in")
	}
	// Under another limit the server chooses afresh.
	var r playResponse
	_ = json.Unmarshal(o.want(200, o.viewer, "POST", "/api/items/"+it.ID+"/play", map[string]any{"caps": mpvCaps["caps"], "maxWidth": 1920}), &r)
	if r.FileID != better.ID {
		t.Fatal("a new quality setting should be chosen for")
	}
}

func TestNextEpisodeFollowsTheRelease(t *testing.T) {
	o := newPlayHarness(t)
	show := o.title(&db.Item{Kind: "show", Title: "Dark"})
	ep := func(n int) *db.Item {
		return o.title(&db.Item{Kind: "episode", Title: "Dark", MatchKey: "e" + string(rune('0'+n)), ShowID: show.ID, ParentID: show.ID, SeasonNumber: 1, EpisodeNumber: n})
	}
	e1, e2, e3 := ep(1), ep(2), ep(3)
	o.version(e1, "Dark.S01E01.1080p.WEB-DL.H264-NTb.mp4", 1080, 5000)
	o.playFile(o.viewer, e1, "")
	// The same group's, though another of the same quality is bigger.
	like := o.version(e2, "Dark.S01E02.1080p.WEB-DL.H264-NTb.mp4", 1080, 5000)
	o.version(e2, "Dark.S01E02.1080p.BluRay.x264-BIG.mp4", 1080, 9000)
	if got := o.playFile(o.viewer, e2, ""); got != like.ID {
		t.Fatal("the next episode should come from the same group")
	}
	// Not when that would mean a worse picture.
	o.version(e3, "Dark.S01E03.720p.WEB-DL.H264-NTb.mp4", 720, 3000)
	best := o.version(e3, "Dark.S01E03.1080p.BluRay.x264-BIG.mp4", 1080, 9000)
	if got := o.playFile(o.viewer, e3, ""); got != best.ID {
		t.Fatal("a chosen release shouldn't lower the quality by itself")
	}
	// Unless the viewer picked that quality themselves.
	e4, e5 := ep(4), ep(5)
	low := o.version(e4, "Dark.S01E04.720p.WEB-DL.H264-NTb.mp4", 720, 3000)
	o.version(e4, "Dark.S01E04.1080p.BluRay.x264-BIG.mp4", 1080, 9000)
	o.playFile(o.viewer, e4, "")
	o.playFile(o.viewer, e4, low.ID)
	low5 := o.version(e5, "Dark.S01E05.720p.WEB-DL.H264-NTb.mp4", 720, 3000)
	big5 := o.version(e5, "Dark.S01E05.1080p.BluRay.x264-BIG.mp4", 1080, 9000)
	if got := o.playFile(o.viewer, e5, ""); got != low5.ID {
		t.Fatal("a picked quality should carry on to the next episode")
	}
	if got := o.playFile(o.viewer, e5, "auto"); got != big5.ID {
		t.Fatal("Auto should win over an earlier pick")
	}
	e6 := ep(6)
	o.version(e6, "Dark.S01E06.720p.WEB-DL.H264-NTb.mp4", 720, 3000)
	big6 := o.version(e6, "Dark.S01E06.1080p.BluRay.x264-BIG.mp4", 1080, 9000)
	if got := o.playFile(o.viewer, e6, ""); got != big6.ID {
		t.Fatal("Auto should hold for the episodes after it")
	}
}

// slowSource turns streaming on, with a source that accepts requests and
// never answers them. It returns the source's address.
func (o *playHarness) slowSource() string {
	stop := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-stop:
		case <-r.Context().Done():
		}
	}))
	o.t.Cleanup(slow.Close)
	o.t.Cleanup(func() { close(stop) })
	o.cfg.Streaming.Enabled = true
	o.cfg.Streaming.Addons = []config.AddonConfig{{Name: "a", URL: slow.URL + "/manifest.json", Enabled: true}}
	o.s.Streaming = streaming.New(streaming.Deps{Cfg: o.cfg, DB: o.d, TMDB: tmdb.New("test", "en", o.d), Hub: o.s.Hub})
	return slow.URL
}

// linked stores a stream behind an addon link for a title.
func (o *playHarness) linked(it *db.Item, link string) *db.MediaFile {
	o.t.Helper()
	ctx := context.Background()
	f := &db.MediaFile{ItemID: it.ID, LibraryID: o.lib.ID, Size: 1 << 30}
	st := &db.Stream{ItemID: it.ID, Quality: "2160p", Link: link, Addon: "a", Release: "Heat.1995.2160p.WEB-DL-SLOW"}
	if err := o.d.PutStream(ctx, st, f); err != nil {
		o.t.Fatal(err)
	}
	return f
}

// A remembered source that never gets going gives way to another version
// instead of being waited on again at every ask.
func TestSlowRememberedSourceGivesWay(t *testing.T) {
	defer func(d time.Duration) { prepPatience = d }(prepPatience)
	prepPatience = 200 * time.Millisecond
	o := newPlayHarness(t)
	it := o.movie("Heat", "")
	link := o.slowSource() + "/film.mkv"
	f := o.linked(it, link)
	req := httptest.NewRequest("POST", "/", nil)
	req.Header.Set("X-WrenTV-Device", "tv-1")
	if err := o.d.RememberSource(context.Background(), db.SourceMemory{UserID: o.viewer.ID, DeviceID: deviceID(req, o.viewer.AccountKey()), ItemID: it.ID,
		Last: db.SourceRef{Key: "x"}, LastAt: db.Now(), Pick: db.SourceRef{Key: streaming.StreamDigest(&db.Stream{Link: link, Release: "Heat.1995.2160p.WEB-DL-SLOW"}), Name: "Heat.1995.2160p.WEB-DL-SLOW", Quality: "2160p"}, PickAt: db.Now()}); err != nil {
		t.Fatal(err)
	}
	ask := map[string]any{"caps": mpvCaps["caps"]}
	began := time.Now()
	o.want(202, o.viewer, "POST", "/api/items/"+it.ID+"/play", ask)
	if took := time.Since(began); took > 5*time.Second {
		t.Fatalf("waited %v on it", took)
	}
	var r playResponse
	if err := json.Unmarshal(o.want(200, o.viewer, "POST", "/api/items/"+it.ID+"/play", ask), &r); err != nil || r.FileID == f.ID {
		t.Fatalf("%+v %v", r, err)
	}
}

// The one played last time is known already, so nothing is left to read of it
// first: opening it is what gets stuck then.
func TestSlowKnownSourceGivesWay(t *testing.T) {
	if prepPatience > 10*time.Second {
		t.Fatalf("a viewer waits %v on one source", prepPatience)
	}
	defer func(d time.Duration) { prepPatience = d }(prepPatience)
	prepPatience = 200 * time.Millisecond
	o := newPlayHarness(t)
	it := o.movie("Heat", "")
	f := o.linked(it, o.slowSource()+"/film.mkv")
	library.ApplyProbe(f, &media.Info{Container: "mp4", Duration: 6000,
		Video: []media.Stream{{Codec: "h264", Width: 3840, Height: 2160}}, Audio: []media.Stream{{Codec: "aac", Channels: 2}}})
	if err := o.d.UpdateFileProbe(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	ask := map[string]any{"caps": mpvCaps["caps"], "fileId": f.ID}
	began := time.Now()
	o.want(202, o.viewer, "POST", "/api/items/"+it.ID+"/play", ask)
	if took := time.Since(began); took > 5*time.Second {
		t.Fatalf("waited %v on it", took)
	}
	var r playResponse
	if err := json.Unmarshal(o.want(200, o.viewer, "POST", "/api/items/"+it.ID+"/play", ask), &r); err != nil || r.FileID == f.ID {
		t.Fatalf("%+v %v", r, err)
	}
}

// Players ask for as long as they're told to, so it's the server that stops.
func TestPlayGivesUpInTheEnd(t *testing.T) {
	defer func(a, b time.Duration) { prepPatience, playPatience = a, b }(prepPatience, playPatience)
	prepPatience, playPatience = time.Minute, 50*time.Millisecond
	o := newPlayHarness(t)
	it := o.title(&db.Item{Kind: "movie", Title: "Heat"})
	link := o.slowSource() + "/film.mkv"
	o.linked(it, link)
	budget := playBudget
	playBudget = 60 * time.Millisecond
	defer func() { playBudget = budget }()
	code := 0
	for i := 0; i < 10 && code != 424; i++ {
		code, _ = o.call(o.viewer, "POST", "/api/items/"+it.ID+"/play", map[string]any{"caps": mpvCaps["caps"]})
	}
	if code != 424 {
		t.Fatalf("still told to ask again: %d", code)
	}
}
