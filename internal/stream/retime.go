package stream

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/LTAGROUP/wrentv/internal/proc"
)

// ---------- video segment timing ----------
//
// Open-GOP encodes (x265's default for most releases) start each GOP with a
// CRA keyframe followed by a few leading (RASL) frames: they come after the
// keyframe in decode order but are shown before it. Matroska stores no decode
// timestamps, and after a seek ffmpeg guesses the keyframe's and clamps the
// leading frames' presentation times up to it. The segment then gets those
// frames' times wrong and, cut by frame count, swallows or drops a frame at
// its end. Each boundary picks up a decode-time gap or overlap of 40-170 ms,
// and the player's audio drifts out of sync a little more at every one.
//
// So each video segment is cut from what the source really holds:
//   - the leading frames at both of its keyframes are counted (one small
//     ffprobe read per keyframe), which makes the frame count exact;
//   - decode times are generated from the packet count on the input side,
//     before ffmpeg's guessing, continuing exactly from the previous segment;
//   - the fragment's decode time and the init's edit list are rewritten so
//     every segment presents its keyframe at its own time, whichever segment
//     the shared init came from.

// dtsLead is how far decode times run ahead of presentation, enough for any
// frame reordering. It is also the edit list shift written into the init.
const dtsLead = 0.5

// keyInfo is what one keyframe's segment cut needs.
type keyInfo struct {
	pts     float64 // the keyframe's presentation time in the source
	leading int     // frames after it in decode order that are shown before it
	// late is set when the planned keyframe is gone (articles missing from a
	// Usenet post) and this is the next one the source still has.
	late bool
}

// frameDur returns the exact frame duration for a probed frame rate, snapping
// NTSC rates (23.976 is often probed as 23.975708) to their 1001 fractions so
// generated timestamps don't wander over a segment.
func frameDur(fps float64) (num, den int64) {
	for _, base := range []int64{24, 30, 48, 60, 120} {
		if math.Abs(fps-float64(base)*1000/1001) < 0.01 {
			return 1001, base * 1000
		}
	}
	if r := math.Round(fps); math.Abs(fps-r) < 0.01 {
		return 1, int64(r)
	}
	return 1_000_000, int64(math.Round(fps * 1_000_000))
}

// segmentFrames is how many packets segment n holds: the frames shown between
// its keyframe and the next, plus its own leading frames, minus the next
// keyframe's (those come after that keyframe in decode order).
func segmentFrames(start, end float64, num, den int64, leadStart, leadEnd int) int {
	return int(math.Round((end-start)*float64(den)/float64(num))) + leadStart - leadEnd
}

// dtsFilter generates decode times from the packet number, keeping
// presentation times as stored.
func dtsFilter(leading int, num, den int64) string {
	return fmt.Sprintf("setts=pts=PTS:dts=STARTPTS+((N-%d)*%d/%d-%g)/TB", leading, num, den, dtsLead)
}

