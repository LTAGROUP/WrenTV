package onlinesubs

import (
	"errors"
	"math"
	"net/http"
)

// Verdict is whether a subtitle fits the file it's shown with.
type Verdict int

const (
	Unsure Verdict = iota // too little to go by
	Fits
	Wrong
)

// Judge says whether sub belongs to the file ref was timed for, and how to
// move it if so. refEnd is how far into the file ref has been read, as for
// Align. It only says Wrong with enough of both to be sure.
func Judge(sub, ref []Cue, sameLang bool, refEnd float64) (Verdict, Alignment) {
	al := Align(sub, ref, sameLang, refEnd)
	whole := math.IsInf(refEnd, 1)
	end := refEnd
	if len(ref) > 0 && whole {
		end = ref[len(ref)-1].End
	}
	count := func(cs []Cue) (n int) {
		for _, c := range cs {
			if c.Start < end {
				n++
			}
		}
		return n
	}
	nSub, nRef := count(sub), count(ref)
	if al.OK() {
		// A stretch matched by chance covers little of what was read.
		starts := al.Apply(sub)
		near, j := 0, 0
		for _, r := range ref {
			if r.Start >= end {
				break
			}
			for j < len(starts) && starts[j].Start < r.Start-1 {
				j++
			}
			if j < len(starts) && starts[j].Start <= r.Start+1 {
				near++
			}
		}
		if nRef > 0 && float64(near) >= 0.4*float64(nRef) {
			return Fits, al
		}
	}
	// Timing alone needs a few minutes on either side of what it matches.
	if nRef >= 60 && nSub >= 40 && end >= 300+2*Reach || whole && nRef >= 40 && nSub >= 20 {
		return Wrong, Alignment{}
	}
	return Unsure, al
}

// Speech is how loud the voices in a stretch of a file are: Level holds a
// loudness in decibels for every Bin seconds from From.
type Speech struct {
	From, Bin float64
	Level     []float64
}

// speechReach is how far either way a subtitle is moved to fit speech.
const speechReach = 45.0

// Shift moves every cue by the same amount.
func Shift(off float64) Alignment { return Alignment{stretches: []stretch{{0, math.Inf(1), off}}} }

// JudgeSpeech says whether sub's lines come when someone is speaking, for a
// file with no text track of its own, and the shift that fits best. Music
// and effects blur this, so a middling match is Unsure.
func JudgeSpeech(sub []Cue, sp Speech) (Verdict, float64) {
	n := len(sp.Level)
	if n == 0 || sp.Bin <= 0 {
		return Unsure, 0
	}
	length := float64(n) * sp.Bin
	reach := int(speechReach / sp.Bin)
	// Where lines are shown, from reach before the stretch to reach after.
	shown := make([]float64, n+2*reach)
	lines := 0
	for _, c := range sub {
		a, z := c.Start-sp.From+speechReach, math.Min(c.End, c.Start+6)-sp.From+speechReach
		if z <= 0 || a >= length+2*speechReach {
			continue
		}
		if c.Start >= sp.From && c.Start < sp.From+length {
			lines++
		}
		for i := max(int(a/sp.Bin), 0); i < min(int(z/sp.Bin)+1, len(shown)); i++ {
			shown[i] = 1
		}
	}
	if lines < 20 {
		return Unsure, 0
	}
	// Loudness against its surroundings, so a loud scene isn't all speech.
	level := make([]float64, n)
	sum := make([]float64, n+1)
	for i, v := range sp.Level {
		sum[i+1] = sum[i] + math.Max(v, -60)
	}
	half := int(15 / sp.Bin)
	mean, sq := 0.0, 0.0
	for i := range level {
		lo, hi := max(i-half, 0), min(i+half+1, n)
		level[i] = math.Max(-20, math.Min(20, math.Max(sp.Level[i], -60)-(sum[hi]-sum[lo])/float64(hi-lo)))
		mean += level[i]
	}
	mean /= float64(n)
	for i := range level {
		level[i] -= mean
		sq += level[i] * level[i]
	}
	if sq == 0 {
		return Unsure, 0
	}
	// Moving the subtitle by off puts shown[i+reach-off] at i.
	scores := make([]float64, 2*reach+1)
	best := 0
	for k := range scores {
		off := k - reach
		dot, on := 0.0, 0.0
		for i := range level {
			if shown[i+reach-off] > 0 {
				dot += level[i]
				on++
			}
		}
		p := on / float64(n)
		if spread := float64(n) * p * (1 - p); spread > 0 {
			scores[k] = dot / math.Sqrt(sq*spread)
		}
		if scores[k] > scores[best] {
			best = k
		}
	}
	rival := 0.0
	for k, v := range scores {
		if math.Abs(float64(k-best))*sp.Bin > 3 {
			rival = math.Max(rival, v)
		}
	}
	switch top := scores[best]; {
	case top >= 0.3 && top >= 1.3*rival:
		off := float64(best-reach)*sp.Bin + startsOff(sub, sp, level, float64(best-reach)*sp.Bin)
		// Within the slack lines are timed with, it's left as it was made.
		if math.Abs(off) < 0.4 {
			off = 0
		}
		return Fits, off
	case top < 0.2 && lines >= 30:
		return Wrong, 0
	}
	return Unsure, 0
}

// startsOff refines a shift found by where lines are shown: they stay up
// after the words end, which pulls it early, but start with the words.
func startsOff(sub []Cue, sp Speech, level []float64, off float64) float64 {
	const around = 1.5
	n := int(around / sp.Bin)
	side := int(0.4 / sp.Bin)
	sum := make([]float64, len(level)+1)
	for i, v := range level {
		sum[i+1] = sum[i] + v
	}
	best, bestScore := 0, math.Inf(-1)
	for k := -n; k <= n; k++ {
		score := 0.0
		for _, c := range sub {
			i := int(math.Round((c.Start+off-sp.From)/sp.Bin)) + k
			if i-side < 0 || i+side > len(level) {
				continue
			}
			score += (sum[i+side] - sum[i]) - (sum[i] - sum[i-side])
		}
		if score > bestScore {
			best, bestScore = k, score
		}
	}
	return float64(best) * sp.Bin
}

// Spent reports whether a provider refused because its daily downloads are
// used up or it's being asked too often.
func Spent(err error) bool {
	var se *statusError
	return errors.As(err, &se) && (se.code == http.StatusNotAcceptable || se.code == http.StatusTooManyRequests)
}
