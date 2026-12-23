package api

import (
	"testing"

	"github.com/LTAGROUP/wrentv/internal/config"
)

// Arranging channels regroups without fetching; leaving the fields out, as
// older pages do, keeps what's saved.
func TestApplyLiveTVArrangement(t *testing.T) {
	c := &config.LiveTVConfig{}
	hidden, top, guide := []string{"a"}, []string{"b"}, map[string]string{"c": "x", "d": ""}
	refetch, regroup, err := applyLiveTV(c, &liveTVPatch{HiddenChannels: &hidden, TopChannels: &top, GuideMap: &guide})
	if err != nil || refetch || !regroup {
		t.Fatal(refetch, regroup, err)
	}
	if len(c.GuideMap) != 1 || c.GuideMap["c"] != "x" {
		t.Errorf("guide map: %v", c.GuideMap)
	}
	if _, regroup, _ = applyLiveTV(c, &liveTVPatch{}); regroup || len(c.HiddenChannels) != 1 || len(c.TopChannels) != 1 {
		t.Errorf("an empty patch changed things: %+v", c)
	}
}
