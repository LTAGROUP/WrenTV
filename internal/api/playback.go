package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/ops"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/stream"
	"github.com/LTAGROUP/wrentv/internal/streaming"
)

// What playback keeps between requests.
type playbackState struct {
	attempts *attemptLog
	saved    *savedLog

	mu       sync.Mutex
	nextDone map[string]time.Time // user|item whose next episode was got ready
	backups  map[string]time.Time // sessions whose next version was got ready
	replay   map[string]time.Time // sessions whose player must ask for play again
	swapped  map[string]map[string]bool
	aside    map[string]time.Time // versions whose source couldn't be reached
	broke    map[string]time.Time // when a session's source first failed

	started  sync.Once
	picking  atomic.Bool   // playbacks are being picked up after a restart
	picked   chan struct{} // closed once they are
	stopping atomic.Bool
	stop     chan struct{} // closed when the server begins to stop
	stopOnce sync.Once
}

func (s *Server) pb() *playbackState {
	s.pbOnce.Do(func() {
		s.pbState = &playbackState{stop: make(chan struct{}), picked: make(chan struct{}), attempts: newAttemptLog(), saved: newSavedLog(), nextDone: map[string]time.Time{},
			backups: map[string]time.Time{}, replay: map[string]time.Time{}, swapped: map[string]map[string]bool{}, broke: map[string]time.Time{}, aside: map[string]time.Time{}}
	})
	return s.pbState
}

const playbackTick = 2 * time.Second

// openRecords tidies what the last run left, once.
func (s *Server) openRecords(ctx context.Context) {
	s.pb().started.Do(func() {
		if err := s.DB.PruneSavedSessions(ctx, time.Now().Add(-resumeFor).Unix()); err != nil {
			slog.Warn("saved sessions", "err", err)
		}
		if err := s.DB.CloseAbandonedAttempts(ctx); err != nil {
			slog.Warn("play attempts", "err", err)
		}
	})
}

// RunPlayback writes what playback has noted, and tidies it, until ctx ends.
func (s *Server) RunPlayback(ctx context.Context) {
	st := s.pb()
	s.openRecords(ctx)
	tick := time.NewTicker(playbackTick)
	defer tick.Stop()
	pruned := time.Now()
	for {
		select {
		case <-ctx.Done():
			last, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			s.flushAttempts(last)
			s.flushSaved(last, true)
			return
		case <-tick.C:
		}
		s.sweepAttempts()
		s.flushAttempts(ctx)
		s.flushSaved(ctx, false)
		if time.Since(pruned) > time.Hour {
			pruned = time.Now()
			_ = s.DB.PruneSavedSessions(ctx, pruned.Add(-resumeFor).Unix())
			st.forgetOld()
		}
	}
}

func (st *playbackState) forgetOld() {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, m := range []map[string]time.Time{st.backups, st.replay, st.broke, st.aside} {
		for k, at := range m {
			if time.Since(at) > resumeFor {
				delete(m, k)
				delete(st.swapped, k)
			}
		}
	}
}

// PrepareShutdown writes playback down and keeps the sessions that are about
// to be closed, so they carry on after the restart. Call it before closing
// the stream manager.
func (s *Server) PrepareShutdown(ctx context.Context) {
	st := s.pb()
	st.stopping.Store(true)
	// Live updates never finish on their own, and would hold up the stop.
	st.stopOnce.Do(func() { close(st.stop) })
	s.flushAttempts(ctx)
	s.flushSaved(ctx, true)
}

// SessionEnded is the stream manager's OnEnd.
func (s *Server) SessionEnded(sess *stream.Session, why string) {
	st := s.pb()
	if st.stopping.Load() || why == stream.EndShutdown {
		return
	}
	reason := outStopped
	if why == stream.EndReplaced {
		reason = outSwitched
	}
	s.attemptEnd(sess.ID, reason, "", sess.Delivery().Bytes)
	s.forgetSession(context.Background(), sess.ID)
	st.mu.Lock()
	delete(st.backups, sess.ID)
	delete(st.swapped, sess.ID)
	delete(st.broke, sess.ID)
	st.mu.Unlock()
}

