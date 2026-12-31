package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/auth"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/stream"
)

// Sessions are saved as they're opened, so a player that asks for one after
// a restart finds it again under the same address and carries on.

const (
	// A session unused this long is gone for good.
	resumeFor = 12 * time.Hour
	// A session in use is noted this often at most.
	seenEvery = time.Minute
	// Sessions rebuilt at once, so a restart with many viewers doesn't open
	// every source together.
	restoreSlots = 4
	// One that couldn't be rebuilt isn't tried again for this long.
	restoreRetry = 15 * time.Second
	// When that may pass, as a source is often slow just after a start, it's
	// tried again this soon, and its player told to wait this long in all.
	restoreAgain = 2 * time.Second
	restoreGrace = 10 * time.Second
)

// savedState is what rebuilding a session needs.
type savedState struct {
	Request   playRequest    `json:"request"` // as the player asked, caps included
	Decision  media.Decision `json:"decision"`
	Kbps      int            `json:"kbps"`
	MaxWidth  int            `json:"maxWidth"`
	Position  float64        `json:"position"`
	Client    string         `json:"client"`
	IP        string         `json:"ip"`
	DeviceID  string         `json:"deviceId"`
	AttemptID string         `json:"attemptId"`
	Limits    savedLimits    `json:"limits"`
}

type savedEntry struct {
	userID, itemID, fileID string
	state                  savedState
	seen, written          time.Time
}

// restoreFail is a session that couldn't be rebuilt.
type restoreFail struct {
	first, last time.Time
	passing     bool // it may work in a moment
}

// waiting says whether its player should ask again rather than give up.
func (f restoreFail) waiting() bool { return f.passing && time.Since(f.first) < restoreGrace }

func (f restoreFail) recent() bool {
	if f.waiting() {
		return time.Since(f.last) < restoreAgain
	}
	return time.Since(f.last) < restoreRetry
}

type savedLog struct {
	mu        sync.Mutex
	m         map[string]*savedEntry
	restoring map[string]chan struct{}
	failed    map[string]restoreFail
	slots     chan struct{}
}

func newSavedLog() *savedLog {
	return &savedLog{m: map[string]*savedEntry{}, restoring: map[string]chan struct{}{}, failed: map[string]restoreFail{},
		slots: make(chan struct{}, restoreSlots)}
}

// saveSession keeps a session just opened.
func (s *Server) saveSession(ctx context.Context, sid, userID, itemID, fileID string, st savedState) {
	now := time.Now()
	l := s.pb().saved
	l.mu.Lock()
	l.m[sid] = &savedEntry{userID: userID, itemID: itemID, fileID: fileID, state: st, seen: now, written: now}
	l.mu.Unlock()
	b, _ := json.Marshal(st)
	if err := s.DB.SaveSession(context.WithoutCancel(ctx), db.SavedSession{ID: sid, UserID: userID, ItemID: itemID, FileID: fileID,
		State: string(b), CreatedAt: now.Unix(), LastSeenAt: now.Unix()}); err != nil {
		slog.Warn("couldn't save the session for a restart", "err", err)
	}
}

// sessionSeen notes a session's stream is being read.
func (s *Server) sessionSeen(sid string) {
	l := s.pb().saved
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.m[sid]; e != nil {
		e.seen = time.Now()
	}
}

// sessionAt notes where a viewer has got to.
func (s *Server) sessionAt(sid string, pos float64) {
	l := s.pb().saved
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.m[sid]; e != nil && pos > 0 {
		e.seen, e.state.Position = time.Now(), pos
	}
}

// sessionFile notes a session now reads another file. What its player was
// told describes the first one, so it can't be rebuilt from the new one: after
// a restart the player asks to play again instead.
func (s *Server) sessionFile(sid, fileID string) {
	l := s.pb().saved
	l.mu.Lock()
	if e := l.m[sid]; e != nil {
		e.fileID = fileID
	}
	l.mu.Unlock()
	if err := s.DB.DeleteSavedSession(context.Background(), sid); err != nil {
		slog.Warn("couldn't drop a changed session", "err", err)
	}
}

func (s *Server) savedEntry(sid string) (e savedEntry, ok bool) {
	l := s.pb().saved
	l.mu.Lock()
	defer l.mu.Unlock()
	if x := l.m[sid]; x != nil {
		return *x, true
	}
	return savedEntry{}, false
}

func (s *Server) sessionsOnDevice(device string) []string {
	l := s.pb().saved
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for sid, e := range l.m {
		if e.state.DeviceID == device {
			out = append(out, sid)
		}
	}
	return out
}

