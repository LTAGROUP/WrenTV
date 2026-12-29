package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestStreamingDefaults(t *testing.T) {
	c, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if c.Streaming.Enabled {
		t.Fatal("streaming should be off until the owner enables it")
	}
	if s := c.Streaming; len(s.Addons)+len(s.Indexers)+len(s.NewsServers) != 0 {
		t.Fatalf("a new server should come with no sources: %+v", s)
	}

	t.Setenv("WRENTV_STREAMING", "true")
	if c, err = Load(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if !c.Streaming.Enabled {
		t.Fatal("WRENTV_STREAMING=true should enable it")
	}
}

// Servers set up when addons came built in have them in their file, and keep
// them, paused ones included.
func TestSavedAddonsAreKept(t *testing.T) {
	dir := t.TempDir()
	saved := "machine_id: m1\nstreaming:\n  enabled: true\n  addons:\n" +
		"    - name: one\n      url: https://one.example/manifest.json\n      enabled: true\n" +
		"    - name: two\n      url: https://two.example/manifest.json\n      enabled: false\n"
	if err := os.WriteFile(filepath.Join(dir, configFile), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	want := []AddonConfig{{Name: "one", URL: "https://one.example/manifest.json", Enabled: true}, {Name: "two", URL: "https://two.example/manifest.json"}}
	for range 2 { // as read, and as the server writes it back
		c, err := Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(c.Streaming.Addons, want) {
			t.Fatalf("addons = %+v", c.Streaming.Addons)
		}
		if err := c.Save(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLegacyRealDebridKeyCarriesOver(t *testing.T) {
	dir := t.TempDir()
	legacy := "torrents:\n  enabled: true\n  debrid:\n    service: realdebrid\n    api_key: rd-secret\n"
	if err := os.WriteFile(filepath.Join(dir, configFile), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Streaming.RealDebridKey != "rd-secret" {
		t.Fatalf("real-debrid key = %q", c.Streaming.RealDebridKey)
	}
	b, _ := os.ReadFile(filepath.Join(dir, configFile))
	if strings.Contains(string(b), "torrents:") {
		t.Fatal("legacy torrents section should be dropped on save")
	}
}