// stopReason reads why a player says it stopped.
func stopReason(q string) (reason, message string) {
	word, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(q)), ":")
	switch strings.TrimSpace(word) {
	case "error", "failed":
		return outFailed, "The player stopped after an error: " + clip(q, 200)
	case "switch", "switched", "quality", "audio", "version":
		return outSwitched, ""
	}
	return outStopped, ""
}

// askReplay tells a player whose source broke, where the server can't change
// it underneath, to ask to play again. Players already do that when a stream
// fails; the header says it's worth doing.
func (s *Server) askReplay(w http.ResponseWriter, r *http.Request, sid, path string) bool {
	st := s.pb()
	st.mu.Lock()
	_, ok := st.replay[sid]
	st.mu.Unlock()
	if !ok || strings.HasSuffix(path, ".vtt") || strings.HasSuffix(path, ".m3u8") {
		return false
	}
	w.Header().Set("X-WrenTV-Next", "replay")
	writeJSON(w, http.StatusGone, map[string]string{"error": "This stream stopped working. Play again to use another one.", "next": "replay"})
	return true
}

// otherVersions are the versions of a title besides those already tried,
// within the viewer's height limit and, when length is known, of the same cut.
func (s *Server) otherVersions(ctx context.Context, it *db.Item, userID string, tried map[string]bool, length float64) []*db.MediaFile {
	files, err := s.playableFiles(ctx, it)
	if err != nil {
		return nil
	}
	maxHeight := 0
	if u, err := s.DB.UserByID(ctx, userID); err == nil {
		maxHeight = s.rulesOf(ctx, u).MaxHeight
	}
	if pins, strict := s.pins(ctx, it.ID); strict {
		files = onlyPinned(files, pins)
	}
	var out []*db.MediaFile
	for _, f := range files {
		if tried[f.ID] || (maxHeight > 0 && heightClass(f) > maxHeight) {
			continue
		}
		if d := fileLength(f); length > 0 && d > 0 && (d-length > lengthSlack || length-d > lengthSlack) {
			continue
		}
		out = append(out, f)
	}
	return out
}

func (s *Server) sessionCaps(sid string) media.ClientCaps {
	if e, ok := s.savedEntry(sid); ok {
		return e.state.Request.Caps
	}
	return warmCaps
}

// bestFor picks the version a session should have next: what its viewer's
// quality profile and device would have been given on pressing play.
func (s *Server) bestFor(ctx context.Context, sid, userID, itemID string, files []*db.MediaFile) *db.MediaFile {
	req := playRequest{Caps: s.sessionCaps(sid), backups: s.backups(ctx, itemID)}
	if e, ok := s.savedEntry(sid); ok && s.Streaming != nil {
		p := s.Streaming.ProfileFor(ctx, userID, e.state.DeviceID, isLocal(e.state.IP))
		files, req.prefer = s.byProfile(ctx, p, files, "")
		bad := e.state.Limits.badVideo
		req.avoid = func(f *db.MediaFile) bool { return failedOn(bad, f) }
	}
	return chooseFile(files, req)
}

// prepareBackup gets the next version ready at the first sign of trouble, so
// changing to it is quick.
func (s *Server) prepareBackup(ctx context.Context, it *db.Item, userID, sid, fileID string) {
	st := s.pb()
	st.mu.Lock()
	_, done := st.backups[sid]
	st.backups[sid] = time.Now()
	st.mu.Unlock()
	if done {
		return
	}
	caps := s.sessionCaps(sid)
	ctx = context.WithoutCancel(ctx)
	safe.Go("backup version", func() {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		files := s.otherVersions(ctx, it, userID, map[string]bool{fileID: true}, 0)
		if len(files) > 0 {
			s.prepare(s.bestFor(ctx, sid, userID, it.ID, files), caps)
		}
	})
}

