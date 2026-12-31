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
	if v, h := JudgeSpeech(cues, sp); v != Fits || h.Speed != 1 || math.Abs(h.Off) > 0.3 {
		t.Errorf("right one: %v %+v", v, h)
	}
	if v, h := JudgeSpeech(Shift(12).Apply(cues), sp); v != Fits || h.Speed != 1 || math.Abs(h.Off+12) > 0.3 {
		t.Errorf("moved: %v %+v", v, h)
	}
	if v, _ := JudgeSpeech(talk(9, 1500), sp); v == Fits {
		t.Error("another episode's taken as fitting")
	}
	if v, _ := JudgeSpeech(cues[:3], sp); v != Unsure {
		t.Errorf("no lines there: %v", v)
	}
}

// heardIn is how loud cues' speech is in a stretch of a noisy file.
func heardIn(cues []Cue, from, length float64, r *rand.Rand) Speech {
	sp := Speech{From: from, Bin: 0.1, Level: make([]float64, int(length*10))}
	for i := range sp.Level {
		sp.Level[i] = -45 + 4*r.NormFloat64()
	}
	for _, c := range cues {
		for i := max(int((c.Start-from)*10), 0); i < min(int((c.End-0.6-from)*10), len(sp.Level)); i++ {
			sp.Level[i] = -25 + 5*r.NormFloat64()
		}
	}
	return sp
}

var rates = []struct {
	name  string
	speed float64
}{
	{"same", 1}, {"24 on 23.976", 1.001}, {"23.976 on 24", 1 / 1.001},
	{"25 on 23.976", 25.025 / 24}, {"23.976 on 25", 24 / 25.025}, {"25 on 24", 25.0 / 24}, {"24 on 25", 24.0 / 25},
}

// A subtitle made for another frame rate is stretched to fit, by its words,
// by its timing alone, and by what's heard at two places in the film.
func TestFrameRates(t *testing.T) {
	inf := math.Inf(1)
	worst := func(al Alignment, sub, want []Cue) float64 {
		got, w := al.Apply(sub), 0.0
		if len(got) != len(want) {
			return inf
		}
		for i := range got {
			w = math.Max(w, math.Abs(got[i].Start-want[i].Start))
		}
		return w
	}
	for _, c := range rates {
		for seed := int64(1); seed <= 4; seed++ {
			ref := talk(seed, 6600)
			r := rand.New(rand.NewSource(seed))
			sub := Retime(1/c.speed, 0).Apply(ref)
			for i := range sub { // each release times its lines a little differently, from its own start
				j := (r.Float64() - 0.5) * 0.3
				sub[i].Start, sub[i].End = sub[i].Start+3+j, sub[i].End+3+j
			}
			for _, same := range []bool{true, false} {
				v, al := Judge(sub, ref, same, inf)
				if v != Fits || math.Abs(al.Speed()-c.speed) > 1e-6 || worst(al, sub, ref) > 0.5 {
					t.Errorf("%s, seed %d, same words %v: %v %s, off by %.1f", c.name, seed, same, v, al, worst(al, sub, ref))
				}
			}
			v1, a := JudgeSpeech(sub, heardIn(ref, 600, 240, r))
			v2, b := JudgeSpeech(sub, heardIn(ref, 5400, 240, r))
			al, ok := Drift(a, b)
			if v1 != Fits || v2 != Fits || !ok || math.Abs(al.Speed()-c.speed) > 1e-6 || worst(al, sub, ref) > 0.6 {
				t.Errorf("%s, seed %d, by ear: %v %v %+v %+v: %v %s, off by %.1f", c.name, seed, v1, v2, a, b, ok, al, worst(al, sub, ref))
			}
		}
	}
	// Another film's isn't stretched until it fits.
	r := rand.New(rand.NewSource(9))
	for seed := int64(1); seed <= 12; seed++ {
		ref, other := talk(seed, 6600), talk(seed+50, 6600)
		for _, same := range []bool{true, false} {
			if v, al := Judge(other, ref, same, inf); v == Fits {
				t.Errorf("another film's fits: %s", al)
			}
		}
		if v, h := JudgeSpeech(other, heardIn(ref, 600, 240, r)); v == Fits {
			t.Errorf("another film's fits by ear: %+v", h)
		}
	}
}

// A film can have cuts as well as another speed.
func TestFrameRateWithCuts(t *testing.T) {
	ref, sub := episode(4)
	for _, c := range rates {
		slow := Retime(1/c.speed, 0).Apply(sub)
		al := Align(slow, ref, true, math.Inf(1))
		if math.Abs(al.Speed()-c.speed) > 1e-6 {
			t.Errorf("%s: %s", c.name, al)
		}
		for _, at := range []float64{200, 700, 1100, 1600, 2300} {
			if off := al.Offset(at - offAt(at)); math.Abs(off-offAt(at)) > 0.5 {
				t.Errorf("%s: at %.0f moved %.1f, not %.1f", c.name, at, off, offAt(at))
			}
		}
	}
	if _, ok := Drift(Heard{600, 1, 0}, Heard{5400, 1, -20}); ok {
		t.Error("a 20-second cut taken for a speed")
	}
}
