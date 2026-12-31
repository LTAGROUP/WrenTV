package api

import (
	"cmp"
	"context"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/onlinesubs"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/stream"
)

// A viewer who turns subtitles on gets some. When the file's own don't load,
// or it has none in their language, the best match on the subtitle sites is
// fetched and checked against the file: its own text track in any language
// where it has one, else where people are heard speaking. One that belongs to
// another cut or episode is passed over for the next. The video never waits;
// players show the state while this runs.

// Where an automatic subtitle has got to.
const (
	autoLoading   = "loading"   // seeing whether the file's own track reads
	autoSearching = "searching" // asking the subtitle sites
	autoChecking  = "checking"  // one is on, and being checked
	autoRetrying  = "retrying"  // the last one didn't fit
	autoOwn       = "own"       // the file's own track is fine
	autoOn        = "on"
	autoNone      = "none" // nothing fits, or there's nothing to try
)

const (
	// autoTries is how many subtitles are fetched for a file and language
	// before giving up: the sites allow few downloads a day.
	autoTries = 4
	// siteTries is how many of those one site gets before the others' turn.
	siteTries = 2
	// ownWait is how long the file's own track has to show a line.
	ownWait = 20 * time.Second
	// judgeWait is how long a subtitle is checked before it's taken on trust.
	judgeWait = 3 * time.Minute
	// siteRest is how long a site that has given its day's downloads is left.
	siteRest = 6 * time.Hour
	// Speech is listened to for this long, from a little past the viewer.
	speechLength = 240.0
)

// autoSub is one file's and language's search.
type autoSub struct {
	mu      sync.Mutex
	state   string
	message string
	track   *subtitleTrack // the one to show, once there is one
	key     string
	over    bool
	at      time.Time
	started int // downloads made
}

type autoSubs struct {
	mu   sync.Mutex
	m    map[string]*autoSub
	rest map[string]time.Time // sites out of downloads, until
}

func (a *autoSub) set(state, message string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.state, a.message, a.at = state, message, time.Now()
	a.over = state == autoOwn || state == autoOn || state == autoNone
}

type autoView struct {
	State   string         `json:"state"`
	Message string         `json:"message,omitempty"`
	Track   *subtitleTrack `json:"track,omitempty"`
	Done    bool           `json:"done"`
}

func (a *autoSub) view() autoView {
	a.mu.Lock()
	defer a.mu.Unlock()
	return autoView{State: a.state, Message: a.message, Track: a.track, Done: a.over}
}

type autoRequest struct {
	SessionID string `json:"sessionId"`
	Language  string `json:"language"`
	// Track is the file's own track the viewer turned on, checked first.
	Track *int `json:"track"`
	// Wrong: the subtitle showing is the wrong one, so another is found.
	Wrong bool `json:"wrong"`
}

// handleAutoSubtitles starts finding a session's subtitles in a language
// (POST), or says how that's going (GET, with sid and lang).
func (s *Server) handleAutoSubtitles(w http.ResponseWriter, r *http.Request) {
	it, ok := s.itemFor(r)
	if !ok {
		writeErr(w, 404, "not found")
		return
	}
	req := autoRequest{SessionID: r.URL.Query().Get("sid"), Language: r.URL.Query().Get("lang")}
	if r.Method == http.MethodPost {
		if err := decode(r, &req); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	sess := s.Streams.Get(req.SessionID)
	if sess == nil || sess.ItemID != it.ID || sess.UserID != principal(r).User.ID {
		writeErr(w, 404, "that playback has ended")
		return
	}
	lang := db.NormalizeLang(req.Language)
	if lang == "" {
		prefs, _ := s.playPrefs(r.Context(), sess.UserID)
		lang = firstNonEmpty(db.NormalizeLang(prefs.SubtitleLanguage), "en")
	}
	key := sess.ID + "|" + currentFile(sess) + "|" + lang
	as := &s.autoSubs
	as.mu.Lock()
	defer as.mu.Unlock()
	if as.m == nil {
		as.m, as.rest = map[string]*autoSub{}, map[string]time.Time{}
	}
	a := as.m[key]
	if r.Method == http.MethodGet {
		if a == nil {
			writeErr(w, 404, "no subtitles are being looked for")
			return
		}
		writeJSON(w, 200, a.view())
		return
	}
	if a != nil && !a.view().Done {
		writeJSON(w, 202, a.view())
		return
	}
	for k, x := range as.m {
		if v := x.view(); v.Done && time.Since(x.at) > time.Hour {
			delete(as.m, k)
		}
	}
	next := &autoSub{state: autoLoading, at: time.Now()}
	if req.Wrong {
		next.state = autoRetrying
		if a != nil && a.key != "" {
			_ = s.DB.SetSubtitleFit(r.Context(), currentFile(sess), a.key, lang, false)
			next.started = a.started
			if a.started >= autoTries {
				next.started = autoTries - 1 // asked for by hand: one more
			}
		}
	} else if req.Track == nil {
		next.state = autoSearching
	}
	as.m[key] = next
	view := next.view()
	safe.Go("automatic subtitles", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
		defer cancel()
		go func() {
			select {
			case <-sess.Done():
				cancel()
			case <-ctx.Done():
			}
		}()
		// Whatever happens, players stop waiting.
		defer func() {
			if !next.view().Done {
				next.set(autoNone, "Subtitles couldn’t be loaded.")
			}
		}()
		s.findSubtitle(ctx, sess, it, lang, req, next)
	})
	writeJSON(w, 202, view)
}

