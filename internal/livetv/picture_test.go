package livetv

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// tablePacket is a table in packets of its own.
func tablePacket(pid int, section []byte) []byte {
	var out []byte
	body := append([]byte{0}, section...)
	for start := byte(0x40); len(body) > 0; start = 0 {
		n := min(len(body), tsPacket-4)
		out = append(out, 0x47, start|byte(pid>>8), byte(pid), 0x10)
		out = append(out, body[:n]...)
		out = append(out, bytes.Repeat([]byte{0xff}, tsPacket-4-n)...)
		body = body[n:]
	}
	return out
}

func pmt(info int, types ...byte) []byte {
	b := []byte{0, 1, 0xc1, 0, 0, 0xe1, 0, 0xf0 | byte(info>>8), byte(info)}
	b = append(b, make([]byte, info)...)
	for i, t := range types {
		b = append(b, t, 0xe1, byte(i), 0xf0, 0)
	}
	b = append(b, 0, 0, 0, 0)
	return append([]byte{2, 0xb0 | byte(len(b)>>8), byte(len(b))}, b...)
}

// tablePackets are the tables of a channel holding streams of these types.
func tablePackets(types ...byte) []byte {
	pat := []byte{0, 0xb0, 13, 0, 1, 0xc1, 0, 0, 0, 1, 0xf0, 0, 0, 0, 0, 0}
	return append(tablePacket(0, pat), tablePacket(0x1000, pmt(0, types...))...)
}

func TestTablesTellAChannelWithoutVideo(t *testing.T) {
	pat2 := []byte{0, 0xb0, 17, 0, 1, 0xc1, 0, 0, 0, 1, 0xf0, 0, 0, 2, 0xf0, 1, 0, 0, 0, 0}
	for name, c := range map[string]struct {
		b    []byte
		want contents
	}{
		"AAC":                      {tablePackets(0x0f), soundOnly},
		"MPEG audio and ID3":       {tablePackets(0x03, 0x15), soundOnly},
		"H.264":                    {tablePackets(0x1b, 0x0f), withPicture},
		"HEVC after the sound":     {tablePackets(0x0f, 0x24), withPicture},
		"a kind it doesn't know":   {tablePackets(0x0f, 0xea), withPicture},
		"only private data":        {tablePackets(0x06), unknown},
		"no tables":                {packets(1, 4), unknown},
		"no PMT yet":               {tablePackets(0x0f)[:tsPacket], unknown},
		"a table over two packets": {append(tablePackets(0x0f)[:tsPacket:tsPacket], tablePacket(0x1000, pmt(200, 0x0f))...), soundOnly},
		"one programme of two":     {append(tablePacket(0, pat2), tablePacket(0x1000, pmt(0, 0x0f))...), unknown},
		"video in the other": {append(append(tablePacket(0, pat2), tablePacket(0x1000, pmt(0, 0x0f))...),
			tablePacket(0x1001, pmt(0, 0x1b))...), withPicture},
	} {
		if got := new(tables).read(c.b); got != c.want {
			t.Errorf("%s: got %d, want %d", name, got, c.want)
		}
		// The same a packet at a time.
		one, got := new(tables), unknown
		for b := c.b; len(b) > 0 && got == unknown; b = b[tsPacket:] {
			got = one.read(b[:tsPacket])
		}
		if got != c.want {
			t.Errorf("%s, a packet at a time: got %d, want %d", name, got, c.want)
		}
	}
}

// Damaged tables mustn't stop the server.
func FuzzTables(f *testing.F) {
	f.Add(tablePackets(0x0f))
	f.Add(tablePacket(0x1000, pmt(200, 0x1b)))
	f.Fuzz(func(t *testing.T, b []byte) { new(tables).read(b) })
}

func tools(t *testing.T) (ffmpeg, ffprobe string) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	if ffprobe, err = exec.LookPath("ffprobe"); err != nil {
		t.Skip("no ffprobe")
	}
	return ffmpeg, ffprobe
}

