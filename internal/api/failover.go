package api

import (
	"sync"
	"time"
)

// playLog remembers which streamed files each viewer was handed, so a
// "this version failed" report only counts from someone who played it, and
// once for each time they were handed it: one viewer can't drop a stream
// everyone shares by repeating themselves.
type playLog struct {
	mu   sync.Mutex
	seen map[string][]playNote // user id + file id
	// switches are the reports accepted lately, by user id + title id.
	switches map[string][]time.Time
}

type playNote struct {
	at       time.Time
	session  string
	reported bool
}

const (
	// playReportWindow is how long after a play its failure can be reported.
	playReportWindow = 12 * time.Hour
	// A viewer may change stream this often for one title within an hour.
	defaultMaxSwitches = 6
	switchWindow       = time.Hour
)

func (s *Server) plays() *playLog {
	s.playsOnce.Do(func() { s.playLog = &playLog{seen: map[string][]playNote{}, switches: map[string][]time.Time{}} })
	return s.playLog
}

func (s *Server) maxSwitches() int {
	if s.Cfg != nil {
		if n := s.Cfg.Snapshot().Playback.MaxSwitches; n > 0 {
			return n
		}
	}
	return defaultMaxSwitches
}

// handed notes that a session was opened on a file for a viewer.
func (l *playLog) handed(userID, sessionID, fileID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.seen) > 2000 {
		for k, n := range l.seen {
			if time.Since(n[len(n)-1].at) > playReportWindow {
				delete(l.seen, k)
			}
		}
		for k, t := range l.switches {
			if time.Since(t[len(t)-1]) > switchWindow {
				delete(l.switches, k)
			}
		}
	}
	k := userID + "\x00" + fileID
	notes := append(l.seen[k], playNote{at: time.Now(), session: sessionID})
	if len(notes) > 20 {
		notes = notes[len(notes)-20:]
	}
	l.seen[k] = notes
}

// claimFailure reports whether the viewer played the file lately, hasn't
// already reported that play, and hasn't changed stream too often for this
// title.
func (l *playLog) claimFailure(userID, itemID, fileID string, limit int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := userID + "\x00" + itemID
	recent := l.switches[t][:0:0]
	for _, at := range l.switches[t] {
		if time.Since(at) < switchWindow {
			recent = append(recent, at)
		}
	}
	l.switches[t] = recent
	if len(recent) >= limit {
		return false
	}
	notes := l.seen[userID+"\x00"+fileID]
	for i := len(notes) - 1; i >= 0; i-- {
		if n := &notes[i]; !n.reported && time.Since(n.at) <= playReportWindow {
			n.reported = true
			l.switches[t] = append(recent, time.Now())
			return true
		}
	}
	return false
}
