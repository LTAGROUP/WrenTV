package livetv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
)

func names(s *Service) string {
	var got []string
	for _, c := range s.visible {
		got = append(got, c.Number+" "+c.Name)
	}
	return strings.Join(got, "|")
}

// A hidden channel leaves the list; top channels come first and keep their numbers.
func TestHideAndTopChannels(t *testing.T) {
	pl, _ := ParseM3U(strings.NewReader(playlist), "src")
	s := &Service{cfg: &config.Config{}, all: pl.Channels, guide: Guide{}}
	s.cfg.LiveTV.HiddenChannels = []string{pl.Channels[0].ID}
	s.cfg.LiveTV.TopChannels = []string{pl.Channels[1].ID}
	s.number()
	if got := names(s); got != "5 Sky News|1 No Group" {
		t.Errorf("got %q", got)
	}
	rows := s.Arrange()
	if len(rows) != 3 || !rows[0].Top || !rows[2].Hidden || rows[2].Number != "" {
		t.Errorf("arranged: %+v", rows)
	}
}

// A hand match gives a channel the picked entry, and leaves it with the
// channel that already matched it by name.
func TestGuideMatchedByHand(t *testing.T) {
	file := filepath.Join(t.TempDir(), "guide-x.xml")
	if err := os.WriteFile(file, []byte(xmltv), 0o644); err != nil {
		t.Fatal(err)
	}
	pl, _ := ParseM3U(strings.NewReader(playlist), "src")
	other := pl.Channels[2]
	from := time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC)
	g := Guide{}
	if err := parseGuide(file, pl.Channels, map[string]string{other.ID: "skynews"}, from, from.Add(48*time.Hour), g, map[string]string{}); err != nil {
		t.Fatal(err)
	}
	if len(g[other.ID]) != 1 || len(g[pl.Channels[1].ID]) != 1 {
		t.Errorf("mapped %d, by name %d", len(g[other.ID]), len(g[pl.Channels[1].ID]))
	}
	s := &Service{dir: filepath.Dir(file)}
	found := s.GuideChannels("sky", 10)
	if len(found) != 1 || found[0].ID != "skynews" || found[0].Name != "Sky News HD" {
		t.Errorf("found %+v", found)
	}
}
