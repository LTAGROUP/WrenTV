//go:build unix

package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/onlinesubs"
	"github.com/LTAGROUP/wrentv/internal/stream"
)

// A subtitle the viewer picked by hand, two seconds early and made for 24
// frames a second where the film runs at 23.976, on a file with no text
// subtitle of its own: it's lined up all the way through by itself.
func TestPickedSubtitleIsTimed(t *testing.T) {
	ff, err1 := exec.LookPath("ffmpeg")
	fp, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		t.Skip("ffmpeg/ffprobe not installed")
	}
	const rate, length, speed = 8000, 80 * 60, 1.001
	ctx, tmp := context.Background(), t.TempDir()
	said := onlinesubs.ParseVTT(dialogue(9, length-60, 0), true)
	// Someone "speaks" on each line, over a quiet room.
	r := rand.New(rand.NewSource(2))
	pcm := make([]int16, rate*length)
	for i := range pcm {
		pcm[i] = int16(r.Intn(60) - 30)
	}
	made := []onlinesubs.Cue{}
	for _, c := range said {
		for i := int(c.Start * rate); i < int(c.End*rate); i++ {
			at := float64(i) / rate
			pcm[i] += int16(6000 * math.Sin(2*math.Pi*700*at) * (0.7 + 0.3*math.Sin(2*math.Pi*4*at)))
		}
		c.Start, c.End = (c.Start-2)/speed, (c.End-2)/speed
		made = append(made, c)
	}
	var wav bytes.Buffer
	n := uint32(len(pcm) * 2)
	wav.WriteString("RIFF")
	binary.Write(&wav, binary.LittleEndian, n+36)
	wav.WriteString("WAVEfmt ")
	binary.Write(&wav, binary.LittleEndian, struct {
		Size        uint32
		Format, Ch  uint16
		Rate, Bytes uint32
		Align, Bits uint16
	}{16, 1, 1, rate, rate * 2, 2, 16})
	wav.WriteString("data")
	binary.Write(&wav, binary.LittleEndian, n)
	binary.Write(&wav, binary.LittleEndian, pcm)
	path := filepath.Join(tmp, "film.wav")
	if err := os.WriteFile(path, wav.Bytes(), 0o644); err != nil {
		t.Fatal(err)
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
	lib := &db.Library{Name: "Films", Type: "movies", Paths: []string{tmp}}
	if err := d.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := d.CreateLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	it := &db.Item{LibraryID: lib.ID, Kind: "movie", Title: "Film", MatchKey: "film", SeasonNumber: -1, EpisodeNumber: -1}
	if err := d.InsertItem(ctx, it); err != nil {
		t.Fatal(err)
	}
	m := stream.NewManager(stream.Config{FFmpeg: ff, FFprobe: fp, ScratchDir: t.TempDir()})
	defer m.Close()
	s := &Server{Cfg: &config.Config{DataDir: t.TempDir()}, DB: d, Streams: m}
	key := strings.Repeat("ab", 10)
	if err := os.MkdirAll(s.onlineSubsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	writeCues(w, made, true)
	if err := os.WriteFile(filepath.Join(s.onlineSubsDir(), key+".vtt"), w.Body.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := d.AddOnlineSubtitle(ctx, db.OnlineSubtitle{ItemID: it.ID, Key: key, Provider: "x", Language: "en", Name: "Film"}); err != nil {
		t.Fatal(err)
	}
	sess, err := m.Create(stream.NewSessionOpts{UserID: u.ID, ItemID: it.ID, FileID: "f", Src: src, Info: info, Decision: media.Decision{Method: media.MethodDirect}})
	if err != nil {
		t.Fatal(err)
	}
	ask := func() ([]onlinesubs.Cue, bool) {
		w := httptest.NewRecorder()
		s.serveOnlineSubtitle(w, httptest.NewRequest("GET", "/", nil), sess, key+".vtt")
		return onlinesubs.ParseVTT(w.Body.String(), true), w.Header().Get("X-Subtitle-Complete") != "false"
	}
	got, done := ask()
	if done || len(got) != len(made) {
		t.Fatalf("the first answer has all %d lines and says there's more to come: %d %v", len(made), len(got), done)
	}
	for end := time.Now().Add(40 * time.Second); !done; got, done = ask() {
		if time.Now().After(end) {
			t.Fatal("never finished")
		}
		time.Sleep(50 * time.Millisecond)
	}
	worst := ""
	off := 0.0
	for i, c := range got {
		if d := math.Abs(c.Start - said[i].Start); d > off {
			off, worst = d, fmt.Sprintf("%.2f s off at %.0f", d, said[i].Start)
		}
	}
	if off > 0.35 {
		t.Fatal(worst)
	}
	t.Log(worst)
}
