package api

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/ops"
)

// Every press of play is one attempt, from the request to the end of the
// stream, whether it worked or not, so the owner can see why one didn't.
// Attempts are kept in memory while they change and written in batches.

// Outcomes of an attempt.
const (
	outStarting = "starting"
	outPlaying  = "playing"
	outFinished = "finished"
	outStopped  = "stopped"
	outFailed   = "failed"
	outGaveUp   = "gave_up"
	outSwitched = "switched"
)

// Classes of failure.
const (
	errNoStream   = "no_stream"
	errSourceDown = "source_down"
	errUnreadable = "unreadable"
	errWrongTitle = "wrong_title"
	errBusy       = "busy"
	errEncoder    = "encoder"
	errNetwork    = "network"
	errDenied     = "denied"
)

// Attempt event kinds, making up a play's timeline.
const (
	evPressed = "play.pressed"
	evReady   = "play.ready"
	evPicture = "play.first_picture"
	evStall   = "play.stall"
	evEnded   = "play.ended"
)

const (
	// A pending play not asked about again for this long was given up on.
	gaveUpAfter = time.Minute
	// A retry this soon after an attempt carries on from it.
	retryWindow = 10 * time.Minute
	// Ended attempts stay in memory this long for late reports.
	keepEnded = 30 * time.Minute
)

type attempt struct {
	db.PlayAttempt
	began    time.Time
	asked    time.Time
	inflight int
	// pictured: the player said it showed something.
	pictured bool
	// watched: it played through to the end.
	watched bool
	// proven: the device's earlier failures with this format were cleared.
	proven bool
	dirty  bool
}

func (a *attempt) open() bool { return a.Outcome == outStarting || a.Outcome == outPlaying }

type attemptLog struct {
	mu        sync.Mutex
	byID      map[string]*attempt
	bySession map[string]*attempt
	latest    map[string]*attempt // user|item|device
	flushing  sync.Mutex
}

func newAttemptLog() *attemptLog {
	return &attemptLog{byID: map[string]*attempt{}, bySession: map[string]*attempt{}, latest: map[string]*attempt{}}
}

// playWho is who pressed play on what, for an attempt.
type playWho struct {
	userID, itemID, kind, title, client, device, ip string
	retry                                           bool
	// failedFile is the version the player says broke.
	failedFile string
}

// beginAttempt starts an attempt, or carries on the pending one the same
// player is asking about again.
func (s *Server) beginAttempt(ctx context.Context, w playWho) *attempt {
	l := s.pb().attempts
	key := w.userID + "|" + w.itemID + "|" + w.device
	now := time.Now()
	l.mu.Lock()
	prev := l.latest[key]
	if prev != nil && prev.Outcome == outStarting && prev.SessionID == "" && now.Sub(prev.asked) < gaveUpAfter {
		prev.inflight++
		prev.asked = now
		l.mu.Unlock()
		return prev
	}
	a := &attempt{began: now, asked: now, inflight: 1, dirty: true, PlayAttempt: db.PlayAttempt{
		ID: db.NewID(), UserID: w.userID, ItemID: w.itemID, Kind: w.kind, Title: w.title, Client: w.client, Device: w.device, IP: w.ip,
		StartedAt: db.Now(), Outcome: outStarting, Timings: map[string]int64{}}}
	l.byID[a.ID] = a
	l.latest[key] = a
	l.mu.Unlock()
	if w.retry {
		s.takeOver(ctx, a, prev, w.failedFile)
	}
	return a
}

