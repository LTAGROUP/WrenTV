package livetv

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/safe"
)

// remuxer repackages a plain MPEG-TS channel as live HLS for players that
// can't read a raw TS stream (AVPlayer). Video is copied; audio becomes AAC,
// since broadcast MP2 audio doesn't play on Apple devices.
type remuxer struct {
	ffmpeg string
	dir    string

	once sync.Once
	err  error
	done chan struct{}
}

const (
	// Many providers send a channel in bursts: ten seconds or so at once, then
	// nothing until the next. A player close to the newest video runs dry in
	// between, so it's kept this many seconds behind.
	liveCushion = 20
	// How many two-second segments stay available: about a minute.
	liveSegments = 30
)

var targetDuration = regexp.MustCompile(`(?m)^#EXT-X-TARGETDURATION:(\d+)`)

// cushioned tells players how far behind the newest video to play. With less
// than that there yet they start at the oldest, so a channel starts no later
// and the cushion fills while it plays.
func cushioned(playlist []byte) []byte {
	head := []byte("#EXTM3U\n")
	if !bytes.HasPrefix(playlist, head) {
		return playlist
	}
	back := liveCushion
	if m := targetDuration.FindSubmatch(playlist); m != nil {
		// HLS allows no less than three segments.
		if n, err := strconv.Atoi(string(m[1])); err == nil {
			back = max(back, 3*n)
		}
	}
	tags := fmt.Sprintf("#EXT-X-SERVER-CONTROL:HOLD-BACK=%d.0\n#EXT-X-START:TIME-OFFSET=-%d.0\n", back, back)
	return append(append(head, tags...), playlist[len(head):]...)
}

const discontinuity = "#EXT-X-DISCONTINUITY"

var (
	discontinuitySequence = regexp.MustCompile(`(?m)^` + discontinuity + `-SEQUENCE:(\d+)`)
	channelStart          = regexp.MustCompile(`(?m)^#EXT-X-MEDIA-SEQUENCE:0\s*$`)
)

// withoutLeadingBreaks tidies the discontinuities before the first segment.
// ffmpeg opens a channel with two, one for discont_start and one for
// append_list, which Apple's players may refuse. At the start of the channel
// there is nothing to break from, so none stay; later on, one that has moved up
// to the front still tells a player that's behind about a restart.
func withoutLeadingBreaks(playlist []byte) []byte {
	var head []byte
	breaks, rest := 0, playlist
	for len(rest) > 0 {
		line := rest
		if i := bytes.IndexByte(rest, '\n'); i >= 0 {
			line = rest[:i+1]
		}
		text := bytes.TrimSpace(line)
		if bytes.HasPrefix(text, []byte("#EXTINF")) || (len(text) > 0 && text[0] != '#') {
			break // the first segment
		}
		if string(text) == discontinuity {
			breaks++
		} else {
			head = append(head, line...)
		}
		rest = rest[len(line):]
	}
	keep := 1
	if channelStart.Match(head) {
		keep = 0
	}
	if breaks <= keep {
		return playlist
	}
	// An ffmpeg that numbers its discontinuities counted the dropped ones too.
	if m := discontinuitySequence.FindSubmatchIndex(head); m != nil {
		if n, err := strconv.Atoi(string(head[m[2]:m[3]])); err == nil {
			head = append(strconv.AppendInt(head[:m[2]:m[2]], int64(n+breaks-keep), 10), head[m[3]:]...)
		}
	}
	if keep == 1 {
		head = append(head, discontinuity+"\n"...)
	}
	return append(head, rest...)
}

var segName = regexp.MustCompile(`^seg\d+\.ts$`)

