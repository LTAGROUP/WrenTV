package stream

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/LTAGROUP/wrentv/internal/safe"
)

// ---------- upkeep while a session runs ----------

var tendEvery = time.Second

// staleAfter is how far past the encode-ahead a segment is kept after the
// player has gone somewhere else, in seconds.
const staleAfter = 60.0

// tend looks after a session until it ends.
func (s *Session) tend() {
	defer s.tending.Done()
	t := time.NewTicker(tendEvery)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
		}
		_ = safe.Call("session upkeep", func() error {
			if s.tx != nil {
				s.tx.tick()
				s.prune("tx", int(s.lastSeg.Load()))
			}
			if s.remux != nil {
				s.prune("v", int(s.lastSeg.Load()))
				s.prune("a", int(s.lastAudio.Load()))
			}
			return nil
		})
	}
}

// pin keeps a segment from being pruned until the returned function is called.
func (s *Session) pin(path string) func() {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	s.pins[path]++
	return func() {
		s.pinMu.Lock()
		defer s.pinMu.Unlock()
		if s.pins[path]--; s.pins[path] <= 0 {
			delete(s.pins, path)
		}
	}
}

// busy says whether a segment is being made or sent right now.
func (s *Session) busy() bool {
	s.pinMu.Lock()
	defer s.pinMu.Unlock()
	return len(s.pins) > 0
}

func (s *Session) segmentPath(track string, n int) string {
	if s.tx != nil || track == "" {
		track = "tx"
	}
	return filepath.Join(s.dir, track, strconv.Itoa(n)+".m4s")
}

// prune removes a rendition's segments well behind the viewer, and ones far
// ahead left over from before a seek. Both are made again if asked for. Init
// files stay.
func (s *Session) prune(track string, last int) {
	if last < 0 || last >= len(s.plan) {
		return
	}
	dir := filepath.Join(s.dir, track)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	l := s.m.limits()
	at := s.plan[last].start
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".m4s")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(name)
		if err != nil || n < 0 || n >= len(s.plan) {
			continue
		}
		p := s.plan[n]
		if p.end >= at-float64(l.KeepBehindSec) && p.start <= at+float64(l.AheadSec)+staleAfter {
			continue
		}
		path := filepath.Join(dir, e.Name())
		s.pinMu.Lock()
		if s.pins[path] == 0 {
			_ = os.Remove(path)
		}
		s.pinMu.Unlock()
	}
}
