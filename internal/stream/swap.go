package stream

import (
	"errors"

	"github.com/LTAGROUP/wrentv/internal/media"
)

// ---------- replacing the source of a running transcode ----------

// ErrCannotSwap means the player has to open the new file itself: only a
// transcode can change its input underneath it.
var ErrCannotSwap = errors.New("this playback can't change to another file without restarting")

// SwapOpts is the replacement source.
type SwapOpts struct {
	Src    Source
	Info   *media.Info
	FileID string
	// AudioIndex picks the audio track in the new file. Nil picks one in the
	// language that was playing.
	AudioIndex *int
}

// Swap makes the rest of a transcode from another file, on the same segment
// grid and at the same picture size, so the player carries on without
// noticing. The caller checks that both files are the same cut (their lengths
// agree). The session takes over o.Src and closes the old source; on an error
// o.Src is still the caller's.
func (s *Session) Swap(o SwapOpts) error {
	if s.tx == nil {
		return ErrCannotSwap
	}
	if o.Src == nil || o.Info == nil {
		return errors.New("swap needs a source and what it holds")
	}
	if (s.orig.PrimaryVideo() == nil) != (o.Info.PrimaryVideo() == nil) {
		return ErrCannotSwap
	}
	audio := -1
	if playing := s.audioStream(); playing != nil {
		a := pickAudio(o.Info, playing, o.AudioIndex)
		// Copied audio must be the same kind, or the init file no longer fits.
		if a == nil || (s.Decision.AudioCopy && (a.Codec != playing.Codec || a.SampleRate != playing.SampleRate || a.Channels != playing.Channels)) {
			return ErrCannotSwap
		}
		audio = a.TypeIdx
	}
	t := s.tx
	t.mu.Lock()
	defer t.mu.Unlock()
	if s.ctx.Err() != nil {
		return errStopped
	}
	t.drop(whySwapped)
	t.release() // the new file may cost more or less
	t.resume = -1
	t.recovery = recovery{restarts: t.restarts, lastRoute: t.lastRoute}

	s.srcMu.Lock()
	old := s.Src
	s.Src, s.Info, s.FileID = o.Src, o.Info, o.FileID
	s.encAudio, s.swapped = audio, true
	s.swaps++
	s.srcMu.Unlock()
	s.subMu.Lock()
	for _, run := range s.subRuns {
		if run.read != nil {
			run.read.cancel()
		}
	}
	s.subWin, s.subReads, s.subRuns = nil, nil, nil
	s.subMu.Unlock()
	if old != nil && old != o.Src {
		old.Close()
	}
	return nil
}

func pickAudio(info *media.Info, playing *media.Stream, want *int) *media.Stream {
	var pick *media.Stream
	for i := range info.Audio {
		a := &info.Audio[i]
		if want != nil {
			if a.TypeIdx == *want {
				return a
			}
			continue
		}
		if pick == nil || (pick.Language != playing.Language && a.Language == playing.Language) {
			pick = a
		}
	}
	return pick
}

// subTrack is where the player's subtitle track typeIdx is in the file being
// read now, or -1 if a swapped file hasn't got it.
func (s *Session) subTrack(typeIdx int) int {
	s.srcMu.RLock()
	info, swapped := s.Info, s.swapped
	s.srcMu.RUnlock()
	if !swapped {
		return typeIdx
	}
	want := s.textSubtitle(typeIdx)
	if want == nil {
		return -1
	}
	for _, st := range info.Subtitles {
		if st.TextBased && st.Language == want.Language && st.Forced == want.Forced {
			return st.TypeIdx
		}
	}
	return -1
}