// takeOver links a retry to the attempt it follows, which is marked
// switched unless it had already failed: that mustn't be hidden.
func (s *Server) takeOver(ctx context.Context, a, prev *attempt, failedFile string) {
	l := s.pb().attempts
	since := db.Now() - int64(retryWindow.Seconds())
	if prev == nil || prev.StartedAt < since {
		old := s.DB.RecentAttempt(ctx, a.UserID, a.ItemID, since)
		if old == nil || old.ID == a.ID {
			return
		}
		l.mu.Lock()
		if prev = l.byID[old.ID]; prev == nil {
			prev = &attempt{PlayAttempt: *old, pictured: old.FirstFrameMs > 0}
			l.byID[old.ID] = prev
		}
		l.mu.Unlock()
	}
	if failedFile != "" {
		l.mu.Lock()
		cp := prev.PlayAttempt
		l.mu.Unlock()
		if cp.FileID == failedFile {
			s.deviceTrouble(ctx, &cp, "")
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	a.PrevID, a.dirty = prev.ID, true
	if prev.Outcome == outPlaying || prev.Outcome == outStopped || prev.Outcome == outStarting {
		if prev.Error == "" {
			prev.Error = "Play was started again."
		}
		prev.Outcome, prev.dirty = outSwitched, true
		if prev.EndedAt == 0 {
			prev.EndedAt = db.Now()
		}
		s.event(&prev.PlayAttempt, ops.Info, ops.StreamSwitched, "Play was started again on another try.", "")
	}
}

// event records a step of an attempt's timeline.
func (s *Server) event(a *db.PlayAttempt, level, kind, message, resolves string) {
	sid := a.SessionID
	if sid == "" {
		sid = a.ID
	}
	s.Ops.Record(ops.Event{Level: level, Area: ops.Playback, Kind: kind, Key: a.ItemID, Message: message,
		UserID: a.UserID, ItemID: a.ItemID, SessionID: sid, Resolves: resolves})
}

// finishRequest notes a play request has been answered (or abandoned).
func (s *Server) finishRequest(a *attempt) {
	l := s.pb().attempts
	l.mu.Lock()
	defer l.mu.Unlock()
	a.inflight--
	a.asked = time.Now()
}

// attemptStep times one part of starting playback.
func (s *Server) attemptStep(a *attempt, name string, took time.Duration) {
	l := s.pb().attempts
	l.mu.Lock()
	defer l.mu.Unlock()
	if a.Timings == nil {
		a.Timings = map[string]int64{}
	}
	a.Timings[name] += took.Milliseconds()
	a.dirty = true
}

// attemptUpdate changes an attempt under the log's lock.
func (s *Server) attemptUpdate(a *attempt, fn func(*attempt)) {
	l := s.pb().attempts
	l.mu.Lock()
	defer l.mu.Unlock()
	fn(a)
	a.dirty = true
}

// attemptPending keeps why the client was asked to come back, which
// explains it if it never does.
func (s *Server) attemptPending(a *attempt, class, message string) {
	s.attemptUpdate(a, func(a *attempt) { a.Error, a.ErrorClass = message, class })
}

// attemptFailed ends an attempt that didn't work. A refusal (rules, limits,
// an admin's stop) is recorded but isn't a problem with the server.
func (s *Server) attemptFailed(a *attempt, class, message string) {
	l := s.pb().attempts
	l.mu.Lock()
	defer l.mu.Unlock()
	s.failLocked(a, class, message)
}

func (s *Server) failLocked(a *attempt, class, message string) {
	if a.Outcome == outFailed {
		return
	}
	a.Outcome, a.Error, a.ErrorClass, a.EndedAt, a.dirty = outFailed, clip(message, 300), class, db.Now(), true
	if a.SessionID == "" {
		s.event(&a.PlayAttempt, ops.Info, evPressed, "Play pressed: "+a.Title, "")
	}
	if class == errDenied {
		s.event(&a.PlayAttempt, ops.Info, evEnded, "Refused: "+a.Error, "")
		return
	}
	s.Ops.Record(ops.Event{Level: ops.Warn, Area: ops.Playback, Kind: ops.PlayFailed, Key: a.ItemID,
		Message: fmt.Sprintf("%s didn't play: %s", a.Title, a.Error), Fix: fixFor(class), Link: "/activity/attempts/" + a.ID,
		UserID: a.UserID, ItemID: a.ItemID, SessionID: cmpOr(a.SessionID, a.ID), Detail: map[string]any{"class": class, "attemptId": a.ID}})
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func fixFor(class string) string {
	switch class {
	case errNoStream:
		return "Check the title's releases, or add another indexer."
	case errSourceDown:
		return "Check the sources page for one that's down."
	case errUnreadable:
		return "Mark the release as bad so another is chosen."
	case errBusy:
		return "Raise the stream or transcode limit."
	case errEncoder:
		return "Test the encoders on the playback page."
	}
	return ""
}

func clip(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// attemptReady notes the session an attempt opened.
func (s *Server) attemptReady(a *attempt, sessionID string) {
	l := s.pb().attempts
	l.mu.Lock()
	defer l.mu.Unlock()
	a.SessionID, a.Outcome, a.Error, a.ErrorClass, a.dirty = sessionID, outPlaying, "", "", true
	a.ReadyMs = time.Since(a.began).Milliseconds()
	l.bySession[sessionID] = a
	s.event(&a.PlayAttempt, ops.Info, evPressed, "Play pressed: "+a.Title, "")
	s.event(&a.PlayAttempt, ops.Info, evReady, fmt.Sprintf("Ready in %.1f s (%s).", float64(a.ReadyMs)/1000, a.Method), ops.PlayFailed)
}

// attemptFor is the attempt behind a session, else the viewer's latest open
// one for the title (older players don't name their session).
func (s *Server) attemptFor(ctx context.Context, sessionID, userID, itemID string) *attempt {
	l := s.pb().attempts
	l.mu.Lock()
	if a := l.bySession[sessionID]; a != nil && a.UserID == userID {
		l.mu.Unlock()
		return a
	}
	var best *attempt
	for _, a := range l.byID {
		if a.UserID == userID && a.ItemID == itemID && a.SessionID != "" && a.open() && (best == nil || a.began.After(best.began)) {
			best = a
		}
	}
	l.mu.Unlock()
	if best != nil || sessionID == "" {
		return best
	}
	// From before a restart: read it back.
	list, _, err := s.DB.Attempts(ctx, db.AttemptQuery{SessionID: sessionID, UserID: userID, Limit: 1})
	if err != nil || len(list) == 0 {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.bySession[sessionID]; a != nil {
		return a
	}
	a := &attempt{PlayAttempt: *list[0], began: time.Unix(list[0].StartedAt, 0), pictured: list[0].FirstFrameMs > 0}
	l.byID[a.ID], l.bySession[sessionID] = a, a
	return a
}

// playerReport is what a progress report says about how playback is going.
type playerReport struct {
	firstFrameMs int64
	stalls       int
	stallMs      int64
	err          string
	state        string
	position     float64
	watched      bool
	bytes        int64
}

// attemptReport updates an attempt from the player, and says whether this
// report is the first sign of trouble.
func (s *Server) attemptReport(a *attempt, r playerReport) (trouble bool) {
	l := s.pb().attempts
	l.mu.Lock()
	defer l.mu.Unlock()
	a.dirty = true
	a.Bytes = max(a.Bytes, r.bytes)
	if r.firstFrameMs > 0 && a.FirstFrameMs == 0 && r.firstFrameMs < int64(time.Hour/time.Millisecond) {
		a.FirstFrameMs, a.pictured = r.firstFrameMs, true
		s.event(&a.PlayAttempt, ops.Info, evPicture, fmt.Sprintf("Picture after %.1f s.", float64(r.firstFrameMs)/1000), "")
	}
	if r.state != "buffering" && r.position > 0 && r.err == "" {
		a.pictured = true
	}
	if r.stalls > a.Stalls {
		trouble = true
		a.Stalls = min(r.stalls, 10000)
		s.event(&a.PlayAttempt, ops.Info, evStall, fmt.Sprintf("Stalled (%d so far).", a.Stalls), "")
	}
	a.StallMs = max(a.StallMs, min(r.stallMs, int64(24*time.Hour/time.Millisecond)))
	a.watched = a.watched || r.watched
	if r.err != "" && a.open() {
		trouble = true
		s.failLocked(a, errorClass(r.err), "The player reported: "+clip(r.err, 200))
	}
	return trouble
}

// errorClass guesses what kind of failure a player's message describes.
func errorClass(msg string) string {
	m := strings.ToLower(msg)
	switch {
	case decodeError(m):
		return errUnreadable
	case strings.Contains(m, "busy") || strings.Contains(m, "too many"):
		return errBusy
	}
	return errNetwork
}

// decodeError says a player's message is about something it can't play,
// rather than about the connection.
func decodeError(msg string) bool {
	m := strings.ToLower(msg)
	for _, w := range []string{"decod", "codec", "unsupported", "not supported", "format", "renderer", "cannot decode"} {
		if strings.Contains(m, w) {
			return true
		}
	}
	return false
}

// soundError says a decoding failure was the sound's, which tells nothing about
// the picture. Android names the part that failed: "MediaCodecAudioRenderer
// error, ... audio/mp4a-latm".
func soundError(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "audio") && !strings.Contains(m, "video")
}

// attemptEnd closes the attempt of a session that has ended. reason is
// "failed", "switched", or anything else for a plain stop. It returns the
// attempt, or nil when there was nothing left to close.
func (s *Server) attemptEnd(sessionID, reason, message string, bytes int64) *db.PlayAttempt {
	l := s.pb().attempts
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.bySession[sessionID]
	if a == nil {
		return nil
	}
	if bytes > a.Bytes {
		a.Bytes, a.dirty = bytes, true
	}
	if !a.open() {
		return nil
	}
	a.dirty = true
	switch {
	case reason == outFailed:
		s.failLocked(a, errorClass(message), cmpOr(message, "Playback failed."))
		cp := a.PlayAttempt
		return &cp
	case reason == outSwitched:
		a.Outcome = outSwitched
	case a.watched:
		a.Outcome = outFinished
	case !a.pictured && a.Bytes < 4<<20:
		a.Outcome = outGaveUp
	default:
		a.Outcome = outStopped
	}
	a.EndedAt = db.Now()
	s.event(&a.PlayAttempt, ops.Info, evEnded, "Ended: "+strings.ReplaceAll(a.Outcome, "_", " ")+".", "")
	cp := a.PlayAttempt
	return &cp
}

// sweepAttempts gives up on pending plays nobody asks about any more, and
// forgets long-ended ones.
func (s *Server) sweepAttempts() {
	l := s.pb().attempts
	l.mu.Lock()
	defer l.mu.Unlock()
	for id, a := range l.byID {
		if a.Outcome == outStarting && a.SessionID == "" && a.inflight <= 0 && time.Since(a.asked) > gaveUpAfter {
			a.Outcome, a.EndedAt, a.dirty = outGaveUp, db.Now(), true
			s.event(&a.PlayAttempt, ops.Info, evPressed, "Play pressed: "+a.Title, "")
			s.event(&a.PlayAttempt, ops.Info, evEnded, "The viewer left before it was ready.", "")
		}
		if !a.open() && !a.dirty && time.Since(time.Unix(a.EndedAt, 0)) > keepEnded {
			delete(l.byID, id)
			if a.SessionID != "" && l.bySession[a.SessionID] == a {
				delete(l.bySession, a.SessionID)
			}
			for k, x := range l.latest {
				if x == a {
					delete(l.latest, k)
				}
			}
		}
	}
}

// flushAttempts writes what has changed.
func (s *Server) flushAttempts(ctx context.Context) {
	l := s.pb().attempts
	l.flushing.Lock()
	defer l.flushing.Unlock()
	l.mu.Lock()
	var batch []db.PlayAttempt
	var from []*attempt
	for _, a := range l.byID {
		if a.dirty {
			cp := a.PlayAttempt
			cp.Timings = map[string]int64{}
			for k, v := range a.Timings {
				cp.Timings[k] = v
			}
			batch, from = append(batch, cp), append(from, a)
			a.dirty = false
		}
	}
	l.mu.Unlock()
	if err := s.DB.SaveAttempts(ctx, batch); err != nil {
		slog.Warn("couldn't record play attempts", "count", len(batch), "err", err)
		l.mu.Lock()
		for _, a := range from {
			a.dirty = true
		}
		l.mu.Unlock()
	}
}
