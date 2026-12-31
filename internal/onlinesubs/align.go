package onlinesubs

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Cue is one subtitle, in seconds.
type Cue struct {
	Start, End float64
	Text       string
}

// ParseVTT reads a WebVTT file's cues. A file still being written may end
// mid-cue, so its last block is left for the next read unless complete.
func ParseVTT(text string, complete bool) []Cue {
	blocks := strings.Split(strings.ReplaceAll(text, "\r", ""), "\n\n")
	if !complete && len(blocks) > 0 {
		blocks = blocks[:len(blocks)-1]
	}
	var out []Cue
	for _, blk := range blocks {
		lines := strings.Split(strings.Trim(blk, "\n"), "\n")
		for i, l := range lines {
			a, z, ok := strings.Cut(l, "-->")
			if !ok {
				continue
			}
			start, ok1 := parseTime(a)
			end, ok2 := parseTime(strings.Fields(z + " x")[0])
			body := strings.TrimSpace(strings.Join(lines[i+1:], "\n"))
			if ok1 && ok2 && body != "" && end > start {
				out = append(out, Cue{start, end, body})
			}
			break
		}
	}
	return out
}

func parseTime(s string) (float64, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	t := 0.0
	for _, p := range parts {
		v, err := strconv.ParseFloat(strings.Replace(p, ",", ".", 1), 64)
		if err != nil {
			return 0, false
		}
		t = t*60 + v
	}
	return t, true
}

// WriteCue is one cue as WebVTT, blank line included.
func WriteCue(c Cue) string {
	return vttTime(c.Start) + " --> " + vttTime(c.End) + "\n" + c.Text + "\n\n"
}

