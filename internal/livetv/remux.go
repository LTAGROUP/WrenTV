package livetv

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
		"-f", "hls", "-hls_time", "2", "-hls_list_size", "8",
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
	var first []byte
	select {
	case <-x.ctx.Done():
		return false, x.ctx.Err()
	case b, ok := <-sub.ch:
		if !ok {
			return false, sub.failure()
		}
		first = b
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
			select {
			case b, ok = <-sub.ch:
			case <-exited:
				return
			}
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
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, path)
	case segName.MatchString(name):
		w.Header().Set("Content-Type", "video/mp2t")
		http.ServeFile(w, r, filepath.Join(m.dir, name))
	default:
		http.NotFound(w, r)
	}
}
