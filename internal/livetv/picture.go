package livetv

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/LTAGROUP/wrentv/internal/safe"
)

// A radio or music channel has no video, which leaves a TV blank. The server
// gives it one before anyone sees it, so every app shows it: the channel's
// logo, drifting so it doesn't burn in.

//go:embed no-logo.png
var noLogo []byte

const (
	// The logo fits in this, in a 1280x720 picture.
	logoWide, logoHigh = 480, 300
	// One pixel a frame each way is the slowest that still moves evenly.
	pictureRate = 15
	// How long a channel waits for its logo.
	logoWait = 4 * time.Second
	// A stored logo is asked for again after this long.
	logoKeep = 30 * 24 * time.Hour
	logoMax  = 10 << 20
	// How much of a channel is looked at for its tables, and for how long.
	tablesMax  = 1 << 20
	tablesWait = 2 * time.Second
)

// intake is where a provider's stream goes on its way to the viewers: straight
// through, or by way of an ffmpeg that adds a picture. It lasts as long as the
// feed does, so a reconnect doesn't start the picture over.
type intake struct {
	f     *feed
	known contents
	seen  tables
	held  []byte
	since time.Time
	pic   *picture
	plain bool // adding a picture failed: don't try again
}

// reconnected looks at the stream afresh: it may be another provider's copy.
func (in *intake) reconnected() {
	in.known, in.seen, in.held, in.since = unknown, tables{}, nil, time.Time{}
}

// flush passes on what was waiting when a connection ended.
func (in *intake) flush() {
	if len(in.held) > 0 {
		in.f.send(in.held)
		in.held = nil
	}
}

// write takes whole packets. What the stream holds is known within its first
// few; until then they wait.
func (in *intake) write(b []byte) {
	if in.f.s.FFmpeg == "" || in.plain {
		in.f.send(b)
		return
	}
	if in.known == unknown {
		if in.since.IsZero() {
			in.since = time.Now()
		}
		in.held = append(in.held, b...)
		if in.known = in.seen.read(b); in.known == unknown {
			if b[0] == 0x47 && len(in.held) < tablesMax && time.Since(in.since) < tablesWait {
				return
			}
			in.known = withPicture
		}
		b, in.held = in.held, nil
		if in.known == withPicture {
			in.close()
		}
	}
	if in.known == withPicture {
		in.f.send(b)
		return
	}
	if in.pic == nil {
		pic, err := in.f.startPicture()
		if err != nil {
			in.giveUp(err)
			in.f.send(b)
			return
		}
		in.pic = pic
	}
	if _, err := in.pic.in.Write(b); err != nil && in.f.ctx.Err() == nil {
		in.giveUp(err)
		in.f.send(b)
	}
}

func (in *intake) giveUp(err error) {
	slog.Warn("live TV: no picture for a channel without video", "channel", in.f.key, "err", err)
	in.plain = true
	in.close()
}

// close ends the picture once all of it has been sent.
func (in *intake) close() {
	if in.pic != nil {
		in.pic.in.Close()
		<-in.pic.done
		in.pic = nil
	}
}

// picture is an ffmpeg that adds one.
type picture struct {
	in   io.WriteCloser
	done chan struct{}
}

// drift is the logo's place at time t: from side to side and up and down, a
// pixel a frame, turning at the edges.
var drift = fmt.Sprintf("x='abs(mod(round(t*%[1]d)+floor((W-w)/2),2*(W-w))-(W-w))':y='abs(mod(round(t*%[1]d)+floor((H-h)/2),2*(H-h))-(H-h))'", pictureRate)

