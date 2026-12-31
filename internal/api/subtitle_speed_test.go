package api

import (
	"math"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/onlinesubs"
)

func TestFarFrom(t *testing.T) {
	for _, c := range []struct {
		at, duration float64
		n            int
	}{{200, 7200, 2}, {3600, 7200, 2}, {7000, 7200, 2}, {200, 1300, 0}, {200, 2700, 1}, {200, 0, 0}} {
		got := farFrom(c.at, c.duration)
		if len(got) != c.n {
			t.Errorf("%+v: %v", c, got)
		}
		for i, from := range got {
			mid := from + speechLength/2
			if from < 0 || mid > c.duration || math.Abs(mid-c.at) < onlinesubs.MinDrift {
				t.Errorf("%+v: %v", c, got)
			}
			if i > 0 && math.Abs(mid-c.at) > math.Abs(got[i-1]+speechLength/2-c.at) {
				t.Errorf("%+v: the nearer comes first: %v", c, got)
			}
		}
	}
}