// forgetSession drops a session that was stopped or ended: it stays gone.
func (s *Server) forgetSession(ctx context.Context, sid string) {
	l := s.pb().saved
	l.mu.Lock()
	delete(l.m, sid)
	l.mu.Unlock()
	if err := s.DB.DeleteSavedSession(context.WithoutCancel(ctx), sid); err != nil {
		slog.Debug("forget session", "err", err)
	}
}

// forgetUserSessions stops a user's saved playbacks coming back after they
// were signed out.
func (s *Server) forgetUserSessions(ctx context.Context, userIDs ...string) {
	l := s.pb().saved
	l.mu.Lock()
	for sid, e := range l.m {
		if slices.Contains(userIDs, e.userID) {
			delete(l.m, sid)
		}
	}
	l.mu.Unlock()
	for _, id := range userIDs {
		_ = s.DB.DeleteSavedSessionsFor(context.WithoutCancel(ctx), id)
	}
}

// flushSaved writes sessions in use that weren't written lately; all writes
// every one, as the server shuts down.
func (s *Server) flushSaved(ctx context.Context, all bool) {
	type due struct {
		sid, fileID, state string
		seen               int64
	}
	l := s.pb().saved
	l.mu.Lock()
	var list []due
	for sid, e := range l.m {
		if e.seen.After(e.written) && (all || time.Since(e.written) >= seenEvery) {
			b, _ := json.Marshal(e.state)
			list = append(list, due{sid, e.fileID, string(b), e.seen.Unix()})
			e.written = time.Now()
		}
	}
	l.mu.Unlock()
	for _, d := range list {
		if err := s.DB.TouchSession(ctx, d.sid, d.fileID, d.state, d.seen); err != nil {
			slog.Debug("touch session", "err", err)
		}
	}
}

// restoreSession rebuilds a saved session under its old id, once however
// many requests ask. nil when it can't or mustn't be.
func (s *Server) restoreSession(r *http.Request, sid string) *stream.Session {
	done := s.startRestore(sid, s.clientIP(r))
	if done == nil {
		return s.Streams.Get(sid)
	}
	select {
	case <-done:
		return s.Streams.Get(sid)
	case <-r.Context().Done():
		return nil
	}
}

// restoreLater says whether a session that couldn't be rebuilt just now may
// still be, so its player should wait.
func (s *Server) restoreLater(sid string) bool {
	l := s.pb().saved
	l.mu.Lock()
	defer l.mu.Unlock()
	f, ok := l.failed[sid]
	return ok && f.waiting()
}

// startRestore begins rebuilding a session, unless that's already going on,
// and returns what closes when it's over. nil when there is nothing to do.
func (s *Server) startRestore(sid, ip string) chan struct{} {
	if s.pb().stopping.Load() {
		return nil
	}
	l := s.pb().saved
	l.mu.Lock()
	defer l.mu.Unlock()
	if s.Streams.Get(sid) != nil || l.failed[sid].recent() {
		return nil
	}
	done := l.restoring[sid]
	if done == nil {
		done = make(chan struct{})
		l.restoring[sid] = done
		safe.Go("session restore", func() {
			ok, passing := false, false
			defer func() {
				l.mu.Lock()
				delete(l.restoring, sid)
				was, again := l.failed[sid]
				for k, f := range l.failed {
					if k == sid || time.Since(f.last) > restoreRetry {
						delete(l.failed, k)
					}
				}
				if !ok && len(l.failed) < 1000 {
					f := restoreFail{first: time.Now(), last: time.Now(), passing: passing}
					if again && was.passing && time.Since(was.last) < restoreRetry {
						f.first = was.first
					}
					l.failed[sid] = f
				}
				l.mu.Unlock()
				close(done)
			}()
			l.slots <- struct{}{}
			defer func() { <-l.slots }()
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			err := s.rebuild(ctx, sid, ip)
			ok = err == nil
			var p passingError
			passing = errors.As(err, &p)
			if err != nil && !errors.Is(err, db.ErrNotFound) {
				slog.Info("couldn't restore a session", "err", err)
			}
		})
	}
	return done
}

// LibrariesOf says which libraries a user may watch from, for the watchlist
// their tracker is synced with.
func (s *Server) LibrariesOf(ctx context.Context, userID string) (func(libraryID string) bool, error) {
	u, err := s.DB.UserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	p, err := s.principalOf(ctx, u)
	if err != nil {
		return nil, err
	}
	return p.CanAccess, nil
}