func (f *feed) startPicture() (*picture, error) {
	logo, err := f.s.channelLogo(f.ctx, f.key)
	if err != nil {
		return nil, err
	}
	rate := fmt.Sprint(pictureRate)
	cmd := exec.CommandContext(f.ctx, f.s.FFmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		// What arrives can't make ffmpeg open anything else.
		"-protocol_whitelist", "pipe", "-analyzeduration", "1000000", "-f", "mpegts", "-i", "pipe:0",
		"-protocol_whitelist", "file", "-f", "image2", "-pattern_type", "none", "-i", logo,
		// The frames are timed by the sound, so there are never more or fewer
		// than it needs: they start as a tiny drawing of it, painted over.
		"-filter_complex", "[0:a:0]aresample=async=1,showwaves=s=16x16:r="+rate+",scale=1280:720:flags=neighbor,format=yuv444p,"+
			"drawbox=c=0x121016:t=fill[back];[1:v]format=yuva444p[logo];"+
			"[back][logo]overlay=format=yuv444:"+drift+",format=yuv420p[v]",
		"-map", "[v]", "-map", "0:a:0", "-c:a", "copy",
		"-c:v", "libx264", "-preset", "veryfast", "-tune", "zerolatency", "-threads", "2", "-profile:v", "main",
		"-crf", "24", "-maxrate", "2M", "-bufsize", "4M", "-g", fmt.Sprint(2*pictureRate), "-sc_threshold", "0",
		"-f", "mpegts", "-flush_packets", "1", "pipe:1")
	cmd.WaitDelay = 5 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var said bytes.Buffer
	cmd.Stderr = &capped{b: &said}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	slog.Info("live TV: showing the logo of a channel without video", "channel", f.key)
	p := &picture{in: in, done: make(chan struct{})}
	safe.Go("live TV picture", func() {
		defer close(p.done)
		defer in.Close() // a write that's waiting fails
		buf, n := make([]byte, 64*tsPacket), 0
		for {
			m, err := out.Read(buf[n:])
			n += m
			if whole := n - n%tsPacket; whole > 0 {
				f.send(append([]byte(nil), buf[:whole]...))
				n = copy(buf, buf[whole:n])
			}
			if err != nil {
				break
			}
		}
		if err := cmd.Wait(); err != nil && f.ctx.Err() == nil {
			slog.Warn("live TV picture stopped", "channel", f.key, "err", err, "said", said.String())
		}
	})
	return p, nil
}

// capped keeps the start of what's written to it.
type capped struct{ b *bytes.Buffer }

func (c *capped) Write(p []byte) (int, error) {
	if room := 2048 - c.b.Len(); room > 0 {
		c.b.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// channelLogo is a file with the channel's logo, ready to be drawn: Wren TV's
// own when it has none, or none that can be had.
func (s *Service) channelLogo(ctx context.Context, channel string) (string, error) {
	dir := filepath.Join(s.dir, "logos")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if c := s.Channel(channel); c != nil && webURL(c.Logo) {
		sum := sha256.Sum256([]byte(c.Logo))
		path := filepath.Join(dir, hex.EncodeToString(sum[:12])+".png")
		st, err := os.Stat(path)
		if err == nil && time.Since(st.ModTime()) < logoKeep {
			return path, nil
		}
		ferr := s.fetchLogo(ctx, c.Logo, path)
		if ferr == nil || err == nil {
			return path, nil // the new one, or the old one again
		}
		slog.Info("live TV: a channel's logo couldn't be had", "channel", channel, "err", netReason(ferr))
	}
	path := filepath.Join(dir, "none.png")
	return path, writeFile(path, noLogo)
}

// writeFile puts a file in place whole, for those reading it meanwhile.
func writeFile(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "new-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

func (s *Service) fetchLogo(ctx context.Context, link, path string) error {
	ctx, cancel := context.WithTimeout(ctx, logoWait)
	defer cancel()
	resp, err := get(ctx, link, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, logoMax))
	if err != nil {
		return err
	}
	// ffmpeg reads more kinds of picture than Go does.
	cmd := exec.CommandContext(ctx, s.FFmpeg, "-hide_banner", "-loglevel", "error",
		"-protocol_whitelist", "pipe", "-i", "pipe:0", "-frames:v", "1",
		"-vf", fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease:flags=lanczos,format=rgba", logoWide, logoHigh),
		"-c:v", "png", "-f", "image2pipe", "pipe:1")
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("it isn't a picture ffmpeg can read: %w", err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		return err
	}
	var b bytes.Buffer
	if err := png.Encode(&b, readable(img)); err != nil {
		return err
	}
	return writeFile(path, b.Bytes())
}

// readable puts a light card behind a logo that is see-through and too dark to
// make out on the dark background.
func readable(img image.Image) image.Image {
	r := img.Bounds()
	var light, solid float64
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			a := float64(c.A) / 255
			solid += a
			light += a * (0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B))
		}
	}
	if solid == 0 || solid > 0.97*float64(r.Dx()*r.Dy()) || light/solid > 70 {
		return img
	}
	const pad = 24
	card := image.NewNRGBA(image.Rect(0, 0, r.Dx()+2*pad, r.Dy()+2*pad))
	draw.Draw(card, card.Bounds(), image.NewUniform(color.NRGBA{0xf7, 0xf1, 0xe8, 0xff}), image.Point{}, draw.Src)
	draw.Draw(card, r.Sub(r.Min).Add(image.Pt(pad, pad)), img, r.Min, draw.Over)
	return card
}
