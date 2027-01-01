package mdblist

import (
	"encoding/json"
	"testing"
)

func TestPercent(t *testing.T) {
	for in, want := range map[string]Percent{`41.5`: 41.5, `"41.50"`: 41.5, `""`: 0, `null`: 0} {
		var p Playback
		if err := json.Unmarshal([]byte(`{"progress":`+in+`}`), &p); err != nil || p.Progress != want {
			t.Errorf("%s: got %v, %v; want %v", in, p.Progress, err, want)
		}
	}
	var p Playback
	if err := json.Unmarshal([]byte(`{"progress":"half"}`), &p); err == nil {
		t.Error("took a progress that isn't a number")
	}
}
