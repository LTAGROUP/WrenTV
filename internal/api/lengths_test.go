package api

import (
	"testing"

	"github.com/LTAGROUP/wrentv/internal/db"
)

func TestAgreedLength(t *testing.T) {
	ep := 42*60 + 17.0
	for _, c := range []struct {
		lengths []float64
		agreed  float64
		off     []bool
	}{
		{[]float64{ep, ep + 2, ep + 45}, ep + 2, []bool{false, false, true}}, // an ad in front
		{[]float64{ep, ep + 40}, ep, []bool{false, true}},                    // two: the shorter
		{[]float64{ep, ep + 8}, ep, []bool{false, false}},                    // within the slack
		{[]float64{ep, 0, ep - 300, ep + 1}, ep, []bool{false, false, true, false}},
		{[]float64{ep}, 0, []bool{false}}, // nothing to compare
	} {
		a := agreedLength(c.lengths)
		if a != c.agreed {
			t.Errorf("%v: agreed %v, want %v", c.lengths, a, c.agreed)
		}
		for i, l := range c.lengths {
			if offLength(l, a) != c.off[i] {
				t.Errorf("%v: %v off = %v", c.lengths, l, !c.off[i])
			}
		}
	}
}

// A fake file posted under a film's name is far too short to be it, and
// mustn't count when the real versions are compared.
func TestCouldBe(t *testing.T) {
	film := &db.Item{Kind: "movie", RuntimeMin: 110}
	episode := &db.Item{Kind: "episode", RuntimeMin: 60}
	for _, c := range []struct {
		it     *db.Item
		length float64
		want   bool
	}{
		{film, 6698, true},
		{film, 24*60 + 22, false},
		{film, 0, true}, // not measured yet
		{&db.Item{Kind: "movie"}, 100, true},
		{episode, 42 * 60, true},
		{episode, 5 * 60, false},
	} {
		if got := couldBe(c.it, c.length); got != c.want {
			t.Errorf("%s of %d min, %v s: %v", c.it.Kind, c.it.RuntimeMin, c.length, got)
		}
	}
}