func (s *Server) findSubtitle(ctx context.Context, sess *stream.Session, it *db.Item, lang string, req autoRequest, a *autoSub) {
	if req.Track != nil && !req.Wrong && ownTrackReads(ctx, sess, *req.Track) {
		a.set(autoOwn, "")
		return
	}
	if !s.Subtitles.Enabled() {
		a.set(autoNone, "Those subtitles didn’t load, and no subtitle site is set up on this server.")
		return
	}
	fileID := currentFile(sess)
	fits, _ := s.DB.SubtitleFits(ctx, fileID)
	// One that fitted before is used at once.
	kept, _ := s.DB.OnlineSubtitles(ctx, it.ID)
	for _, o := range kept {
		if fits[o.Key] && db.NormalizeLang(o.Language) == lang && s.showAuto(ctx, sess, it, a, o.Key) {
			a.set(autoOn, "")
			return
		}
	}
	if !req.Wrong {
		a.set(autoSearching, "")
	}
	imdb, season, episode := s.imdbTarget(ctx, it)
	f, _ := s.DB.GetFile(ctx, fileID)
	release, hash := s.fileFor(ctx, f, sess)
	sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	rs, err := s.Subtitles.Search(sctx, onlinesubs.Query{IMDBID: imdb, Season: season, Episode: episode, Languages: []string{lang}, Release: release, Hash: hash})
	cancel()
	if err != nil {
		slog.Info("automatic subtitles: search failed", "title", it.Title, "err", err)
		a.set(autoNone, "The subtitle sites couldn’t be searched just now.")
		return
	}
	spent := false
	for _, r := range onlinesubs.Turns(rs, siteTries) {
		if ctx.Err() != nil || a.started >= autoTries {
			break
		}
		key := subtitleKey(r.Provider, r.ID)
		if fit, known := fits[key]; known && !fit || db.NormalizeLang(r.Language) != lang {
			continue
		}
		if s.resting(r.Provider) {
			spent = true
			continue
		}
		_, err := os.Stat(filepath.Join(s.onlineSubsDir(), key+".vtt"))
		if err != nil {
			a.started++
		}
		if _, err := s.fetchSubtitle(ctx, it, r.Provider, r.ID); err != nil {
			slog.Info("automatic subtitles: fetch failed", "title", it.Title, "site", r.Provider, "err", err)
			if onlinesubs.Spent(err) {
				s.rest(r.Provider)
				spent = true
				a.started--
			}
			continue
		}
		name := []rune(strings.TrimSpace(r.Name))
		if err := s.DB.AddOnlineSubtitle(ctx, db.OnlineSubtitle{ItemID: it.ID, Key: key, Provider: r.Provider, Language: r.Language, Name: string(name[:min(len(name), 200)])}); err != nil {
			return
		}
		if !s.showAuto(ctx, sess, it, a, key) {
			return
		}
		a.set(autoChecking, "")
		verdict := s.judgeSubtitle(ctx, sess, key, lang, r.MatchesFile)
		slog.Info("automatic subtitles", "title", it.Title, "language", lang, "subtitle", r.Name, "site", r.Provider, "fits", verdict == onlinesubs.Fits, "wrong", verdict == onlinesubs.Wrong)
		if ctx.Err() != nil {
			return
		}
		if verdict == onlinesubs.Wrong {
			_ = s.DB.SetSubtitleFit(ctx, fileID, key, lang, false)
			a.mu.Lock()
			a.track = nil
			a.mu.Unlock()
			a.set(autoRetrying, "")
			continue
		}
		if verdict == onlinesubs.Fits {
			_ = s.DB.SetSubtitleFit(ctx, fileID, key, lang, true)
		}
		a.set(autoOn, "")
		return
	}
	switch {
	case spent:
		a.set(autoNone, "The subtitle sites have no downloads left today. Try again later.")
	case len(rs) == 0:
		a.set(autoNone, "No subtitles were found online for this.")
	default:
		a.set(autoNone, "None of the subtitles online fit this version.")
	}
}