// keyframe probes the keyframe that opens segment i, once per session.
func (r *remuxer) keyframe(ctx context.Context, i int) (keyInfo, error) {
	r.mu.Lock()
	k, ok := r.keys[i]
	r.mu.Unlock()
	if ok {
		return k, nil
	}
	s := r.s
	v := s.Info.PrimaryVideo()
	t := s.plan[i].start
	interval := "%+#24"
	if t > 0 {
		interval = fmtTS(t+seekNudge) + interval
	}
	args := []string{"-v", "error", "-select_streams", fmt.Sprintf("v:%d", v.TypeIdx),
		"-read_intervals", interval, "-show_entries", "packet=pts_time", "-of", "csv=p=0"}
	in := s.source().Input()
	if strings.HasPrefix(in, "http://") || strings.HasPrefix(in, "https://") {
		args = append(args, "-rw_timeout", "20000000")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := proc.Command(ctx, s.m.cfg.FFprobe, append(args, in)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := proc.Run(cmd, 0); err != nil {
		return keyInfo{}, &ffmpegError{fmt.Sprintf("ffprobe keyframe %d", i), err, stderr.String()}
	}
	out := stdout.Bytes()
	k, err := parseKeyframe(out)
	if err != nil {
		return keyInfo{}, fmt.Errorf("keyframe %d: %w", i, err)
	}
	// The read must land on the planned keyframe (segment 0's may sit just
	// after the zero the plan rounds it to).
	if math.Abs(k.pts-t) > 0.05 && (i > 0 || k.pts > 0.5) {
		// With the keyframe lost in a gap in the source, the segment starts
		// at the next one: a moment's freeze, where failing would end the
		// play there for good.
		if k.pts < t || k.pts > s.plan[i].end-0.1 {
			return keyInfo{}, fmt.Errorf("keyframe %d: read landed at %.3f, not %.3f", i, k.pts, t)
		}
		k.late = true
		slog.Warn("keyframe lost in the source, starting its segment late", "session", ShortID(s.ID), "segment", i, "at", t, "from", k.pts)
	}
	r.mu.Lock()
	r.keys[i] = k
	r.mu.Unlock()
	return k, nil
}

// framesUntil counts the packets from segment i's keyframe up to the next
// planned one, for when that's missing and its frames can't be worked out.
func (r *remuxer) framesUntil(ctx context.Context, i int, end float64) (int, error) {
	s := r.s
	start := s.plan[i].start
	interval := fmt.Sprintf("%%%s", fmtTS(end+1))
	if start > 0 {
		interval = fmtTS(start+seekNudge) + interval
	}
	args := []string{"-v", "error", "-select_streams", fmt.Sprintf("v:%d", s.Info.PrimaryVideo().TypeIdx),
		"-read_intervals", interval, "-show_entries", "packet=pts_time", "-of", "csv=p=0"}
	in := s.source().Input()
	if strings.HasPrefix(in, "http://") || strings.HasPrefix(in, "https://") {
		args = append(args, "-rw_timeout", "20000000")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := proc.Command(ctx, s.m.cfg.FFprobe, append(args, in)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := proc.Run(cmd, 0); err != nil {
		return 0, &ffmpegError{fmt.Sprintf("ffprobe segment %d", i), err, stderr.String()}
	}
	n := 0
	sc := bufio.NewScanner(&stdout)
	for sc.Scan() {
		f, _, _ := strings.Cut(strings.TrimSpace(sc.Text()), ",")
		t, err := strconv.ParseFloat(f, 64)
		if err != nil {
			continue
		}
		if t >= end-0.005 {
			break
		}
		n++
	}
	if n == 0 {
		return 0, fmt.Errorf("segment %d has no frames", i)
	}
	return n, nil
}

// parseKeyframe reads ffprobe's packet times from a keyframe on: the first is
// the keyframe, and the packets after it shown before it are its leading frames.
func parseKeyframe(out []byte) (keyInfo, error) {
	var k keyInfo
	n := 0
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		f, _, _ := strings.Cut(strings.TrimSpace(sc.Text()), ",")
		t, err := strconv.ParseFloat(f, 64)
		if err != nil {
			continue
		}
		if n == 0 {
			k.pts = t
		} else if t < k.pts {
			k.leading++
		}
		n++
	}
	if n == 0 {
		return k, errors.New("no packets")
	}
	return k, nil
}

// ---------- fMP4 patching ----------

type box struct {
	typ        string
	start, end int // whole box
	body       int // after the header
}

func boxes(b []byte, off, end int) ([]box, error) {
	var out []box
	for off+8 <= end {
		size := int(binary.BigEndian.Uint32(b[off:]))
		hdr := 8
		if size == 1 {
			if off+16 > end {
				return nil, errors.New("truncated box")
			}
			size = int(binary.BigEndian.Uint64(b[off+8:]))
			hdr = 16
		}
		if size < hdr || off+size > end {
			return nil, errors.New("malformed box")
		}
		out = append(out, box{string(b[off+4 : off+8]), off, off + size, off + hdr})
		off += size
	}
	return out, nil
}

// child returns the first box at path under [off,end).
func child(b []byte, off, end int, path ...string) (box, bool) {
	var cur box
	for _, name := range path {
		bs, err := boxes(b, off, end)
		if err != nil {
			return box{}, false
		}
		found := false
		for _, x := range bs {
			if x.typ == name {
				cur, off, end, found = x, x.body, x.end, true
				break
			}
		}
		if !found {
			return box{}, false
		}
	}
	return cur, len(path) > 0
}

// retime rewrites one video segment's output (ftyp, moov, then fragments) so
// its first sample is presented at present seconds: the edit list becomes
// dtsLead and every fragment's decode time moves by the same amount, which
// keeps the fragments' own spacing.
func retime(b []byte, present float64) error {
	top, err := boxes(b, 0, len(b))
	if err != nil {
		return err
	}
	var moov box
	var moofs []box
	for _, x := range top {
		switch x.typ {
		case "moov":
			moov = x
		case "moof":
			moofs = append(moofs, x)
		}
	}
	if moov.typ == "" || len(moofs) == 0 {
		return errors.New("retime: no moov or fragments")
	}
	mdhd, ok := child(b, moov.body, moov.end, "trak", "mdia", "mdhd")
	if !ok {
		return errors.New("retime: no mdhd")
	}
	tsOff := mdhd.body + 12
	if b[mdhd.body] == 1 {
		tsOff = mdhd.body + 20
	}
	timescale := int64(binary.BigEndian.Uint32(b[tsOff:]))
	if timescale == 0 {
		return errors.New("retime: zero timescale")
	}
	shift := int64(math.Round(dtsLead * float64(timescale)))
	if elst, ok := child(b, moov.body, moov.end, "trak", "edts", "elst"); ok {
		if err := setEditShift(b, elst, shift); err != nil {
			return err
		}
	} else {
		shift = 0
	}

	tfdt, ok := child(b, moofs[0].body, moofs[0].end, "traf", "tfdt")
	if !ok {
		return errors.New("retime: no tfdt")
	}
	trun, ok := child(b, moofs[0].body, moofs[0].end, "traf", "trun")
	if !ok {
		return errors.New("retime: no trun")
	}
	cts, err := firstCTS(b, trun)
	if err != nil {
		return err
	}
	// Shown at decode time + composition offset - edit shift.
	want := int64(math.Round(present*float64(timescale))) + shift - cts
	delta := want - readTfdt(b, tfdt)
	for _, m := range moofs {
		t, ok := child(b, m.body, m.end, "traf", "tfdt")
		if !ok {
			return errors.New("retime: fragment without tfdt")
		}
		v := readTfdt(b, t) + delta
		if v < 0 {
			return errors.New("retime: negative decode time")
		}
		if b[t.body] == 1 {
			binary.BigEndian.PutUint64(b[t.body+4:], uint64(v))
		} else {
			if v > math.MaxUint32 {
				return errors.New("retime: decode time overflows tfdt v0")
			}
			binary.BigEndian.PutUint32(b[t.body+4:], uint32(v))
		}
	}
	return nil
}

func readTfdt(b []byte, t box) int64 {
	if b[t.body] == 1 {
		return int64(binary.BigEndian.Uint64(b[t.body+4:]))
	}
	return int64(binary.BigEndian.Uint32(b[t.body+4:]))
}

// setEditShift sets the media time of the edit list's first non-empty entry.
func setEditShift(b []byte, elst box, shift int64) error {
	v := b[elst.body]
	n := int(binary.BigEndian.Uint32(b[elst.body+4:]))
	p := elst.body + 8
	for i := 0; i < n; i++ {
		if v == 1 {
			if p+20 > elst.end {
				break
			}
			if int64(binary.BigEndian.Uint64(b[p+8:])) != -1 {
				binary.BigEndian.PutUint64(b[p+8:], uint64(shift))
				return nil
			}
			p += 20
		} else {
			if p+12 > elst.end {
				break
			}
			if int32(binary.BigEndian.Uint32(b[p+4:])) != -1 {
				binary.BigEndian.PutUint32(b[p+4:], uint32(shift))
				return nil
			}
			p += 12
		}
	}
	return errors.New("retime: edit list has no media entry")
}

// firstCTS reads the first sample's composition offset from a trun.
func firstCTS(b []byte, t box) (int64, error) {
	v := b[t.body]
	flags := binary.BigEndian.Uint32(b[t.body:]) & 0xffffff
	if flags&0x800 == 0 {
		return 0, nil
	}
	p := t.body + 8
	for _, f := range []uint32{0x1, 0x4, 0x100, 0x200, 0x400} {
		if flags&f != 0 {
			p += 4
		}
	}
	if p+4 > t.end {
		return 0, errors.New("retime: short trun")
	}
	if v == 1 {
		return int64(int32(binary.BigEndian.Uint32(b[p:]))), nil
	}
	return int64(binary.BigEndian.Uint32(b[p:])), nil
}