func vttTime(t float64) string {
	ms := max(int64(math.Round(t*1000)), 0)
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// A subtitle made for another release of the same title is usually off by a
// steady amount within each stretch of it, with jumps where the two cuts
// differ (a recap trimmed, a scene longer). Aligning finds those stretches
// against a reference timed for the file (its own subtitle track): by
// matching words when the two share a language, else by where speech is.

// Reach is how far either side of a cue its counterpart is looked for, and
// how far past a cue the reference has to have been read before the cue's
// offset is settled.
const Reach = 120.0

// settle is how far past a line's match the reference has to have been read
// for the match to count.
const settle = 30.0

type anchor struct{ at, off float64 }

// stretch is a run of the subtitle that one offset fits.
type stretch struct{ from, to, off float64 }

// Alignment says how to move a subtitle's cues onto the file's timing.
type Alignment struct {
	// speed is what times are multiplied by before anything else, for a
	// subtitle made for another frame rate; 0 is 1. Stretches and cuts are in
	// the times that gives.
	speed     float64
	stretches []stretch
	// cut holds the starts of lines from scenes the file doesn't have.
	cut map[float64]bool
}

// OK reports whether enough of the subtitle matched the reference to trust.
func (a Alignment) OK() bool { return len(a.stretches) > 0 }

// String lists the stretches, for logs: "0s+0.07 375s+7.20".
func (a Alignment) String() string {
	parts := make([]string, len(a.stretches))
	for i, s := range a.stretches {
		parts[i] = fmt.Sprintf("%.0fs%+.2f", s.from, s.off)
	}
	if s := a.Speed(); s != 1 {
		parts = append([]string{fmt.Sprintf("x%.5f", s)}, parts...)
	}
	return strings.Join(parts, " ")
}

// Speed is what the subtitle's times are multiplied by.
func (a Alignment) Speed() float64 {
	if a.speed == 0 {
		return 1
	}
	return a.speed
}

// Offset is the shift for a cue that starts at t, once at the file's speed.
func (a Alignment) Offset(t float64) float64 {
	ss := a.stretches
	if len(ss) == 0 {
		return 0
	}
	for i, s := range ss {
		if t < s.from {
			if i == 0 {
				return s.off
			}
			// Between two stretches: where the cut changes is unknown, so
			// the nearer one.
			if t-ss[i-1].to < s.from-t {
				return ss[i-1].off
			}
			return s.off
		}
		if t <= s.to {
			return s.off
		}
	}
	return ss[len(ss)-1].off
}

// Apply moves cues by the alignment.
func (a Alignment) Apply(cues []Cue) []Cue {
	out := make([]Cue, 0, len(cues))
	for _, c := range atSpeed(cues, a.Speed()) {
		if a.cut[c.Start] {
			continue
		}
		off := a.Offset(c.Start)
		c.Start, c.End = c.Start+off, c.End+off
		if c.End > 0 {
			c.Start = max(c.Start, 0)
			out = append(out, c)
		}
	}
	return out
}

// Align fits sub onto ref. refEnd is how far into the file ref has been read
// (math.Inf(1) once it's whole); only cues it covers are matched. sameLang
// says the two can be matched by their words.
func Align(sub, ref []Cue, sameLang bool, refEnd float64) Alignment {
	// Lines that say the same thing are the surer guide, and need little of
	// the reference: four in a row that agree are a stretch.
	if sameLang {
		anchors := textAnchors(sub, ref, refEnd)
		speed := speedOf(anchors, 1, 20)
		if speed != 1 {
			sub = atSpeed(sub, speed)
			anchors = textAnchors(sub, ref, refEnd)
		}
		if ss := stretches(anchors, 4); len(ss) > 0 || len(anchors) >= 12 {
			return Alignment{speed: speed, stretches: ss, cut: cutLines(sub, ref, ss, refEnd)}
		}
		if speed != 1 {
			sub = atSpeed(sub, 1/speed)
		}
	}
	// Without words a subtitle for another frame rate has to be tried at each:
	// at the wrong one its lines drift past the reference's within a window.
	// 24 and 23.976 are too close for that, and are told apart after.
	best := Alignment{stretches: nil}
	most := 0
	for _, about := range roughSpeeds {
		anchors := timingAnchors(atSpeed(sub, about), ref, refEnd)
		if about != 1 && (len(anchors) < 3 || len(anchors) < 2*most) {
			continue
		}
		speed := about
		if s := speedOf(anchors, about, 5); s != about {
			if again := timingAnchors(atSpeed(sub, s), ref, refEnd); len(again) >= len(anchors) {
				speed, anchors = s, again
			}
		}
		run := 1
		if about != 1 {
			run = 3 // a chance match is likelier with more to choose from
		}
		if ss := stretches(anchors, run); about == 1 || len(ss) > 0 {
			best, most = Alignment{speed: speed, stretches: ss}, len(anchors)
		}
	}
	return best
}

// Frame rates a film is found at. A subtitle made for one drifts at another:
// by seven seconds over two hours between 23.976 and 24, and by a minute every
// 24 between either and 25.
var (
	frameRates  = []float64{24000.0 / 1001, 24, 25}
	roughSpeeds = []float64{1, 25.0 / 24, 24.0 / 25}
)

// atSpeed multiplies the cues' times.
func atSpeed(cues []Cue, speed float64) []Cue {
	if speed == 1 {
		return cues
	}
	out := make([]Cue, len(cues))
	for i, c := range cues {
		c.Start, c.End = c.Start*speed, c.End*speed
		out[i] = c
	}
	return out
}

// speedOf works out the subtitle's speed from how the offsets of anchors
// found at speed about drift: steadily, where a cut makes them jump. Only
// drifts between two frame rates count, and least anchors are needed.
func speedOf(anchors []anchor, about float64, least int) float64 {
	if len(anchors) < least {
		return about
	}
	// Pairs of anchors far enough apart for the drift to show. At the right
	// speed a pair's offsets are the same unless there's a cut between them;
	// 24 against 23.976 is close enough here to count as either.
	const near, far, jump = 120.0, 900.0, 1.0
	best, most := about, 0
	for _, rough := range roughSpeeds {
		drift := rough/about - 1
		n, dot, sq := 0, 0.0, 0.0
		for i, a := range anchors {
			for _, b := range anchors[i+1:] {
				d := b.at - a.at
				if d > far {
					break
				}
				if left := b.off - a.off - drift*d; d >= near && math.Abs(left) < jump {
					n, dot, sq = n+1, dot+left*d, sq+d*d
				}
			}
		}
		if n >= least && n > most {
			// What's left of the drift, over the pairs that agree.
			most, best = n, nearestSpeed(rough+about*dot/sq, 0.0003, about)
		}
	}
	return best
}

// nearestSpeed is the ratio of two frame rates within slack of speed, or
// otherwise when there's none.
func nearestSpeed(speed, slack, otherwise float64) float64 {
	best, gap := otherwise, slack
	for _, a := range frameRates {
		for _, b := range frameRates {
			if d := math.Abs(a/b - speed); d <= gap {
				best, gap = a/b, d
			}
		}
	}
	return best
}

// textAnchors pairs subtitle cues with reference cues that say the same
// thing. Releases split lines differently, so a cue matches when most of
// its words are in one reference cue. Each line is looked for around where
// the lines before it matched, not where it sits: a longer cut's extra
// scenes add up to more than Reach over a film. The longer nothing has
// matched, the wider it looks, since a scene the file lacks can be as long
// as the lines since the last match.
func textAnchors(sub, ref []Cue, refEnd float64) []anchor {
	refWords := make([]map[string]bool, len(ref))
	for i, r := range ref {
		refWords[i] = wordSet(r.Text)
	}
	var out []anchor
	cur, last := 0.0, 0.0 // the offset the latest matches agree on, and where the last was
	for _, s := range sub {
		at := s.Start + cur
		reach := Reach + max(s.Start-last-Reach, 0)
		if at-reach > refEnd {
			break
		}
		words := wordSet(s.Text)
		if len(words) < 3 {
			continue
		}
		lo := sort.Search(len(ref), func(i int) bool { return ref[i].Start >= at-reach })
		best, second, bestAt := 0.0, 0.0, 0.0
		for j := lo; j < len(ref) && ref[j].Start <= at+reach; j++ {
			n := 0
			for w := range words {
				if refWords[j][w] {
					n++
				}
			}
			score := float64(n) / float64(len(words))
			switch {
			case score > best:
				// A repeat of the same line nearby isn't a rival.
				if math.Abs(ref[j].Start-bestAt) > 2 {
					second = best
				}
				best, bestAt = score, ref[j].Start
			case score > second && math.Abs(ref[j].Start-bestAt) > 2:
				second = score
			}
		}
		// With the reference read only partway, a match counts once it's
		// read a little past it: a rival later on is unlikely, and a stray
		// has to agree with its neighbours to count.
		if best >= 0.6 && best-second >= 0.25 && (at+reach <= refEnd || bestAt+settle <= refEnd) {
			out = append(out, anchor{s.Start, bestAt - s.Start})
			last = s.Start
			// Three of the last five agreeing move the window; one stray doesn't.
			if n := len(out); n >= 3 {
				offs := make([]float64, 0, 5)
				for _, a := range out[max(0, n-5):] {
					offs = append(offs, a.off)
				}
				cur = median(offs)
			}
		}
	}
	return out
}

// cutLines finds lines from scenes the file doesn't have (a longer cut's):
// between two stretches where the subtitle runs longer than the file, the
// lines that say nothing the file's track says there. A short line goes
// with the nearest longer one.
func cutLines(sub, ref []Cue, ss []stretch, refEnd float64) map[float64]bool {
	out := map[float64]bool{}
	for i := 1; i < len(ss); i++ {
		a, b := ss[i-1], ss[i]
		if b.off > a.off-2 || b.from+b.off > refEnd {
			continue
		}
		from, to := a.to+a.off-5, b.from+b.off+5 // the stretch of the file between them
		var long []float64
		var short []float64
		cutLong := map[float64]bool{}
		for _, c := range sub {
			if c.Start <= a.to+1 || c.Start >= b.from-1 {
				continue
			}
			words := wordSet(c.Text)
			if len(words) < 3 {
				short = append(short, c.Start)
				continue
			}
			long = append(long, c.Start)
			said := false
			for _, r := range ref {
				if r.Start < from || r.Start > to {
					continue
				}
				n := 0
				for w := range wordSet(r.Text) {
					if words[w] {
						n++
					}
				}
				if float64(n) >= 0.5*float64(len(words)) {
					said = true
					break
				}
			}
			if !said {
				cutLong[c.Start] = true
				out[c.Start] = true
			}
		}
		for _, t := range short {
			near, gap := 0.0, math.Inf(1)
			for _, l := range long {
				if d := math.Abs(l - t); d < gap {
					near, gap = l, d
				}
			}
			if gap < 10 && cutLong[near] {
				out[t] = true
			}
		}
	}
	return out
}

func wordSet(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(stripTags(text)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) >= 2 {
			out[w] = true
		}
	}
	return out
}

