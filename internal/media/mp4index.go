package media

import (
	"encoding/binary"
	"errors"
	"io"
	"sort"
)

// MP4Keyframes returns the first video track's keyframe times from an MP4's
// sample tables (stss, stts, ctts and the edit list). They sit in the moov
// box, so a remote file costs a few small reads instead of a scan of every
// packet, which over a streamed source takes longer than any player waits.
func MP4Keyframes(r io.ReaderAt, size int64) ([]float64, error) {
	r = &blockReader{r: r, size: size, blocks: map[int64][]byte{}}
	var moov []byte
	var hdr [16]byte
scan:
	for off := int64(0); off+8 <= size; {
		if _, err := r.ReadAt(hdr[:8], off); err != nil {
			return nil, err
		}
		n := int64(binary.BigEndian.Uint32(hdr[:]))
		typ := string(hdr[4:8])
		h := int64(8)
		switch n {
		case 1:
			if _, err := r.ReadAt(hdr[8:16], off+8); err != nil {
				return nil, err
			}
			n, h = int64(binary.BigEndian.Uint64(hdr[8:])), 16
		case 0:
			n = size - off
		}
		if n < h || off+n > size {
			return nil, errors.New("mp4: malformed box")
		}
		if typ == "moov" {
			if n > 256<<20 {
				return nil, errors.New("mp4: moov too large")
			}
			moov = make([]byte, n-h)
			if _, err := r.ReadAt(moov, off+h); err != nil && !errors.Is(err, io.EOF) {
				return nil, err
			}
			break scan
		}
		off += n
	}
	if moov == nil {
		return nil, errors.New("mp4: no moov")
	}
	movieScale := uint32(0)
	if b := mp4Child(moov, "mvhd"); len(b) >= 24 {
		if b[0] == 1 {
			movieScale = binary.BigEndian.Uint32(b[20:])
		} else {
			movieScale = binary.BigEndian.Uint32(b[12:])
		}
	}
	for _, trak := range mp4Children(moov, "trak") {
		mdia := mp4Child(trak, "mdia")
		if h := mp4Child(mdia, "hdlr"); len(h) < 12 || string(h[8:12]) != "vide" {
			continue
		}
		return trakKeyframes(trak, mdia, movieScale)
	}
	return nil, errors.New("mp4: no video track")
}

func trakKeyframes(trak, mdia []byte, movieScale uint32) ([]float64, error) {
	var scale uint32
	if b := mp4Child(mdia, "mdhd"); len(b) >= 24 {
		if b[0] == 1 {
			scale = binary.BigEndian.Uint32(b[20:])
		} else {
			scale = binary.BigEndian.Uint32(b[12:])
		}
	}
	if scale == 0 {
		return nil, errors.New("mp4: no timescale")
	}
	stbl := mp4Child(mp4Child(mdia, "minf"), "stbl")
	stss := mp4Child(stbl, "stss")
	stts := mp4Child(stbl, "stts")
	if stss == nil || stts == nil {
		// No sync table (every sample a keyframe) or a fragmented file.
		return nil, errors.New("mp4: no sync sample table")
	}

	// Presentation = decode + composition offset - edit list media time,
	// plus any leading empty edit, as ffmpeg's demuxer applies it.
	var shift float64
	if el := mp4Child(mp4Child(trak, "edts"), "elst"); len(el) >= 8 {
		n := int(binary.BigEndian.Uint32(el[4:]))
		p, v1 := 8, el[0] == 1
		for i := 0; i < n; i++ {
			var dur uint64
			var mt int64
			if v1 && p+20 <= len(el) {
				dur, mt = binary.BigEndian.Uint64(el[p:]), int64(binary.BigEndian.Uint64(el[p+8:]))
				p += 20
			} else if !v1 && p+12 <= len(el) {
				dur, mt = uint64(binary.BigEndian.Uint32(el[p:])), int64(int32(binary.BigEndian.Uint32(el[p+4:])))
				p += 12
			} else {
				break
			}
			if mt == -1 {
				if movieScale > 0 {
					shift += float64(dur) / float64(movieScale)
				}
				continue
			}
			shift -= float64(mt) / float64(scale)
			break
		}
	}

	keys := make([]uint32, 0, int(be32(stss, 4)))
	for p := 8; p+4 <= len(stss) && len(keys) < cap(keys); p += 4 {
		keys = append(keys, be32(stss, p))
	}
	if len(keys) < 2 {
		return nil, errors.New("mp4: too few keyframes")
	}
	// Decode time of each wanted sample from the run-length stts.
	dts := make([]uint64, len(keys))
	sample, t, k := uint32(1), uint64(0), 0
	for p := 8; p+8 <= len(stts) && k < len(keys); p += 8 {
		count, delta := be32(stts, p), be32(stts, p+4)
		for k < len(keys) && keys[k] < sample+count {
			dts[k] = t + uint64(keys[k]-sample)*uint64(delta)
			k++
		}
		sample += count
		t += uint64(count) * uint64(delta)
	}
	keys, dts = keys[:k], dts[:k]
	cts := make([]int64, len(keys))
	if ct := mp4Child(stbl, "ctts"); len(ct) >= 8 {
		signed := ct[0] == 1
		sample, k := uint32(1), 0
		for p := 8; p+8 <= len(ct) && k < len(keys); p += 8 {
			count := be32(ct, p)
			off := int64(be32(ct, p+4))
			if signed {
				off = int64(int32(be32(ct, p+4)))
			}
			for k < len(keys) && keys[k] < sample+count {
				cts[k] = off
				k++
			}
			sample += count
		}
	}
	out := make([]float64, len(keys))
	for i := range keys {
		out[i] = (float64(int64(dts[i])+cts[i]))/float64(scale) + shift
	}
	sort.Float64s(out)
	return out, nil
}

func be32(b []byte, p int) uint32 { return binary.BigEndian.Uint32(b[p:]) }

// mp4Children returns the bodies of the direct children of b named typ.
// Full boxes keep their version and flags at the start of the body.
func mp4Children(b []byte, typ string) [][]byte {
	var out [][]byte
	for p := 0; p+8 <= len(b); {
		n := int(binary.BigEndian.Uint32(b[p:]))
		h := 8
		if n == 1 && p+16 <= len(b) {
			n, h = int(binary.BigEndian.Uint64(b[p+8:])), 16
		} else if n == 0 {
			n = len(b) - p
		}
		if n < h || p+n > len(b) {
			break
		}
		if string(b[p+4:p+8]) == typ {
			out = append(out, b[p+h:p+n])
		}
		p += n
	}
	return out
}

func mp4Child(b []byte, typ string) []byte {
	if c := mp4Children(b, typ); len(c) > 0 {
		return c[0]
	}
	return nil
}
