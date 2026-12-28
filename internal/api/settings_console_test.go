package api

import (
	"context"
	"errors"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
)

func TestTitleLanguageSetting(t *testing.T) {
	c := &config.Config{}
	c.Metadata.Language = "en-US"
	set := func(v string) error { return (&opsPatch{MetadataLanguage: &v}).apply(c) }
	if err := set("fr-FR"); err != nil || c.Metadata.Language != "fr-FR" || opsSettingsFrom(c).MetadataLanguage != "fr-FR" {
		t.Fatalf("language not saved: %q %v", c.Metadata.Language, err)
	}
	var fe *fieldError
	if err := set("french"); !errors.As(err, &fe) || fe.Field != "metadataLanguage" || c.Metadata.Language != "fr-FR" {
		t.Fatalf("a word that isn't a language code should be refused against its field: %v", err)
	}
}

func TestThumbnailLimit(t *testing.T) {
	s := &Server{Cfg: &config.Config{}}
	if got := s.thumbCapGB(); got != 5 {
		t.Fatalf("default = %v", got)
	}
	s.Cfg.Storage.ThumbMaxGB = 0.5
	if got := s.thumbCapGB(); got != 0.5 {
		t.Fatalf("set = %v", got)
	}
}

func TestServerAudioLanguageForViewersWhoHaveNotChosen(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	ctx := context.Background()
	u := &db.User{Username: "viewer", DisplayName: "Viewer"}
	if err := d.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	s := &Server{DB: d, Cfg: &config.Config{}}
	s.Cfg.Playback.AudioLanguage = "fr"
	if p, _ := s.playPrefs(ctx, u.ID); p.AudioLanguage != "fr" {
		t.Fatalf("a viewer who never chose got %q, want the server's language", p.AudioLanguage)
	}
	own := db.DefaultPrefs()
	own.AudioLanguage = "de"
	if err := d.SetPrefs(ctx, u.ID, own); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.playPrefs(ctx, u.ID); p.AudioLanguage != "de" {
		t.Fatalf("the viewer's own choice was replaced by %q", p.AudioLanguage)
	}
}

func TestPlayFirstSetting(t *testing.T) {
	o := opsServer(t)
	get := func() any {
		return o.json(t, 200, "GET", "/api/admin/settings", nil)["streaming"].(map[string]any)["playFirst"]
	}
	set := func(k string, v any) int {
		code, _ := o.call("PATCH", "/api/admin/settings", map[string]any{"streaming": map[string]any{k: v}})
		return code
	}
	for _, c := range []struct {
		key  string
		v    any
		want string
	}{{"playFirst", "debrid", "debrid"}, {"usenet", true, "usenet"}, {"playFirst", "best", "best"}, {"usenet", false, "best"}, {"playFirst", "usenet", "usenet"}} {
		if code := set(c.key, c.v); code != 200 || get() != c.want {
			t.Fatalf("%s=%v: %d, %v", c.key, c.v, code, get())
		}
	}
	if code := set("playFirst", "torrents"); code != 400 {
		t.Fatal(code)
	}
}

func TestSubtitleSiteOrderSetting(t *testing.T) {
	o := opsServer(t)
	get := func() any {
		return o.json(t, 200, "GET", "/api/admin/settings", nil)["subtitles"].(map[string]any)["first"]
	}
	if get() != "best" {
		t.Fatalf("to begin with: %v", get())
	}
	for _, v := range []string{"subdl", "opensubtitles", "best"} {
		if code, _ := o.call("PATCH", "/api/admin/settings", map[string]any{"subtitles": map[string]any{"first": v}}); code != 200 || get() != v {
			t.Fatalf("%s: %d, %v", v, code, get())
		}
	}
	if code, _ := o.call("PATCH", "/api/admin/settings", map[string]any{"subtitles": map[string]any{"first": "addic7ed"}}); code != 400 {
		t.Fatal(code)
	}
}
