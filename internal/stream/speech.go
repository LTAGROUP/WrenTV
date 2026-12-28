package stream

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/LTAGROUP/wrentv/internal/proc"
)

const (
	speechRate = 8000
	// SpeechBin is the step of SpeechLevels, in seconds.
	SpeechBin = 0.1
)

// SpeechLevels is how loud the voices are for length seconds from from, in
// decibels per SpeechBin: the centre channel where there is one, as films
// put dialogue there, held to the range voices are in. It reads that part of
// the file at low priority.
func (s *Session) SpeechLevels(ctx context.Context, audio int, from, length float64) ([]float64, error) {
	src, info, _ := s.Current()
	if info == nil || len(info.Audio) == 0 {
		return nil, errors.New("no audio")
	}
	a := info.Audio[0]
	for _, x := range info.Audio {
		if x.TypeIdx == audio {
			a = x
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel) // the viewer left
	defer stop()
	filter := "highpass=f=200,lowpass=f=3500"
	if a.Channels == 6 || a.Channels == 8 {
		filter = "pan=mono|c0=FC," + filter
	}
	cmd := proc.Command(ctx, s.m.cfg.FFmpeg, "-nostdin", "-v", "error", "-threads", "1", "-ss", fmt.Sprintf("%.3f", from), "-i", BackgroundInput(src),
		"-t", fmt.Sprintf("%.3f", length), "-map", fmt.Sprintf("0:a:%d", a.TypeIdx), "-vn", "-sn", "-af", filter,
		"-ac", "1", "-ar", fmt.Sprint(speechRate), "-f", "s16le", "-")
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	go func() { pw.CloseWithError(proc.Run(cmd, 10)) }()
	defer pr.Close()
	var out []float64
	buf := make([]byte, 2*int(speechRate*SpeechBin))
	for {
		if _, err := io.ReadFull(pr, buf); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return out, nil
			}
			return nil, err
		}
		sq := 0.0
		for i := 0; i < len(buf); i += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(buf[i:]))) / 32768
			sq += v * v
		}
		out = append(out, 10*math.Log10(sq/float64(len(buf)/2)+1e-9))
	}
}