func stripTags(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// timingAnchors works without words: for each few minutes of the subtitle,
// the shift that lands the most of its cue starts on the reference's. Starts
// are sharp where coverage isn't (dialogue fills most of any minute).
func timingAnchors(sub, ref []Cue, refEnd float64) []anchor {
	const bin, tol, window, step = 0.1, 2, 300.0, 100.0 // tol in bins either side
	if len(sub) == 0 || len(ref) == 0 {
		return nil
	}
	last := math.Min(ref[len(ref)-1].End, refEnd)
	refStarts := make([]bool, int(last/bin)+tol+1)
	for _, r := range ref {
		if r.Start >= last {
			break
		}
		for d := -tol; d <= tol; d++ {
			if j := int(r.Start/bin) + d; j >= 0 {
				refStarts[j] = true
			}
		}
	}
	maxShift := int(Reach / bin)
	var out []anchor
	for from := 0.0; from+window/2 < sub[len(sub)-1].End; from += step {
		to := from + window
		if to+Reach > refEnd {
			break
		}
		var starts []int
		for _, s := range sub {
			if s.Start >= from && s.Start < to {
				starts = append(starts, int(s.Start/bin))
			}
		}
		if len(starts) < 20 {
			continue
		}
		scores := make([]int, 2*maxShift+1)
		for k := range scores {
			shift := k - maxShift
			for _, b := range starts {
				if j := b + shift; j >= 0 && j < len(refStarts) && refStarts[j] {
					scores[k]++
				}
			}
		}
		bestK := 0
		for k, v := range scores {
			if v > scores[bestK] {
				bestK = k
			}
		}
		// It has to stand out from every shift more than a second away (in
		// dense dialogue a third of starts land on something at any shift).
		rival := 0
		for k, v := range scores {
			if abs(k-bestK) > int(1/bin) && v > rival {
				rival = v
			}
		}
		best := scores[bestK]

		if float64(best) >= 0.35*float64(len(starts)) && float64(best) >= 1.35*float64(rival) {
			// The middle of the run of shifts that tie for best.
			lo, hi := bestK, bestK
			for lo > 0 && scores[lo-1] == best {
				lo--
			}
			for hi < len(scores)-1 && scores[hi+1] == best {
				hi++
			}
			out = append(out, anchor{from + window/2, float64((lo+hi)/2-maxShift) * bin})
		}
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// stretches groups anchors into runs that share an offset, dropping strays
// and runs too short to trust.
func stretches(anchors []anchor, minRun int) []stretch {
	if len(anchors) == 0 {
		return nil
	}
	// A stray (a line matched to the wrong one) agrees with none of the
	// anchors either side of it; real ones come in runs.
	var kept []anchor
	for i, a := range anchors {
		for j := max(0, i-2); j < min(len(anchors), i+3); j++ {
			if j != i && math.Abs(anchors[j].off-a.off) <= 0.5 {
				kept = append(kept, a)
				break
			}
		}
	}
	var out []stretch
	var run []anchor
	flush := func() {
		if len(run) >= minRun {
			offs := make([]float64, len(run))
			for i, a := range run {
				offs[i] = a.off
			}
			out = append(out, stretch{run[0].at, run[len(run)-1].at, median(offs)})
		}
		run = nil
	}
	for _, a := range kept {
		if len(run) > 0 {
			offs := make([]float64, len(run))
			for i, r := range run {
				offs[i] = r.off
			}
			if math.Abs(a.off-median(offs)) > 0.5 {
				flush()
			}
		}
		run = append(run, a)
	}
	flush()
	// Neighbouring runs within half a second are one stretch: the
	// difference is how each release times its lines, not a cut.
	var merged []stretch
	for _, s := range out {
		if n := len(merged); n > 0 && math.Abs(merged[n-1].off-s.off) <= 0.5 {
			m := &merged[n-1]
			a, b := math.Max(m.to-m.from, 1), math.Max(s.to-s.from, 1)
			m.off = (m.off*a + s.off*b) / (a + b)
			m.to = s.to
			continue
		}
		merged = append(merged, s)
	}
	return merged
}

func median(v []float64) float64 {
	s := slices.Clone(v)
	slices.Sort(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}
