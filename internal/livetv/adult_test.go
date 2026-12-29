package livetv

import (
	"testing"

	"github.com/LTAGROUP/wrentv/internal/config"
)

func TestAdultChannels(t *testing.T) {
	for _, c := range []struct {
		ch   Channel
		want bool
	}{
		{Channel{Name: "One", Group: "XXX"}, true},
		{Channel{Name: "One", Group: "For Adults"}, true},
		{Channel{Name: "One", Group: "VIP (18+)"}, true},
		{Channel{Name: "Playboy TV HD", Group: "Entertainment"}, true},
		{Channel{Name: "One", adult: true}, true},
		{Channel{Name: "Adult Swim", Group: "Comedy"}, false},
		{Channel{Name: "Adult Contemporary", Group: "Music"}, false},
		{Channel{Name: "ESPN", Group: "Sports"}, false},
		{Channel{Name: "Channel 180", Group: "UK 2018+"}, false},
	} {
		if got := c.ch.isAdult(); got != c.want {
			t.Errorf("%+v: %v", c.ch, got)
		}
	}
	if c := parseExtinf(`#EXTINF:-1 tvg-id="a" adult="1" group-title="X",Name`); !c.adult {
		t.Error("attribute")
	}

	cfg := &config.Config{}
	s := New(cfg, t.TempDir())
	s.all = []*Channel{{ID: "a", Name: "News"}, {ID: "b", Name: "One", Group: "XXX"}}
	s.Regroup()
	if len(s.visible) != 1 || len(s.Groups()) != 1 || len(s.Arrange()) != 1 {
		t.Fatal("off: still listed")
	}
	cfg.Metadata.AllowAdult = true
	s.Regroup()
	if len(s.visible) != 2 || len(s.Groups()) != 2 || len(s.Arrange()) != 2 {
		t.Fatal("on: missing")
	}
}
