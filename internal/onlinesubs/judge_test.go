package onlinesubs

import (
	"math"
	"math/rand"
	"strings"
	"testing"
)

// talk is made-up dialogue: cues from 0 to length with gaps between them.
func talk(seed int64, length float64) []Cue {
	r := rand.New(rand.NewSource(seed))
	words := strings.Fields("station money truth city storm keys listen always never believe chance leave night told know mother father river gun door window")
	var out []Cue
	for t := 5.0; t < length; {
		d := 1 + 2.5*r.Float64()
		var line []string
		for range 4 + r.Intn(4) {
			line = append(line, words[r.Intn(len(words))])
		}
		out = append(out, Cue{t, t + d, strings.Join(line, " ")})
		t += d + []float64{0.1, 0.4, 1, 3, 8}[r.Intn(5)]
	}
	return out
}

func TestJudge(t *testing.T) {
	ref, other := talk(1, 3000), talk(2, 3000)
	inf := math.Inf(1)
	moved := Shift(-7).Apply(ref)
	if v, al := Judge(moved, ref, true, inf); v != Fits || math.Abs(al.Offset(500)-7) > 0.3 {
		t.Errorf("same words, moved: %v %s", v, al)
	}
	if v, _ := Judge(moved, ref, false, inf); v != Fits {
		t.Errorf("another language, moved: %v", v)
	}
	if v, _ := Judge(other, ref, true, inf); v != Wrong {
		t.Errorf("another episode: %v", v)
	}
	if v, _ := Judge(other, ref, true, 60); v != Unsure {
		t.Errorf("a minute isn't enough to call it wrong: %v", v)
	}
	if v, _ := Judge(other, nil, true, 0); v != Unsure {
		t.Errorf("nothing read yet: %v", v)
	}
}

func TestJudgeSpeech(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	cues := talk(1, 1500)
	sp := Speech{From: 600, Bin: 0.1, Level: make([]float64, 2400)}
	for i := range sp.Level {
		sp.Level[i] = -45 + 4*r.NormFloat64()
		at := sp.From + float64(i)*sp.Bin
		for _, c := range cues {
			if at >= c.Start && at < c.End-0.6 {
				sp.Level[i] = -25 + 5*r.NormFloat64()
			}
		}
	}
	if v, off := JudgeSpeech(cues, sp); v != Fits || off != 0 {
		t.Errorf("right one: %v %+.1f", v, off)
	}
	if v, off := JudgeSpeech(Shift(12).Apply(cues), sp); v != Fits || math.Abs(off+12) > 0.3 {
		t.Errorf("moved: %v %+.1f", v, off)
	}
	if v, _ := JudgeSpeech(talk(9, 1500), sp); v == Fits {
		t.Error("another episode's taken as fitting")
	}
	if v, _ := JudgeSpeech(cues[:3], sp); v != Unsure {
		t.Errorf("no lines there: %v", v)
	}
}