// ownTrackReads reports whether one of the file's own tracks has lines to
// show. A picture track, or one still being read, is given the benefit of
// the doubt.
func ownTrackReads(ctx context.Context, sess *stream.Session, track int) bool {
	info := sess.Original()
	found := false
	if info != nil {
		for _, st := range info.Subtitles {
			if st.TypeIdx == track {
				found = true
				if !st.TextBased {
					return true
				}
			}
		}
	}
	if !found {
		return false
	}
	for t := time.Now(); time.Since(t) < ownWait; {
		text, complete, _, err := sess.SubtitleText(track)
		if err != nil {
			return false
		}
		if n := len(onlinesubs.ParseVTT(text, complete)); n > 0 || complete {
			return n > 0
		}
		select {
		case <-ctx.Done():
			return true
		case <-time.After(time.Second):
		}
	}
	return true
}

// showAuto puts a fetched subtitle up as the one to show.
func (s *Server) showAuto(ctx context.Context, sess *stream.Session, it *db.Item, a *autoSub, key string) bool {
	for _, t := range s.onlineTracks(ctx, it.ID, sess.ID) {
		if strings.HasSuffix(t.URL, "/online/"+key+".vtt") {
			a.mu.Lock()
			a.track, a.key = &t, key
			a.mu.Unlock()
			return true
		}
	}
	return false
}

func (s *Server) resting(site string) bool {
	s.autoSubs.mu.Lock()
	defer s.autoSubs.mu.Unlock()
	return time.Now().Before(s.autoSubs.rest[site])
}

func (s *Server) rest(site string) {
	s.autoSubs.mu.Lock()
	defer s.autoSubs.mu.Unlock()
	s.autoSubs.rest[site] = time.Now().Add(siteRest)
}