// watchSource keeps a source that's being watched well fed, and gets another
// version ready when part of it turns out to be missing further on, so the
// change is quick if the viewer gets there.
func (s *Server) watchSource(src stream.Source, info *media.Info, it *db.Item, userID, sid, fileID string) {
	w, ok := src.(interface{ Watch(float64, func()) })
	if !ok || info == nil || info.Duration <= 0 {
		return
	}
	w.Watch(float64(src.Size())/info.Duration, func() {
		ctx := context.Background()
		if len(s.otherVersions(ctx, it, userID, map[string]bool{fileID: true}, 0)) == 0 {
			s.Streaming.TopUp(it)
			return
		}
		s.prepareBackup(ctx, it, userID, sid, fileID)
	})
}

// swapWithin bounds finding another source: the player is waiting on it.
const swapWithin = 25 * time.Second

// SourceFailed is the stream manager's OnSourceFailed. A conversion carries on
// from another version at the same place; anything else is asked to replay.
func (s *Server) SourceFailed(sess *stream.Session, cause error) bool {
	ctx, cancel := context.WithTimeout(context.Background(), swapWithin)
	defer cancel()
	_, info, fileID := sess.Current()
	it, err := s.DB.GetItem(ctx, sess.ItemID)
	if err != nil {
		return false
	}
	if sess.Decision.Method != media.MethodTranscode {
		s.sourceBroke(sess.ID)
		s.prepareBackup(ctx, it, sess.UserID, sess.ID, fileID)
		return false
	}
	st := s.pb()
	st.mu.Lock()
	if st.swapped[sess.ID] == nil {
		st.swapped[sess.ID] = map[string]bool{}
	}
	st.swapped[sess.ID][fileID] = true
	tried := map[string]bool{}
	for k := range st.swapped[sess.ID] {
		tried[k] = true
	}
	st.mu.Unlock()
	if len(tried) > s.maxSwitches() || info == nil {
		s.sourceBroke(sess.ID)
		return false
	}
	old, _ := s.DB.GetFile(ctx, fileID)
	for files := s.otherVersions(ctx, it, sess.UserID, tried, info.Duration); len(files) > 0 && ctx.Err() == nil; {
		f := s.bestFor(ctx, sess.ID, sess.UserID, it.ID, files)
		tried[f.ID] = true
		if err := s.swapTo(ctx, sess, f, info.Duration); err != nil {
			slog.Info("couldn't change to another version", "session", stream.ShortID(sess.ID), "file", f.ID, "err", err)
			var rest []*db.MediaFile
			for _, x := range files {
				if x.ID != f.ID {
					rest = append(rest, x)
				}
			}
			files = rest
			continue
		}
		s.sessionFile(sess.ID, f.ID)
		if src, info, id := sess.Current(); id == f.ID {
			s.watchSource(src, info, it, sess.UserID, sess.ID, f.ID)
		}
		if f.StreamID != "" {
			s.plays().handed(sess.UserID, sess.ID, f.ID)
		}
		// Another version reads fine, so it was the old one and not the network.
		if old != nil && old.StreamID != "" && s.Streaming != nil {
			s.Streaming.PlaybackFailed(ctx, old.StreamID)
		}
		if a := s.attemptFor(ctx, sess.ID, sess.UserID, sess.ItemID); a != nil {
			s.attemptUpdate(a, func(a *attempt) { a.FileID, a.StreamID, a.Height = f.ID, f.StreamID, fileHeight(f) })
			s.event(&a.PlayAttempt, ops.Info, ops.StreamSwitched, "The source failed; carried on from another version.", "")
		}
		return true
	}
	// Nothing to change to here: the player can still look for more.
	s.sourceBroke(sess.ID)
	return false
}

const (
	// A source that fails again within this long is given up on. Failures
	// closer together than one are the same failure, seen by two requests.
	brokeAgain = 2 * time.Minute
	brokeOnce  = time.Second
)

// sourceBroke asks a session's player to play again once its source has
// failed twice. The first is often a hiccup, which the next request gets past.
func (s *Server) sourceBroke(sid string) {
	st := s.pb()
	st.mu.Lock()
	defer st.mu.Unlock()
	now := time.Now()
	switch since := now.Sub(st.broke[sid]); {
	case since < brokeOnce:
	case since < brokeAgain:
		st.replay[sid] = now
	default:
		st.broke[sid] = now
	}
}

