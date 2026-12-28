package stream

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/proc"
)

// ---------- TrueHD segments ----------
//
// TrueHD comes in access units of 1/1200 s, and ffmpeg writes each as an MP4
// sample. Android's player (media3) sends TrueHD on to a receiver in samples
// of 16 units and counts every sample as that much sound. It groups the units
// itself when it reads MKV or plain MP4, but not fragmented MP4: there it
// counts 16 times too much and keeps resetting its clock, which the picture
// follows.
//
// ffmpeg also can't start an MP4 at just any unit, only at one with a major
// sync, and drops the units before it: a gap at the start of a segment.
//
// So ffmpeg only cuts the units out here, and the fragments are written by
// hand, 16 units to a sample. A sample can't span two segments, and a short
// one would put the player's clock out a little at every boundary, so
// segments are cut where a whole number of samples fits.

const (
	trueHDRate  = 1200 // access units a second
	trueHDGroup = 16   // units in a sample
	// trueHDGrid is the spacing of cuts in seconds: 48 units, or three samples.
	// It is also a whole number of milliseconds, which is all Matroska stores,
	// so every cut falls at the same place among the rounded times.
	trueHDGrid = 0.040
)

// copiesTrueHD: the audio is TrueHD, sent as it is, with units of 1/1200 s.
// Only 44.1 kHz and its multiples have others, and discs don't use them.
func (s *Session) copiesTrueHD(a *media.Stream) bool {
	return s.Decision.AudioCopy && a.Codec == "truehd" && a.SampleRate > 0 && a.SampleRate%48000 == 0
}

// trueHDCut is where a segment boundary falls for TrueHD.
func trueHDCut(t float64) float64 { return math.Round(t/trueHDGrid) * trueHDGrid }

// copyTrueHD writes segment n's audio, and with the first segment the init.
func (r *remuxer) copyTrueHD(ctx context.Context, a *media.Stream, n int) error {
	s := r.s
	seg, last := s.plan[n], n == len(s.plan)-1
	// Just before the grid, so the unit on it goes to the later segment.
	before := func(t float64) string {
		return strconv.FormatFloat(math.Max(trueHDCut(t)-0.0005, 0), 'f', 4, 64)
	}
	dir := r.trackDir("a")
	raw := filepath.Join(dir, strconv.Itoa(n)+".tmp.thd")
	head := filepath.Join(dir, "init.tmp.mp4")
	defer os.Remove(raw)

	args := []string{"-nostdin", "-hide_banner", "-v", "error", "-y", "-copyts"}
	if seg.start > 0 {
		args = append(args, "-seek_timestamp", "1", "-ss", before(seg.start))
	}
	pick := []string{"-map", fmt.Sprintf("0:a:%d", a.TypeIdx), "-c:a", "copy"}
	args = append(append(args, s.inputArgs()...), pick...)
	args = append(args, "-copypriorss", "0", "-copyinkf")
	if !last {
		args = append(args, "-to", before(seg.end))
	}
	args = append(args, "-f", "truehd", raw)
	if n == 0 {
		args = append(append(args, pick...), "-frames:a", "256", "-map_chapters", "-1", "-map_metadata", "-1",
			"-strict", "experimental", // TrueHD in MP4 is still marked experimental
			"-f", "mp4", "-movflags", "frag_keyframe+delay_moov+default_base_moof", head)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := proc.Command(ctx, s.m.cfg.FFmpeg, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := proc.Run(cmd, 0); err != nil {
		os.Remove(head)
		return &ffmpegError{fmt.Sprintf("ffmpeg remux a segment %d", n), err, stderr.String()}
	}
	if n == 0 {
		// Only its init is kept.
		if err := splitFragment(head, filepath.Join(dir, "init.mp4"), filepath.Join(dir, "init.rest"), nil); err != nil {
			return err
		}
		os.Remove(filepath.Join(dir, "init.rest"))
	}
	b, err := os.ReadFile(raw)
	if err != nil {
		return err
	}
	units, err := trueHDUnits(b)
	if err != nil {
		return err
	}
	start, short := trueHDCut(seg.start), 0
	if n == 0 && !last {
		// The sound may not start with the file. What doesn't fill a sample
		// goes first, so the rest end where the next segment starts.
		start = trueHDCut(seg.end) - float64(len(units))/trueHDRate
		short = len(units) % trueHDGroup
	}
	return writeAtomic(filepath.Join(dir, strconv.Itoa(n)+".m4s"),
		trueHDFragment(units, n+1, a.SampleRate, start+tsOffset, short))
}

// trueHDUnits splits raw TrueHD into its access units, which start with their
// own length: 12 bits, in 16-bit words.
func trueHDUnits(b []byte) ([][]byte, error) {
	var units [][]byte
	for len(b) > 0 {
		if len(b) < 4 {
			return nil, errors.New("TrueHD: cut short")
		}
		size := int(binary.BigEndian.Uint16(b)&0xfff) * 2
		if size < 4 || size > len(b) {
			return nil, errors.New("TrueHD: malformed access unit")
		}
		units, b = append(units, b[:size]), b[size:]
	}
	if len(units) == 0 {
		return nil, errors.New("segment has no media fragments")
	}
	return units, nil
}

// trueHDFragment writes units as one fragment that starts at a time in
// seconds. If short isn't 0 the first sample has that many units.
func trueHDFragment(units [][]byte, seq, rate int, at float64, short int) []byte {
	be := binary.BigEndian
	box := func(typ string, body ...[]byte) []byte {
		b := append(make([]byte, 4), typ...)
		for _, x := range body {
			b = append(b, x...)
		}
		be.PutUint32(b, uint32(len(b)))
		return b
	}
	u32 := func(v ...uint32) []byte {
		var b []byte
		for _, x := range v {
			b = be.AppendUint32(b, x)
		}
		return b
	}

	var media, table []byte
	count := uint32(0)
	for i, take := 0, short; i < len(units); i, take = i+take, trueHDGroup {
		if take == 0 {
			take = trueHDGroup
		}
		take = min(take, len(units)-i)
		size, flags := 0, uint32(0x01010000) // depends on others, not a sync sample
		for _, u := range units[i : i+take] {
			size += len(u)
			media = append(media, u...)
			if len(u) >= 8 && be.Uint32(u[4:]) == 0xf8726fba { // major sync
				flags = 0x02000000
			}
		}
		table = append(table, u32(uint32(take*rate/trueHDRate), uint32(size), flags)...)
		count++
	}
	moof := func(offset uint32) []byte {
		return box("moof",
			box("mfhd", u32(0, uint32(seq))),
			box("traf",
				box("tfhd", u32(0x020000, 1)), // offsets are from the moof
				box("tfdt", u32(1<<24), be.AppendUint64(nil, uint64(math.Round(at*float64(rate))))),
				// Each sample's duration, size and flags.
				box("trun", u32(0x701, count, offset), table)))
	}
	head := moof(uint32(len(moof(0)) + 8))
	return append(head, box("mdat", media)...)
}