// judgeSubtitle checks a fetched subtitle against the file being played, and
// keeps it lined up with it when it fits. trusted is one the site says was
// made for this very release.
func (s *Server) judgeSubtitle(ctx context.Context, sess *stream.Session, key, lang string, trusted bool) onlinesubs.Verdict {
	b, err := os.ReadFile(filepath.Join(s.onlineSubsDir(), key+".vtt"))
	if err != nil {
		return onlinesubs.Unsure
	}
	cues := onlinesubs.ParseVTT(string(b), true)
	if len(cues) < 5 {
		return onlinesubs.Wrong // an empty or broken file
	}
	ref, sameLang, ok := syncReference(sess, lang)
	if !ok {
		if trusted {
			return onlinesubs.Fits
		}
		return s.judgeBySpeech(ctx, sess, key, cues)
	}
	for t := time.Now(); time.Since(t) < judgeWait; {
		text, complete, done, err := sess.SubtitleText(ref)
		if err != nil {
			if trusted {
				return onlinesubs.Fits
			}
			return s.judgeBySpeech(ctx, sess, key, cues)
		}
		refCues := onlinesubs.ParseVTT(text, complete)
		refEnd := math.Inf(1)
		if !complete {
			refEnd = 0
			if n := len(refCues); n > 0 {
				refEnd = refCues[n-1].Start
			}
		}
		if v, _ := onlinesubs.Judge(cues, refCues, sameLang, refEnd); v != onlinesubs.Unsure || complete {
			return v
		}
		select {
		case <-ctx.Done():
			return onlinesubs.Unsure
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
	return onlinesubs.Unsure
}

// judgeBySpeech checks a subtitle against where people are heard speaking
// in the few minutes ahead of the viewer, which are about to be read anyway.
func (s *Server) judgeBySpeech(ctx context.Context, sess *stream.Session, key string, cues []onlinesubs.Cue) onlinesubs.Verdict {
	_, info, fileID := sess.Current()
	if info == nil {
		return onlinesubs.Unsure
	}
	path := s.syncedPath(key, fileID)
	defer s.listen(sess, path)()
	// Opening titles have little speech, so not the very start.
	from := 60.0
	if _, pos, _, _, ok, _ := s.act().live(sess); ok {
		from = math.Max(from, pos+5)
	}
	verdict := onlinesubs.Unsure
	for range 2 {
		if info.Duration > 0 {
			from = math.Max(math.Min(from, info.Duration-speechLength-120), 0)
		}
		level, err := sess.SpeechLevels(ctx, sess.Decision.AudioIndex, from, speechLength)
		if err != nil {
			slog.Debug("listening for speech", "file", fileID, "err", err)
			return onlinesubs.Unsure
		}
		v, heard := onlinesubs.JudgeSpeech(cues, onlinesubs.Speech{From: from, Bin: stream.SpeechBin, Level: level})
		if v == onlinesubs.Fits {
			s.settleSpeed(sess, path, cues, heard)
			return v
		}
		// One bad stretch may be a loud scene; two in a row aren't.
		if v == onlinesubs.Wrong && verdict == onlinesubs.Wrong {
			return v
		}
		verdict = v
		from += speechLength
	}
	return onlinesubs.Unsure
}

func (s *Server) syncedPath(key, fileID string) string {
	return filepath.Join(s.onlineSubsDir(), "synced", key+"-"+fileID+syncedSuffix)
}

// listened holds the subtitles checked against a session's speech, by session
// and the path of the lined-up copy to come: true while that's going on.
var listened sync.Map

func (s *Server) listening(sess *stream.Session, path string) (busy, ever bool) {
	v, ok := listened.Load(sess.ID + path)
	return ok && v.(bool), ok
}

// listen marks a check as going on until the func it returns is called.
func (s *Server) listen(sess *stream.Session, path string) (done func()) {
	k := sess.ID + path
	listened.Store(k, true)
	return func() {
		listened.Store(k, false)
		time.AfterFunc(12*time.Hour, func() { listened.Delete(k) })
	}
}

// listenInBackground lines a subtitle the viewer chose up with where people
// are heard speaking, as those the server chooses are when they're checked.
// False when there's too little in it to go by.
func (s *Server) listenInBackground(sess *stream.Session, key string, cues []onlinesubs.Cue) bool {
	if _, info, _ := sess.Current(); info == nil || len(cues) < 5 {
		return false
	}
	// Marked before the check starts, for a player that asks again at once.
	if _, busy := listened.LoadOrStore(sess.ID+s.syncedPath(key, currentFile(sess)), true); busy {
		return true
	}
	safe.Go("subtitle timing", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		s.judgeBySpeech(ctx, sess, key, cues)
	})
	return true
}

// settling holds subtitles being checked further on in the file, by the path
// of the lined-up copy to come, with how they're lined up until then.
var settling sync.Map

// settleSpeed keeps a subtitle that fits what was heard in one place. One made
// for another frame rate fits there too and drifts off later (by seven seconds
// over two hours between 23.976 and 24), so somewhere far from it is listened
// to as well. It's shown as it is meanwhile.
func (s *Server) settleSpeed(sess *stream.Session, path string, cues []onlinesubs.Cue, here onlinesubs.Heard) {
	if _, busy := settling.LoadOrStore(path, onlinesubs.Retime(here.Speed, here.Off)); busy {
		return
	}
	_, info, fileID := sess.Current()
	safe.Go("subtitle speed", func() {
		defer settling.Delete(path)
		al := onlinesubs.Retime(here.Speed, here.Off)
		failed := false
		for _, from := range farFrom(here.At, info.Duration) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			level, err := sess.SpeechLevels(ctx, sess.Decision.AudioIndex, from, speechLength)
			cancel()
			if err != nil {
				// The viewer left, or the file can't be read there.
				slog.Debug("listening for a subtitle's speed", "file", fileID, "err", err)
				failed = true
				continue
			}
			v, there := onlinesubs.JudgeSpeech(cues, onlinesubs.Speech{From: from, Bin: stream.SpeechBin, Level: level})
			if v != onlinesubs.Fits {
				continue
			}
			if d, ok := onlinesubs.Drift(here, there); ok {
				al = d
			} else {
				al = onlinesubs.Parts(here, there)
			}
			failed = false
			break
		}
		if failed {
			return // the next play finds out
		}
		s.keepSynced(path, sess, cues, al)
	})
}

// farFrom lists where to listen in a file besides at, the furthest first;
// none in a file too short for a difference to show.
func farFrom(at, duration float64) []float64 {
	// Not the credits, nor the opening titles.
	first, last := 120.0, duration*0.9-speechLength
	var out []float64
	for _, from := range []float64{last, first, (first + last) / 2} {
		if from >= 0 && math.Abs(from+speechLength/2-at) >= onlinesubs.MinDrift {
			out = append(out, from)
		}
	}
	slices.SortStableFunc(out, func(a, b float64) int {
		return cmp.Compare(math.Abs(b+speechLength/2-at), math.Abs(a+speechLength/2-at))
	})
	return out[:min(len(out), 2)]
}
