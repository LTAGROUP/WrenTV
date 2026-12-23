package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
)

// A session's id plays the stream, so no key may learn one, and a key can't
// reach the backups or the older integration key by a side door.
func TestAPIKeysLearnNothingThatOutlivesThem(t *testing.T) {
	o := opsServer(t)
	secret := o.json(t, 201, "POST", "/api/admin/apikeys", map[string]any{"name": "k", "scope": "full"})["secret"].(string)
	const sid = "0123456789abcdef0123456789abcdef"
	if err := o.s.DB.AddEvents(t.Context(), []db.ServerEvent{{At: db.Now(), Level: "info", Area: "playback", Kind: "play.ready", Message: "Ready.", SessionID: sid}}); err != nil {
		t.Fatal(err)
	}
	if _, out := o.call("GET", "/api/admin/events", nil); !strings.Contains(string(out), sid) {
		t.Fatal("the owner should see it")
	}
	if _, out := o.call("GET", "/api/admin/events", nil, "X-Api-Key", secret); strings.Contains(string(out), sid) || !strings.Contains(string(out), `"s-`) {
		t.Fatal(string(out))
	}
	if err := o.s.Cfg.Update(func(c *config.Config) error { c.IntegrationKey = "wtv_LASTING"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, out := o.call("GET", "/api/admin/settings", nil, "X-Api-Key", secret); strings.Contains(string(out), "LASTING") {
		t.Fatal("integration key given to an API key")
	}
	if code, _ := o.call("PATCH", "/api/admin/settings", map[string]any{"backup": map[string]any{"keep": 1}}, "X-Api-Key", secret); code != 403 {
		t.Fatal("changed how backups are kept", code)
	}
	if code, _ := o.call("POST", "/api/admin/maintenance/backup/run", nil, "X-Api-Key", secret); code != 403 {
		t.Fatal("made a backup", code)
	}
}

func TestIndexerKeyStaysWithItsSite(t *testing.T) {
	c := &config.StreamingConfig{Indexers: []config.IndexerConfig{{Name: "Geek", URL: "https://api.nzbgeek.info/api", APIKey: "k1"},
		{Name: "Home", URL: "http://192.168.1.5/api", APIKey: "k2"}}}
	for name, u := range map[string]string{"Geek": "https://elsewhere.example/api", "Home": "http://10.9.1.5/api"} {
		ixs := []indexerPatch{{IndexerConfig: config.IndexerConfig{Name: name, URL: u}}}
		if got, _, err := usenetFromPatch(c, &ixs, nil); err == nil {
			t.Fatalf("%s: moved with key %q", name, got[0].APIKey)
		}
	}
}

func TestDefaultRowRulesStick(t *testing.T) {
	def := []db.LayoutEntry{{Type: "row", Ref: "xmas", Options: &db.RowOptions{Schedule: &db.RowSchedule{From: "12-01", Until: "12-31"}}}}
	own := []db.LayoutEntry{{Type: "row", Ref: "xmas", Options: &db.RowOptions{Title: "Mine"}}}
	if got := underDefault(own, def, "u")[0].Options; got.Schedule == nil || got.Title != "Mine" {
		t.Fatalf("%+v", got)
	}
}

func TestCredentialsInPathsStayOutOfTheLog(t *testing.T) {
	r := httptest.NewRequest("GET", "/stream/0123456789abcdef/master.m3u8", nil)
	if p := loggedPath(r); strings.Contains(p, "0123") {
		t.Fatal(p)
	}
}