func logoPNG(c color.Color) []byte {
	m := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	for x := 50; x < 150; x++ {
		for y := 20; y < 80; y++ {
			m.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, m)
	return b.Bytes()
}

// A channel without video gets one, with its logo in it, however it's watched
// and through a reconnect; one with video is passed on untouched.
func TestAChannelWithoutVideoShowsItsLogo(t *testing.T) {
	ffmpeg, ffprobe := tools(t)
	dir := t.TempDir()
	made := func(name string, args ...string) []byte {
		p := filepath.Join(dir, name)
		if out, err := exec.Command(ffmpeg, append(append([]string{"-v", "error"}, args...), "-f", "mpegts", p)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	radio := made("radio.ts", "-f", "lavfi", "-i", "sine=440:r=44100:d=12", "-c:a", "aac")
	half := len(radio) / 2 / tsPacket * tsPacket
	film := made("tv.ts", "-f", "lavfi", "-i", "testsrc=s=64x64:r=10:d=2", "-f", "lavfi", "-i", "sine=440:d=2", "-c:v", "mpeg2video", "-c:a", "mp2")
	var dials, logos atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/logo.png":
			logos.Add(1)
			w.Write(logoPNG(color.NRGBA{0, 0xff, 0, 0xff}))
			return
		case "/tv.ts":
			w.Write(film)
		case "/radio.ts":
			if dials.Add(1) == 1 {
				w.Write(radio[:half])
				return // the provider hangs up
			}
			w.Write(radio[half:])
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer up.Close()
	s := testService(
		&Channel{ID: "radio", Name: "Radio", URL: up.URL + "/radio.ts", Logo: up.URL + "/logo.png", Source: "a"},
		&Channel{ID: "tv", Name: "TV", URL: up.URL + "/tv.ts", Source: "a"})
	s.FFmpeg, s.dir = ffmpeg, dir

	// Raw, as the Mac and Android apps ask for it.
	body := watch(t, play(t, s, "u", "radio")).Body
	seen := filepath.Join(dir, "seen.ts")
	f, err := os.Create(seen)
	if err != nil {
		t.Fatal(err)
	}
	stop := time.AfterFunc(4*time.Second, func() { body.Close() })
	defer stop.Stop()
	n, _ := io.Copy(f, body)
	f.Close()
	if n == 0 || n%tsPacket != 0 {
		t.Fatalf("%d bytes, not whole packets", n)
	}
	out, err := exec.Command(ffprobe, "-v", "error", "-count_packets", "-show_entries", "stream=codec_name,width,nb_read_packets", "-of", "csv=p=0", seen).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "h264,1280,") || !strings.Contains(string(out), "aac,") {
		t.Fatalf("%v: %s", err, out)
	}
	if dials.Load() < 2 {
		t.Errorf("the provider was asked %d times", dials.Load())
	}
	// The logo is in the picture, and not where it was.
	at := func(sec string) (x int) {
		raw, err := exec.Command(ffmpeg, "-v", "error", "-ss", sec, "-i", seen, "-frames:v", "1", "-c:v", "png", "-f", "image2pipe", "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		m, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		for x := 0; x < 1280; x++ {
			for y := 0; y < 720; y += 8 {
				if r, g, b, _ := m.At(x, y).RGBA(); g > 0x9000 && r < 0x5000 && b < 0x5000 {
					return x
				}
			}
		}
		t.Fatalf("no logo at %s s", sec)
		return 0
	}
	if a, b := at("1"), at("4"); max(a-b, b-a) < 30 {
		t.Errorf("the logo was at %d, then %d", a, b)
	}

	// Repackaged, as Apple's players ask for it.
	x, err := s.Play(context.Background(), Viewer{UserID: "u"}, "radio", true)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	x.ServeHTTP(w, httptest.NewRequest("GET", "/", nil), "hls/index.m3u8")
	out, err = exec.Command(ffprobe, "-v", "error", "-show_entries", "stream=codec_name", "-of", "csv=p=0", filepath.Join(x.remux.dir, "seg00000.ts")).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "h264") {
		t.Errorf("repackaged: %v: %s", err, out)
	}
	if logos.Load() != 1 {
		t.Errorf("the logo was fetched %d times", logos.Load())
	}

	// With video there's nothing to add.
	got := make([]byte, len(film))
	if _, err := io.ReadFull(watch(t, play(t, s, "u", "tv")).Body, got); err != nil || !bytes.Equal(got, film) {
		t.Errorf("a channel with video was changed (%v)", err)
	}
	s.Close()
	<-x.remux.done
}

func TestAChannelWithoutALogoShowsOurs(t *testing.T) {
	ffmpeg, _ := tools(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/page.png" {
			io.WriteString(w, "<html>not a picture</html>")
			return
		}
		http.NotFound(w, r)
	}))
	defer up.Close()
	s := testService(&Channel{ID: "none"}, &Channel{ID: "gone", Logo: up.URL + "/x.png"}, &Channel{ID: "page", Logo: up.URL + "/page.png"},
		&Channel{ID: "file", Logo: "file:///etc/hosts"})
	s.FFmpeg, s.dir = ffmpeg, t.TempDir()
	for id := range s.byID {
		p, err := s.channelLogo(context.Background(), id)
		if err != nil {
			t.Fatal(id, err)
		}
		if b, _ := os.ReadFile(p); !bytes.Equal(b, noLogo) {
			t.Errorf("%s: %s isn't our logo", id, p)
		}
	}
}

func TestDarkLogosGetALightCard(t *testing.T) {
	for _, c := range []struct {
		c    color.Color
		card bool
	}{{color.NRGBA{10, 10, 30, 255}, true}, {color.NRGBA{250, 200, 20, 255}, false}} {
		m, err := png.Decode(bytes.NewReader(logoPNG(c.c)))
		if err != nil {
			t.Fatal(err)
		}
		if got := readable(m).Bounds() != m.Bounds(); got != c.card {
			t.Errorf("%v: card %v", c.c, got)
		}
	}
}

// When a picture can't be added the channel still plays.
func TestAFailedPictureLeavesTheSound(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(bad, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for r.Context().Err() == nil {
			w.Write(append(tablePackets(0x0f), packets(7, 40)...))
			w.(http.Flusher).Flush()
			time.Sleep(20 * time.Millisecond)
		}
	}))
	defer up.Close()
	s := testService(&Channel{ID: "c", Name: "Radio", URL: up.URL + "/r.ts", Source: "a"})
	s.FFmpeg, s.dir = bad, dir
	got := make([]byte, 40*tsPacket)
	if _, err := io.ReadFull(watch(t, play(t, s, "u", "c")).Body, got); err != nil || got[0] != 0x47 {
		t.Fatalf("no sound: %v", err)
	}
}
