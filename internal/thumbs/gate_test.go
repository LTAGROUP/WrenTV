//go:build unix

package thumbs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/idle"
)

// Frames wait while something plays, until a viewer asks for one, and are cut
// at low priority.
func TestHeldWhilePlayingUnlessAskedFor(t *testing.T) {
	old := gateCheck
	gateCheck = 10 * time.Millisecond
	t.Cleanup(func() { gateCheck = old })
	dir := t.TempDir()
	ff := filepath.Join(dir, "ffmpeg")
	// The stand-in notes its niceness and writes its last argument.
	script := "#!/bin/sh\nfor out; do :; done\nps -o nice= -p $$ >> '" + dir + "/nice'\necho x > \"$out\"\n"
	if err := os.WriteFile(ff, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m := New(filepath.Join(dir, "thumbs"), ff)
	m.Gate = &idle.Gate{Watching: func() bool { return true }}
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			m.mu.Lock()
			n := len(m.running)
			m.mu.Unlock()
			if n == 0 {
				return
			}
		}
	}()
	m.Start(ctx, Job{FileID: "f", Input: "x", Duration: 60})
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(m.Frame("f", 0)); err == nil {
		t.Fatal("made a frame while something was playing")
	}
	m.Nearest("f", 0)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if mf, ok := m.read(m.dir("f")); ok && mf.Done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("asked for, and still not made")
		}
		time.Sleep(20 * time.Millisecond)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "nice"))
	if f := strings.Fields(string(b)); len(f) == 0 || f[len(f)-1] != "10" {
		t.Errorf("niceness %q", b)
	}
}