func (s *Server) swapTo(ctx context.Context, sess *stream.Session, f *db.MediaFile, length float64) error {
	src, err := s.openSource(ctx, f)
	if err != nil {
		return err
	}
	info, err := s.ensureProbe(ctx, f, src)
	if err == nil && (info.Duration-length > lengthSlack || length-info.Duration > lengthSlack) {
		err = errors.New("it's a different length")
	}
	if err == nil {
		err = sess.Swap(stream.SwapOpts{Src: src, Info: info, FileID: f.ID})
	}
	if err != nil {
		src.Close()
	}
	return err
}

// followProgress records how a playback is going from a progress report, and
// gets ready what's likely to be needed next.
func (s *Server) followProgress(r *http.Request, it *db.Item, sid string, duration float64, report playerReport) {
	ctx, u := r.Context(), principal(r).User
	a := s.attemptFor(ctx, sid, u.ID, it.ID)
	if a != nil && sid == "" {
		s.attemptUpdate(a, func(a *attempt) { sid = a.SessionID })
	}
	fileID := ""
	if sess := s.Streams.Get(sid); sess != nil && sess.UserID == u.ID {
		s.sessionAt(sid, report.position)
		report.bytes = sess.Delivery().Bytes
		_, _, fileID = sess.Current()
	}
	s.notePaused(u.ID, it.ID, sid, report.state)
	if a != nil {
		if s.attemptReport(a, report) && fileID != "" {
			s.prepareBackup(ctx, it, u.ID, sid, fileID)
		}
		var cp db.PlayAttempt
		prove := false
		s.attemptUpdate(a, func(a *attempt) {
			cp = a.PlayAttempt
			// Half a minute in, what the device failed at before works.
			if report.err == "" && report.position > 30 && !a.proven && time.Since(a.began) > 30*time.Second {
				a.proven, prove = true, true
			}
		})
		if report.err != "" {
			s.deviceTrouble(ctx, &cp, report.err)
		}
		if prove {
			s.deviceWorked(ctx, &cp)
		}
	}
	if it.Kind == "episode" && duration > 0 && report.err == "" {
		done := report.position / duration
		if done >= nextAt || (done >= 0.5 && duration-report.position < nextLeftSec) {
			s.prepareNext(ctx, it, u, deviceID(r, u.AccountKey()), s.sessionCaps(sid))
		}
	}
}

// createFailure is the status and class of a session that couldn't open.
func createFailure(err error) (int, string) {
	if errors.Is(err, stream.ErrTranscodeBusy) || errors.Is(err, stream.ErrClosing) {
		return http.StatusServiceUnavailable, errBusy
	}
	return http.StatusInternalServerError, errEncoder
}

// ---------- admin ----------

func (s *Server) handlePlayback(w http.ResponseWriter, r *http.Request) {
	devices, err := s.DB.Devices(r.Context(), "")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"slots": s.Streams.Slots(), "hardware": s.Streams.HW(), "devices": devices})
}

func (s *Server) handleTestEncoders(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	// ?redetect=1 looks for the graphics encoder again first, after a driver
	// is fixed or the setting changed.
	if r.URL.Query().Get("redetect") == "1" {
		s.Streams.ReDetect()
	}
	writeJSON(w, 200, map[string]any{"tests": s.Streams.TestEncoders(ctx), "hardware": s.Streams.HW()})
}