// start runs ffmpeg for the session's lifetime, starting it again if it
// exits; it stops when the session does.
func (m *remuxer) start(x *Session) {
	m.once.Do(func() {
		m.done = make(chan struct{})
		if err := os.MkdirAll(m.dir, 0o755); err != nil {
			m.err = err
			close(m.done)
			return
		}
		safe.Go("live TV remux", func() {
			defer func() {
				close(m.done)
				os.RemoveAll(m.dir)
			}()
			for try := 0; try < len(retryDelays); try++ {
				select {
				case <-x.ctx.Done():
					return
				case <-time.After(retryDelays[try]):
				}
				began := time.Now()
				fed, err := m.run(x)
				if x.ctx.Err() != nil {
					return
				}
				slog.Warn("live TV remux stopped", "channel", x.ChannelID, "err", err)
				if !fed {
					return // no provider answers, or ffmpeg can't start
				}
				if time.Since(began) >= healthyAfter {
					try = -1
				}
			}
		})
	})
}

// run is one ffmpeg, reading the channel's shared upstream. fed says it got
// any of the stream.
func (m *remuxer) run(x *Session) (fed bool, err error) {
	cmd := exec.CommandContext(x.ctx, m.ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		// What arrives can't make ffmpeg open anything else.
		"-protocol_whitelist", "pipe",
		"-i", "pipe:0",
		"-map", "0:v:0?", "-map", "0:a:0?",
		"-c:v", "copy", "-c:a", "aac", "-b:a", "192k", "-ac", "2",
		// Providers' audio times are often a millisecond out here and there.
		// With no video to follow, AVPlayer trims the sound to match them,
		// several times a second. This makes the times follow the sound, and
		// still fills or cuts when they differ by more than a tenth of a second.
		"-af", "aresample=async=1",
		"-f", "hls", "-hls_time", "2", "-hls_list_size", strconv.Itoa(liveSegments),
		// append_list: a restart carries the playlist on.
		"-hls_flags", "delete_segments+omit_endlist+independent_segments+append_list+discont_start",
		"-hls_segment_filename", filepath.Join(m.dir, "seg%05d.ts"),
		filepath.Join(m.dir, "index.m3u8"))
	cmd.WaitDelay = 5 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return false, err
	}
	sub := x.svc.subscribe(x.ChannelID, x.cands)
	defer sub.leave()
	// Nothing to start ffmpeg for until the channel answers.
	first, ok := sub.next(x.ctx.Done())
	if !ok {
		if x.ctx.Err() != nil {
			return false, x.ctx.Err()
		}
		return false, sub.failure()
	}
	if err := cmd.Start(); err != nil {
		return false, err
	}
	exited := make(chan struct{})
	safe.Go("live TV remux input", func() {
		defer in.Close()
		b, ok := first, true
		for ok {
			if _, err := in.Write(b); err != nil {
				return
			}
			b, ok = sub.next(exited)
		}
	})
	err = cmd.Wait()
	close(exited)
	return true, err
}

// serve answers hls/index.m3u8 and hls/segNNNNN.ts.
func (m *remuxer) serve(ctx context.Context, x *Session, w http.ResponseWriter, r *http.Request, name string) {
	m.start(x)
	if m.err != nil {
		http.Error(w, "couldn't start the channel: "+m.err.Error(), http.StatusBadGateway)
		return
	}
	switch {
	case name == "index.m3u8":
		// The first playlist appears once ffmpeg has a couple of segments.
		path := filepath.Join(m.dir, name)
		deadline := time.Now().Add(25 * time.Second)
		for {
			if _, err := os.Stat(path); err == nil {
				break
			}
			select {
			case <-m.done:
				http.Error(w, "the channel didn't answer", http.StatusBadGateway)
				return
			case <-ctx.Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
			if time.Now().After(deadline) {
				http.Error(w, "the channel is taking too long to start", http.StatusGatewayTimeout)
				return
			}
		}
		body, err := os.ReadFile(path)
		if err != nil {
			http.Error(w, "the channel stopped", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(cushioned(withoutLeadingBreaks(body)))
	case segName.MatchString(name):
		w.Header().Set("Content-Type", "video/mp2t")
		http.ServeFile(w, r, filepath.Join(m.dir, name))
	default:
		http.NotFound(w, r)
	}
}
