//go:build unix

package markers

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/idle"
)

func TestAnalysisWaitsWhilePlaying(t *testing.T) {
	dir := t.TempDir()
	ff, ran := filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "ran")
	if err := os.WriteFile(ff, []byte("#!/bin/sh\ntouch '"+ran+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := New(nil, ff, func() bool { return true })
	a.Gate = &idle.Gate{Watching: func() bool { return true }}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	a.analyzeSeason(ctx, []*db.EpisodeFile{{Path: "a", Duration: 1200}, {Path: "b", Duration: 1200}})
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("ran ffmpeg while something was playing")
	}
}
