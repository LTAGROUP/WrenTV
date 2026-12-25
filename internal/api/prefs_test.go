package api

import (
	"context"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
)

// The server's languages are for viewers who never saved preferences. One
// who turned subtitles off must not get them back.
func TestServerLanguagesDontOverrideChoices(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	u := &db.User{Username: "u", AllowDownloads: -1, MaxStreams: -1, MaxDownloads: -1}
	if err := d.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.Playback.AudioLanguage, cfg.Playback.SubtitleLanguage = "fr", "es"
	s := &Server{Cfg: cfg, DB: d}

	p, err := s.playPrefs(ctx, u.ID)
	if err != nil || p.AudioLanguage != "fr" || p.SubtitleLanguage != "es" {
		t.Fatalf("nothing saved: audio %q, subtitles %q, %v", p.AudioLanguage, p.SubtitleLanguage, err)
	}
	p.AudioLanguage, p.SubtitleLanguage = "", ""
	if err := d.SetPrefs(ctx, u.ID, p); err != nil {
		t.Fatal(err)
	}
	if p, err = s.playPrefs(ctx, u.ID); err != nil || p.AudioLanguage != "" || p.SubtitleLanguage != "" {
		t.Fatalf("both turned off: audio %q, subtitles %q, %v", p.AudioLanguage, p.SubtitleLanguage, err)
	}
}
