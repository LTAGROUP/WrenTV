//go:build unix

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/auth"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/onlinesubs"
	"github.com/LTAGROUP/wrentv/internal/stream"
	"github.com/LTAGROUP/wrentv/internal/streaming"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func dialogue(seed int64, length, shift float64) string {
	r := rand.New(rand.NewSource(seed))
	words := strings.Fields("station money truth city storm keys listen always never believe chance leave night told know mother father river")
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for t := 5.0; t < length; {
		d := 1 + 2*r.Float64()
		var line []string
		for range 5 {
			line = append(line, words[r.Intn(len(words))])
		}
		b.WriteString(onlinesubs.WriteCue(onlinesubs.Cue{Start: t + shift, End: t + shift + d, Text: strings.Join(line, " ")}))
		t += d + []float64{0.2, 1, 3}[r.Intn(3)]
	}
	return b.String()
}

// The file has only French, so English comes from a site. The best-ranked
// one there is for another episode, and is passed over for the next.
func TestAutoSubtitles(t *testing.T) {
	ff, err1 := exec.LookPath("ffmpeg")
	fp, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		t.Skip("ffmpeg/ffprobe not installed")
	}
	ctx := context.Background()
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "own.vtt"), []byte(dialogue(1, 900, 0)), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(tmp, "film.mkv")
	if out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "color=s=64x36:r=2", "-f", "lavfi", "-i", "anullsrc=r=8000", "-i", filepath.Join(tmp, "own.vtt"),
		"-t", "900", "-map", "0:v", "-map", "1:a", "-map", "2:s", "-c:v", "mpeg4", "-c:a", "aac", "-b:a", "8k", "-c:s", "srt", "-metadata:s:s:0", "language=fre", path).CombinedOutput(); err != nil {
		t.Skipf("%v: %s", err, out)
	}
	info, err := media.Probe(ctx, fp, path)
	if err != nil {
		t.Fatal(err)
	}
	src, err := stream.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	u := &db.User{Username: "a", IsAdmin: true, AllowDownloads: -1, MaxStreams: -1, MaxDownloads: -1}
	if err := d.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	lib := &db.Library{Name: "Films", Type: "movies", Paths: []string{tmp}}
	if err := d.CreateLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	it := &db.Item{LibraryID: lib.ID, Kind: "movie", Title: "Film", MatchKey: "film", IMDBID: "tt7", SeasonNumber: -1, EpisodeNumber: -1}
	if err := d.InsertItem(ctx, it); err != nil {
		t.Fatal(err)
	}
	f := &db.MediaFile{ItemID: it.ID, LibraryID: lib.ID, Path: path, Size: src.Size()}
	if err := d.InsertFile(ctx, f); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	downloads := map[string]int{}
	spent := false
	var sites config.SubtitlesConfig
	sites.OpenSubtitles.APIKey = "k"
	subs := onlinesubs.New(func() config.SubtitlesConfig {
		mu.Lock()
		defer mu.Unlock()
		return sites
	}, "test")
	subDLSeed := int64(55) // what SubDL's files say: another episode, or this one
	subs.UseTransport(roundTrip(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		code, body := 200, ""
		switch {
		case r.URL.Host == "api.subdl.com":
			var rows []string
			for i := range 6 {
				rows = append(rows, fmt.Sprintf(`{"release_name":"Dl %d","language":"EN","url":"/subtitle/%d.zip"}`, i, i))
			}
			body = `{"status":true,"subtitles":[` + strings.Join(rows, ",") + `]}`
		case r.URL.Host == "dl.subdl.com":
			downloads["subdl"]++
			body = dialogue(subDLSeed, 900, 0)
		case strings.HasSuffix(r.URL.Path, "/subtitles"):
			row := func(id, n int) string {
				return fmt.Sprintf(`{"attributes":{"language":"en","download_count":%d,"release":"Film %d","files":[{"file_id":%d}]}}`, n, id, id)
			}
			body = `{"data":[` + row(1, 900) + "," + row(2, 500) + "," + row(3, 100) + `]}`
		case strings.HasSuffix(r.URL.Path, "/download"):
			var in struct {
				ID int `json:"file_id"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			downloads[fmt.Sprint(in.ID)]++
			body = fmt.Sprintf(`{"link":"https://files.test/%d"}`, in.ID)
			if spent {
				code, body = 406, `{"message":"You have downloaded your allowed 20 subtitles for 24h"}`
			}
		case r.URL.Path == "/1":
			body = dialogue(55, 900, 0)
		case r.URL.Path == "/2":
			body = dialogue(1, 900, -6)
		case r.URL.Path == "/3":
			body = dialogue(1, 900, 4)
		}
		return &http.Response{StatusCode: code, Status: fmt.Sprint(code), Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}))
	cfg := &config.Config{DataDir: t.TempDir()}
	m := stream.NewManager(stream.Config{FFmpeg: ff, FFprobe: fp, ScratchDir: t.TempDir(), HW: stream.HW{Kind: "software", H264Encoder: "libx264"}})
	defer m.Close()
	s := &Server{Cfg: cfg, DB: d, Streams: m, Subtitles: subs, Streaming: streaming.New(streaming.Deps{Cfg: cfg, DB: d})}
	sess, err := m.Create(stream.NewSessionOpts{UserID: u.ID, ItemID: it.ID, FileID: f.ID, Src: src, Info: info, Decision: media.Decision{Method: media.MethodDirect}})
	if err != nil {
		t.Fatal(err)
	}
	mux := chi.NewRouter()
	mux.Post("/api/items/{id}/subtitles/auto", s.handleAutoSubtitles)
	mux.Get("/api/items/{id}/subtitles/auto", s.handleAutoSubtitles)
	call := func(method, body string) (v autoView, code int) {
		req := httptest.NewRequest(method, "/api/items/"+it.ID+"/subtitles/auto?sid="+sess.ID+"&lang=en", bytes.NewBufferString(body))
		req = req.WithContext(context.WithValue(req.Context(), principalKey, &auth.Principal{User: u, Role: "owner"}))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		json.Unmarshal(w.Body.Bytes(), &v)
		return v, w.Code
	}
	finish := func(body string) autoView {
		t.Helper()
		if v, code := call("POST", body); code != 202 {
			t.Fatalf("start: %d %+v", code, v)
		}
		for range 600 {
			if v, _ := call("GET", ""); v.Done {
				return v
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("never finished")
		return autoView{}
	}
	ask := func(extra string) string { return `{"sessionId":"` + sess.ID + `","language":"en"` + extra + `}` }

	// The file's own track reads, so it stays.
	if v := finish(ask(`,"track":0`)); v.State != autoOwn {
		t.Fatalf("own track: %+v", v)
	}
	v := finish(ask(""))
	if v.State != autoOn || v.Track == nil || !strings.HasPrefix(v.Track.Title, "Film 2") {
		t.Fatalf("first find: %+v", v)
	}
	// Remembered: nothing is downloaded again.
	if v = finish(ask("")); v.State != autoOn || !strings.HasPrefix(v.Track.Title, "Film 2") || downloads["1"] != 1 || downloads["2"] != 1 || downloads["3"] != 0 {
		t.Fatalf("second find: %+v %v", v, downloads)
	}
	// Told it's wrong, it moves on to the next.
	if v = finish(ask(`,"wrong":true`)); v.State != autoOn || !strings.HasPrefix(v.Track.Title, "Film 3") {
		t.Fatalf("after wrong: %+v", v)
	}
	if v = finish(ask(`,"wrong":true`)); v.State != autoNone || v.Message == "" || v.Track != nil {
		t.Fatalf("nothing left: %+v", v)
	}
	// Out of downloads: said plainly, and the site isn't asked again.
	d.ExecContext(ctx, `DELETE FROM subtitle_fits`)
	d.ExecContext(ctx, `DELETE FROM online_subtitles`)
	os.RemoveAll(s.onlineSubsDir())
	mu.Lock()
	spent, downloads = true, map[string]int{}
	mu.Unlock()
	for range 2 {
		if v = finish(ask("")); v.State != autoNone || !strings.Contains(v.Message, "today") {
			t.Fatalf("spent: %+v", v)
		}
	}
	if downloads["1"] != 1 || downloads["2"] != 0 {
		t.Fatalf("a spent site was asked again: %v", downloads)
	}
	// SubDL first: two of its that don't fit, then OpenSubtitles has its turn;
	// and where SubDL's fits, OpenSubtitles gives up no downloads.
	for _, c := range []struct {
		seed         int64
		title        string
		subdl, opens int
	}{{55, "Film 2", 2, 2}, {1, "Dl 0", 1, 0}} {
		d.ExecContext(ctx, `DELETE FROM subtitle_fits`)
		d.ExecContext(ctx, `DELETE FROM online_subtitles`)
		os.RemoveAll(s.onlineSubsDir())
		s.autoSubs.mu.Lock()
		s.autoSubs.rest = map[string]time.Time{}
		s.autoSubs.mu.Unlock()
		mu.Lock()
		sites.SubDL.APIKey, sites.First = "k", config.SubsSubDL
		spent, downloads, subDLSeed = false, map[string]int{}, c.seed
		mu.Unlock()
		v := finish(ask(""))
		if v.State != autoOn || !strings.HasPrefix(v.Track.Title, c.title) || downloads["subdl"] != c.subdl || downloads["1"]+downloads["2"]+downloads["3"] != c.opens {
			t.Fatalf("SubDL first, want %s: %+v %v", c.title, v, downloads)
		}
	}
}