// principalOf is what a user may reach now, for a session without a sign-in.
func (s *Server) principalOf(ctx context.Context, u *db.User) (*auth.Principal, error) {
	var p *auth.Principal
	if s.Devices != nil {
		var err error
		if p, err = s.Devices.PrincipalOf(ctx, u); err != nil {
			return nil, err
		}
	} else {
		p = &auth.Principal{User: u, Role: "admin"}
		acct := s.DB.AccountOf(ctx, u.ID)
		if a, err := s.DB.UserByID(ctx, acct); err != nil {
			return nil, err
		} else if !u.IsAdmin && a.IsAdmin {
			p.Role = "user" // a profile on an admin's account: every library, no admin
		} else if !u.IsAdmin {
			libs, err := s.DB.LibraryAccess(ctx, acct)
			if err != nil {
				return nil, err
			}
			p = &auth.Principal{User: u, Role: "user", LibraryIDs: libs}
			if libs == nil {
				p.LibraryIDs = []string{}
			}
		}
	}
	return s.withStreamingAccess(ctx, p), nil
}

// passingError is a failure that may be over in a moment.
type passingError struct{ error }

func (e passingError) Unwrap() error { return e.error }

var errNotAllowed = errors.New("no longer allowed to watch this")

// rebuild opens a saved session again, checking the viewer may still watch
// it: rules, access and limits may have changed while the server was down.
func (s *Server) rebuild(ctx context.Context, sid, ip string) error {
	if err := s.Streams.Settle(ctx, sid); err != nil {
		return err
	}
	saved, err := s.DB.SavedSession(ctx, sid)
	if err != nil {
		return err
	}
	if time.Since(time.Unix(saved.LastSeenAt, 0)) > resumeFor {
		s.forgetSession(ctx, sid)
		return db.ErrNotFound
	}
	var st savedState
	if err := json.Unmarshal([]byte(saved.State), &st); err != nil {
		return err
	}
	u, err := s.DB.UserByID(ctx, saved.UserID)
	if err != nil {
		return err
	}
	p, err := s.principalOf(ctx, u)
	if err != nil {
		return err
	}
	rules := s.rulesFor(ctx, p)
	if why := s.allowedNow(rules, ip); why != "" {
		return errNotAllowed
	}
	if s.playLimitsFor(ctx, rules, st.DeviceID, ip).tighter(st.Limits) {
		return errNotAllowed
	}
	ictx := ctx
	if l, ok := ratingLimit(rules); ok {
		ictx = db.WithRatingLimit(ctx, l)
	}
	it, err := s.DB.GetItem(ictx, saved.ItemID)
	if err != nil || !p.CanAccess(it.LibraryID) {
		return errNotAllowed
	}
	f, err := s.DB.GetFile(ctx, saved.FileID)
	if err != nil {
		return err
	}
	if err := s.admitPlayback(u, it.ID); err != nil {
		return err
	}
	src, err := s.openSource(ctx, f)
	if err != nil {
		return passingError{err}
	}
	opened := false
	defer func() {
		if !opened {
			src.Close()
		}
	}()
	info, err := s.ensureProbe(ctx, f, src)
	if err != nil {
		return passingError{err}
	}
	var kf []float64
	if st.Decision.Method == media.MethodRemux {
		if kf, err = s.ensureKeyframes(ctx, f, src); err != nil {
			return passingError{err}
		}
	}
	// Stopped while this was being done: it stays stopped.
	if _, killed := s.act().killed(sid); killed {
		return errNotAllowed
	}
	if _, err := s.DB.SavedSession(ctx, sid); err != nil {
		return err
	}
	sess, err := s.Streams.Create(stream.NewSessionOpts{ID: sid, UserID: u.ID, ItemID: it.ID, FileID: f.ID, Src: src, Info: info,
		Decision: st.Decision, Keyframes: kf, KbpsTarget: st.Kbps, MaxWidth: st.MaxWidth})
	if err != nil {
		return err
	}
	opened = true
	s.watchSource(src, info, it, u.ID, sid, f.ID)
	now := time.Now()
	l := s.pb().saved
	l.mu.Lock()
	l.m[sid] = &savedEntry{userID: u.ID, itemID: it.ID, fileID: f.ID, state: st, seen: now}
	l.mu.Unlock()
	s.act().started(sid, st.IP, st.Client)
	if f.StreamID != "" {
		s.plays().handed(u.ID, sid, f.ID)
	}
	s.startThumbs(f, src, info, sess)
	s.reopenAttempt(ctx, sid, u.ID, it.ID)
	slog.Info("playback session restored", "id", stream.ShortID(sid))
	return nil
}

// reopenAttempt carries on the attempt of a restored session.
func (s *Server) reopenAttempt(ctx context.Context, sid, userID, itemID string) {
	a := s.attemptFor(ctx, sid, userID, itemID)
	if a == nil {
		return
	}
	s.attemptUpdate(a, func(a *attempt) {
		if a.SessionID == sid {
			a.Outcome, a.Error, a.ErrorClass, a.EndedAt = outPlaying, "", "", 0
		}
	})
	s.event(&a.PlayAttempt, "info", evReady, "Picked up again after a restart.", "")
}