// handleBadRelease stops the release an attempt played from being picked again.
func (s *Server) handleBadRelease(w http.ResponseWriter, r *http.Request) {
	s.flushAttempts(r.Context())
	a, err := s.DB.Attempt(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, 404, "attempt not found")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		if err := decode(r, &req); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	if a.StreamID == "" || s.Streaming == nil {
		writeErr(w, 400, "this play didn't use a release")
		return
	}
	err = s.Streaming.BlockStream(r.Context(), a.StreamID, clip(strings.TrimSpace(req.Reason), 200))
	if err != nil {
		writeErr(w, 404, "that release isn't stored any more: block it from the title's releases")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// currentFile is the file a session reads now.
func currentFile(sess *stream.Session) string {
	_, _, id := sess.Current()
	return id
}

// byProfile keeps the versions a quality profile permits, all of them if it
// permits none, and ranks them. The built-in default changes nothing: the
// usual choice already follows the server's settings. A version asked for by
// id is kept whatever the profile says.
func (s *Server) byProfile(ctx context.Context, p streaming.Profile, files []*db.MediaFile, asked string) ([]*db.MediaFile, func(*db.MediaFile) int) {
	if p.ID == "" {
		return files, nil
	}
	info := map[string]streaming.FileInfo{}
	var allowed []*db.MediaFile
	for _, f := range files {
		fi := streaming.FileInfo{Name: filepath.Base(f.Path), Height: heightClass(f), Size: f.Size}
		if f.StreamID != "" {
			if st, err := s.DB.GetStream(ctx, f.StreamID); err == nil {
				fi.Name, fi.Quality = cmpOr(st.Release, st.FileName), st.Quality
			}
		}
		if fi.Quality == "" && fi.Height > 0 {
			fi.Quality = strconv.Itoa(fi.Height) + "p"
		}
		info[f.ID] = fi
		if p.Allows(fi) || f.ID == asked {
			allowed = append(allowed, f)
		}
	}
	if len(allowed) == 0 {
		allowed = files
	}
	return allowed, func(f *db.MediaFile) int { return p.Rank(info[f.ID]) }
}

// pins are the stored streams of the release an admin pinned for a title, and
// whether nothing else may play.
func (s *Server) pins(ctx context.Context, itemID string) (map[string]bool, bool) {
	if s.Streaming == nil {
		return nil, false
	}
	return s.Streaming.PinnedStreams(ctx, itemID)
}

func onlyPinned(files []*db.MediaFile, pins map[string]bool) []*db.MediaFile {
	var out []*db.MediaFile
	for _, f := range files {
		if f.StreamID != "" && pins[f.StreamID] {
			out = append(out, f)
		}
	}
	return out
}

// preferPinned narrows the versions to the pinned release where there is
// one, keeping a version the viewer asked for by id.
func preferPinned(files []*db.MediaFile, pins map[string]bool, asked string) []*db.MediaFile {
	out := onlyPinned(files, pins)
	if len(out) == 0 {
		return files
	}
	for _, f := range files {
		if f.ID == asked && !pins[f.StreamID] {
			out = append(out, f)
		}
	}
	return out
}

// firstChoice are the versions play would pick from, for getting one ready
// before anyone asks. Empty when the only release allowed isn't there.
func (s *Server) firstChoice(ctx context.Context, itemID string, files []*db.MediaFile) []*db.MediaFile {
	pins, strict := s.pins(ctx, itemID)
	if strict {
		return onlyPinned(files, pins)
	}
	return preferPinned(files, pins, "")
}

// notePaused tells the stream manager whether a viewer is paused, so a pause
// still counts as watching and the encoder can rest. Older players don't name
// their session, so all of theirs for the title are told.
func (s *Server) notePaused(userID, itemID, sid, state string) {
	for _, x := range s.Streams.List() {
		if x.UserID == userID && x.ItemID == itemID && (sid == "" || x.ID == sid) {
			x.SetPaused(state == "paused")
		}
	}
}

// asideFor is how long a version whose source couldn't be reached is passed
// over for the title's others.
const asideFor = 90 * time.Second

// setAside passes over a version for a while, without holding it against it.
func (s *Server) setAside(fileID string) {
	st := s.pb()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.aside[fileID] = time.Now()
}

// withinReach leaves out the versions set aside; all of them if none is left.
func (s *Server) withinReach(files []*db.MediaFile) (left []*db.MediaFile, some bool) {
	st := s.pb()
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, f := range files {
		if at, ok := st.aside[f.ID]; !ok || time.Since(at) > asideFor {
			left = append(left, f)
		}
	}
	if len(left) == 0 {
		return files, false
	}
	return left, true
}

func (s *Server) backups(ctx context.Context, itemID string) map[string]bool {
	if s.Streaming == nil {
		return nil
	}
	return s.Streaming.Backups(ctx, itemID)
}
