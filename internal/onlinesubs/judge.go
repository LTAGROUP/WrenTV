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
func Shift(off float64) Alignment { return Retime(1, off) }

// Retime multiplies every cue's times by speed, then moves them by off. A
// shift within the slack lines are timed with leaves them as they were made.
func Retime(speed, off float64) Alignment {
	if speed == 1 && math.Abs(off) < 0.4 {
		off = 0
	}
	return Alignment{speed: speed, stretches: []stretch{{0, math.Inf(1), off}}}
}

// Heard is a fit found by listening: what JudgeSpeech said of a stretch.
type Heard struct {
	At, Speed, Off float64 // At is the middle of the stretch, in the file
}

// Drift works out a subtitle's speed from two stretches of the file far
// apart, which one can't tell to within the difference of 23.976 and 24. ok is
// false when they don't agree on any speed: there's a cut between them.
func Drift(a, b Heard) (Alignment, bool) {
	if a.At > b.At {
		a, b = b, a
	}
	if b.At-a.At < MinDrift {
		return Alignment{}, false
	}
	// Where the lines heard at each are in the subtitle's own time.
	x, y := (a.At-a.Off)/a.Speed, (b.At-b.Off)/b.Speed
	if y <= x {
		return Alignment{}, false
	}
	// Each offset is good to a few tenths of a second.
	speed := nearestSpeed((b.At-a.At)/(y-x), 0.8/(y-x), 0)
	if speed == 0 {
		return Alignment{}, false
	}
	return Retime(speed, ((a.At-x*speed)+(b.At-y*speed))/2), true
}

// Parts moves the lines nearer to each of two stretches by what fits it, for
// a file with a cut somewhere between them.
func Parts(a, b Heard) Alignment {
	if a.At > b.At {
		a, b = b, a
	}
	if a.Speed != b.Speed {
		return Retime(a.Speed, a.Off)
	}
	return Alignment{speed: a.Speed, stretches: []stretch{{0, a.At - a.Off, a.Off}, {b.At - b.Off, math.Inf(1), b.Off}}}
}

// MinDrift is how far apart two stretches have to be for Drift: 24 against
// 23.976 is a second and a half here.
const MinDrift = 1500.0

// JudgeSpeech says whether sub's lines come when someone is speaking, for a
// file with no text track of its own, and the speed and shift that fit best.
// Where speech starts is the surer guide: lines are up for most of any scene
// with much talk in it, but start with the words. A subtitle timed too
// loosely for that goes by how loud it is while its lines are up. Music and
// effects blur both, so a middling match is Unsure.
func JudgeSpeech(sub []Cue, sp Speech) (Verdict, Heard) {
	heard := Heard{At: sp.From + float64(len(sp.Level))*sp.Bin/2, Speed: 1}
	on := onsets(sp)
	best, hint := 0.0, 0.0
	for _, speed := range roughSpeeds {
		off, score, clear := matchOnsets(atSpeed(sub, speed), sp, on)
		hint = math.Max(hint, clear)
		if score >= 8 && clear >= 2 && score > best {
			best, heard.Speed, heard.Off = score, speed, off
		}
	}
	if best > 0 {
		return Fits, heard
	}
	v, off, score := judgeSpeech(sub, sp)
	heard.Off = off
	if v == Fits {
		return v, heard
	}
	for _, speed := range roughSpeeds[1:] {
		// A chance match is likelier with more to choose from.
		v2, off, s := judgeSpeech(atSpeed(sub, speed), sp)
		if v2 == Fits && s >= 0.35 && s >= 1.3*score {
			v, score = v2, s
			heard.Speed, heard.Off = speed, off
		}
	}
	if v == Wrong && hint >= 1.6 {
		v = Unsure
	}
	return v, heard
}

// onsets is how sharply it gets louder at each step of a stretch, against the
// stretch's own spread.
func onsets(sp Speech) []float64 {
	n := len(sp.Level)
	if n == 0 || sp.Bin <= 0 {
		return nil
	}
	side := max(int(math.Round(0.4/sp.Bin)), 1)
	sum := make([]float64, n+1)
	for i, v := range sp.Level {
		sum[i+1] = sum[i] + math.Max(v, -60)
	}
	out := make([]float64, n)
	mean, sq := 0.0, 0.0
	for i := side; i+side <= n; i++ {
		out[i] = math.Max(0, math.Min(15, (sum[i+side]-2*sum[i]+sum[i-side])/float64(side)))
		mean += out[i]
	}
	mean /= float64(n)
	for i := range out {
		out[i] -= mean
		sq += out[i] * out[i]
	}
	if sq == 0 {
		return nil
	}
	for i := range out {
		out[i] /= math.Sqrt(sq / float64(n))
	}
	return out
}

// matchOnsets finds the shift that puts the most of sub's lines where speech
// starts: how far they stand out from chance there, in standard deviations or
// so, and how many times better that is than anywhere else.
func matchOnsets(sub []Cue, sp Speech, on []float64) (off, score, clear float64) {
	if on == nil {
		return 0, 0, 0
	}
	reach := int(speechReach / sp.Bin)
	var starts []int
	for _, c := range sub {
		if i := int(math.Round((c.Start - sp.From) / sp.Bin)); i >= -reach && i < len(on)+reach {
			starts = append(starts, i)
		}
	}
	scores := make([]float64, 2*reach+1)
	best := 0
	for k := range scores {
		lines, total := 0, 0.0
		for _, i := range starts {
			// Lines are timed to within a step or two.
			if i += k - reach; i >= 1 && i < len(on)-1 {
				lines++
				total += on[i] + 0.7*(on[i-1]+on[i+1])
			}
		}
		if lines >= 20 {
			scores[k] = total / (1.6 * math.Sqrt(float64(lines)))
		}
		if scores[k] > scores[best] {
			best = k
		}
	}
	rival := 1.0
	for k, v := range scores {
		if math.Abs(float64(k-best))*sp.Bin > 3 {
			rival = math.Max(rival, v)
		}
	}
	return float64(best-reach) * sp.Bin, scores[best], scores[best] / rival
}

// judgeSpeech is JudgeSpeech at the speed the subtitle has. It also returns
// how good the best fit was.
func judgeSpeech(sub []Cue, sp Speech) (Verdict, float64, float64) {
	n := len(sp.Level)
	if n == 0 || sp.Bin <= 0 {
		return Unsure, 0, 0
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
		return Unsure, 0, 0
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
		return Unsure, 0, 0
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
		return Fits, off, top
	case top < 0.2 && lines >= 30:
		return Wrong, 0, top
	}
	return Unsure, 0, scores[best]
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
