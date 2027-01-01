package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/library"
	"github.com/LTAGROUP/wrentv/internal/markers"
	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/stream"
	"github.com/LTAGROUP/wrentv/internal/streaming"
	"github.com/LTAGROUP/wrentv/internal/thumbs"
)

type playRequest struct {
	// FileID is the version to play, "auto" for the server's own choice, or
	// "" for that or the one remembered for this viewer and device.
	FileID     string           `json:"fileId"`
	AudioIndex *int             `json:"audioIndex"`
	Caps       media.ClientCaps `json:"caps"`
	MaxWidth   int              `json:"maxWidth"`
	// Retry is a play started again after it failed: the stream's link is
	// resolved afresh instead of reused.
	Retry bool `json:"retry"`
	// FailedFileID is the version that broke while playing; another plays
	// if there is one.
	FailedFileID string `json:"failedFileId"`
	// AudioProblem is why the player asks for the sound converted, when the
	// original didn't play there. It is only logged and shown: unlike a
	// failed play, it isn't held against the file.
	AudioProblem string `json:"audioProblem"`

	// avoid marks versions this device couldn't play, which are chosen last.
	avoid func(*db.MediaFile) bool
	// prefer ranks versions by the viewer's quality profile; higher wins.
	prefer func(*db.MediaFile) int
	// like ranks versions by how like the last episode's they are; it decides
	// between ones that are otherwise as good.
	like func(*db.MediaFile) int
	// backups are the streams of the kind the owner put second.
	backups map[string]bool
}

type subtitleTrack struct {
	Index    int    `json:"index"`
	Language string `json:"language,omitempty"`
	Title    string `json:"title,omitempty"`
	Codec    string `json:"codec"`
	Forced   bool   `json:"forced"`
	Default  bool   `json:"default"`
	URL      string `json:"url,omitempty"` // WebVTT, for text subtitles
}

type playResponse struct {
	Status    string          `json:"status"` // "ready" or "pending"
	Message   string          `json:"message,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Engine    string          `json:"engine,omitempty"`
	Method    media.Method    `json:"method,omitempty"`
	URL       string          `json:"url,omitempty"`
	Decision  *media.Decision `json:"decision,omitempty"`
	Duration  float64         `json:"duration,omitempty"`
	Resume    float64         `json:"resumePosition,omitempty"`
	Info      *media.Info     `json:"info,omitempty"`
	Subtitles []subtitleTrack `json:"subtitles,omitempty"`
	// OnlineSubtitles: subtitle sites can be searched for this title.
	OnlineSubtitles bool `json:"onlineSubtitles,omitempty"`
	// SubtitleIndex is the track to show from the viewer's preferences, or -1 for off.
	SubtitleIndex int `json:"subtitleIndex"`
	// AutoSubtitles is the viewer's subtitle language when the file has none
	// in it and the subtitle sites can be tried (see handleAutoSubtitles).
	AutoSubtitles string `json:"autoSubtitles,omitempty"`
	FileID        string `json:"fileId,omitempty"`
	// Chapters and the skippable intro/credits of the file being played.
	Chapters []media.Chapter `json:"chapters"`
	Markers  media.Markers   `json:"markers"`
	// Versions are the item's files; clients offer them as a picker.
	Versions []versionView `json:"versions,omitempty"`
	// Thumbs are frames for the seek bar, when the server can make them.
	Thumbs *thumbsView `json:"thumbs,omitempty"`
}

// thumbsView: frame n (url + n + ".jpg") shows the picture at n × interval seconds.
type thumbsView struct {
	URL      string  `json:"url"`
	Interval float64 `json:"interval"`
	Width    int     `json:"width"`
}

type versionView struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Height int    `json:"height"`
}

func versionViews(files []*db.MediaFile) []versionView {
	out := []versionView{}
	for _, v := range files {
		out = append(out, versionView{ID: v.ID, Label: versionLabel(v), Height: fileHeight(v)})
	}
	return out
}

// handleVersions lists an item's versions as the player offers them. A
// streamed title's lookup goes on after play starts, so players ask again
// while "looking" is true, and when their picker opens. "markers" are the
// skippable parts of what the viewer is playing, by file.
func (s *Server) handleVersions(w http.ResponseWriter, r *http.Request) {
	it, ok := s.itemFor(r)
	if !ok || (it.Kind != "movie" && it.Kind != "episode") {
		writeErr(w, 404, "playable item not found")
		return
	}
	files, checking, err := s.offeredFiles(r.Context(), it)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	u := principal(r).User
	files = s.shownVersions(r.Context(), u.ID, deviceID(r, u.AccountKey()), it, files)
	markers := s.playingMarkers(r.Context(), u.ID, it)
	// Asked after that, which can start the reading.
	looking := checking || s.Streaming != nil && s.Streaming.Looking(it.ID) || readingOthers(it.ID)
	writeJSON(w, 200, map[string]any{"versions": versionViews(files), "looking": looking, "markers": markers})
}

// handlePlay picks a file, decides how the client should play it and opens a session.
// Streamed titles whose streams are still being looked up return status
// "pending"; clients show the message and retry. Every press is recorded as
// an attempt, however it ends.
func (s *Server) handlePlay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := principal(r)
	it, ok := s.itemFor(r)
	playable := ok && (it.Kind == "movie" || it.Kind == "episode")
	var req playRequest
	badBody := decode(r, &req)
	who := playWho{userID: p.User.ID, itemID: chi.URLParam(r, "id"), client: clip(clientName(r), 60), device: deviceID(r, p.User.AccountKey()),
		ip: s.clientIP(r), retry: req.Retry || req.FailedFileID != "", failedFile: req.FailedFileID}
	if playable {
		who.itemID, who.kind, who.title = it.ID, it.Kind, s.attemptTitle(ctx, it)
	}
	a := s.beginAttempt(ctx, who)
	defer s.finishRequest(a)
	defer func() {
		if v := recover(); v != nil {
			s.attemptFailed(a, errUnreadable, "The server hit an internal error starting this.")
			panic(v)
		}
	}()
	fail := func(code int, class, msg string) {
		// A player that hung up isn't told, and didn't see a failure.
		if ctx.Err() == nil {
			s.attemptFailed(a, class, msg)
		}
		writeErr(w, code, msg)
	}
	pend := func(class, msg string) {
		if time.Since(a.began) > playPatience {
			fail(http.StatusFailedDependency, class, "This is taking too long to start. Try again, or pick another version.")
			return
		}
		s.attemptPending(a, class, msg)
		writeJSON(w, 202, playResponse{Status: "pending", Message: msg})
	}
	if !playable {
		fail(404, errDenied, "playable item not found")
		return
	}
	if badBody != nil {
		fail(400, errDenied, badBody.Error())
		return
	}
	if len(req.Caps.Engines) == 0 {
		req.Caps.Engines = []string{"avplayer"}
	}
	s.seeDevice(r, p.User.AccountKey(), req.Caps)
	if err := s.admitPlayback(p.User, it.ID); err != nil {
		fail(http.StatusTooManyRequests, errDenied, err.Error())
		return
	}
	// A player that retries after an admin stopped it mustn't just start again.
	if msg, stopped := s.act().refused(p.User.ID, it.ID); stopped {
		fail(http.StatusForbidden, errDenied, msg)
		return
	}
	rules := s.rulesFor(ctx, p)
	if why := s.allowedNow(rules, who.ip); why != "" {
		fail(http.StatusForbidden, errDenied, why)
		return
	}
	limits := s.playLimitsFor(ctx, rules, who.device, who.ip)
	streamed := s.isStreamLibrary(ctx, it.LibraryID)
	// steps times each part of starting playback, for the attempt.
	t0, last := time.Now(), time.Now()
	left := func() time.Duration { return max(time.Until(t0.Add(playBudget)), 0) }
	step := func(name string) {
		s.attemptStep(a, name, time.Since(last))
		last = time.Now()
	}
	if streamed {
		if !s.limitsFor(p.User).CanStream {
			fail(http.StatusForbidden, errDenied, "streaming isn't available on this server")
			return
		}
		// Look up streams on first play; wait a little so a quick lookup
		// starts playback at once, else the client retries.
		ready, err := s.Streaming.Ensure(ctx, it, left())
		step("lookup")
		if !ready {
			if err != nil {
				if local, _ := s.DB.FileEquivalent(ctx, it); local == nil {
					class := errSourceDown
					if errors.Is(err, streaming.ErrNoStreams) || errors.Is(err, streaming.ErrDisabled) {
						class = errNoStream
					}
					msg := streamErrMessage(err)
					if soon, date := s.comingSoon(ctx, it); soon && class == errNoStream {
						msg = notOutMessage(date)
					}
					fail(http.StatusFailedDependency, class, msg)
					return
				}
			} else {
				pend(errNoStream, "Finding a stream…")
				return
			}
		}
	}
	files, err := s.playableFiles(ctx, it)
	if err != nil || len(files) == 0 {
		pend(errNoStream, "Finding a source…")
		return
	}
	if req.FileID == autoFile {
		req.FileID = ""
		if err := s.DB.ForgetSource(ctx, p.User.ID, who.device, it.ID, it.ShowID); err != nil {
			slog.Warn("forget source", "item", it.ID, "err", err)
		}
	}
	named := req.FileID // the version the player asked for
	rc := s.recall(ctx, p.User.ID, who.device, it)
	pins, strict := s.pins(ctx, it.ID)
	if strict {
		if files = onlyPinned(files, pins); len(files) == 0 {
			fail(http.StatusFailedDependency, errNoStream, "the release chosen for this title isn't available right now")
			return
		}
	}
	if req.FailedFileID != "" {
		files, req = s.skipFailed(ctx, p.User.ID, it.ID, files, req)
		if len(files) == 0 {
			_, _ = s.Streaming.Ensure(ctx, it, 0)
			pend(errNoStream, "Finding another stream…")
			return
		}
	}
	within, some := s.withinReach(files)
	if !some && streamed && s.Streaming.LookingUp(it.ID) {
		pend(errSourceDown, "Trying another source…")
		return
	}
	files = within
	// A height limit drops the bigger versions; with only those, one is
	// scaled down.
	scale := false
	if limits.maxHeight > 0 {
		var within []*db.MediaFile
		for _, f := range files {
			if heightClass(f) <= limits.maxHeight {
				within = append(within, f)
			}
		}
		if len(within) > 0 {
			files = within
		} else {
			scale = true
			req.MaxWidth = lower(req.MaxWidth, limits.maxHeight*16/9)
		}
	}
	// A version the viewer picked before is kept like one they ask for now.
	keep := req.FileID
	if keep == "" {
		if f := rc.picked(ctx, files); f != nil {
			keep = f.ID
		}
	}
	files = preferPinned(files, pins, keep)
	rc.asked = askedFor(req)
	choice := req
	choice.Caps.MaxKbps = lower(choice.Caps.MaxKbps, limits.maxKbps)
	choice.avoid = func(f *db.MediaFile) bool { return failedOn(limits.badVideo, f) }
	choice.backups = s.backups(ctx, it.ID)
	if s.Streaming != nil {
		profile := s.Streaming.ProfileFor(ctx, p.User.ID, who.device, isLocal(who.ip))
		files, choice.prefer = s.byProfile(ctx, profile, files, keep)
		limits.preferDirect = limits.preferDirect || profile.Spec.PreferDirectPlay
	}
	f := rc.choose(ctx, files, choice, p.User.ID, it.ID)
	asked := req // what the player asked, kept for a restart
	req.Caps = limits.adjust(choice.Caps, f)
	req.MaxWidth = choice.MaxWidth
	if scale {
		req.Caps.ForceTranscode = true
	}
	s.attemptUpdate(a, func(a *attempt) {
		a.FileID, a.StreamID, a.Height = f.ID, f.StreamID, fileHeight(f)
		a.Release = filepath.Base(f.Path)
	})
	if f.StreamID != "" {
		if st, err := s.DB.GetStream(ctx, f.StreamID); err == nil {
			s.attemptUpdate(a, func(a *attempt) {
				a.Release, a.SourceKind, a.SourceProvider, a.SourceAddon = cmpOr(st.Release, st.FileName), st.Kind, st.Provider, st.Addon
			})
		}
	}
	if req.Retry && f.StreamID != "" && s.Streaming != nil {
		s.Streaming.Invalidate(f.StreamID)
	}
	// One that's too slow, to get ready or to open, is passed over for a
	// while, however it was chosen, so what's played instead isn't it again.
	// The next one starts getting ready at once, not at the player's next ask.
	slowAt := time.Now().Add(prepPatience)
	giveWay := func() bool {
		s.setAside(f.ID)
		if rest, more := s.withinReach(files); more {
			next := rc.choose(ctx, rest, choice, p.User.ID, it.ID)
			if caps := limits.adjust(choice.Caps, next); next.StreamID != "" && !s.prepared(ctx, next, caps) {
				s.prepping(next, caps)
			}
			return true
		}
		return !strict && s.Streaming.FindBackup(it, f.StreamID)
	}
	if f.StreamID != "" && !s.prepared(ctx, f, req.Caps) {
		// Probing a stream and indexing its keyframes can take a while:
		// it's done apart from this request, which hands back to the
		// client rather than run past its timeout. The title's page may
		// already be doing it, and this joins that.
		pr := s.prepping(f, req.Caps)
		slowAt = pr.at.Add(prepPatience)
		t := time.NewTimer(max(min(left(), time.Until(slowAt)), 0))
		select {
		case <-pr.done:
			t.Stop()
			if fresh, err := s.DB.GetFile(ctx, f.ID); err == nil {
				f = fresh
			}
			// Gone altogether is for opening it, below, to find out.
			if _, err := s.DB.GetStream(ctx, f.StreamID); err == nil && f.Probe == "" && giveWay() {
				pend(errSourceDown, "Trying another source…")
				return
			}
		case <-t.C:
			if time.Since(pr.at) >= prepPatience && giveWay() {
				slog.Info("stream too slow to start, trying another", "item", it.ID, "file", f.ID)
				if _, more := s.withinReach(files); more {
					pr.stop() // it would only take connections from the other
				}
				pend(errSourceDown, "Trying another source…")
				return
			}
			pend(errSourceDown, "Getting the stream ready…")
			return
		case <-ctx.Done():
			t.Stop()
			return
		}
		step("prepare")
	}

	src, slow, err := s.openWithin(ctx, f, slowAt, giveWay)
	step("open")
	if slow {
		slog.Info("stream too slow to open, trying another", "item", it.ID, "file", f.ID)
		pend(errSourceDown, "Trying another source…")
		return
	}
	if f.StreamID != "" && errors.Is(err, streaming.ErrUnavailable) {
		// The stored stream went away: find another.
		_, _ = s.Streaming.Ensure(ctx, it, 0)
		pend(errSourceDown, "Finding another stream…")
		return
	}
	if errors.Is(err, streaming.ErrBusy) {
		w.Header().Set("Retry-After", "5")
		fail(http.StatusServiceUnavailable, errBusy, "The server is playing as many streams as it allows. Try again shortly.")
		return
	}
	if err != nil && f.StreamID != "" && ctx.Err() == nil {
		// Its source is out of reach, which says nothing about the version.
		// Another one, from a source that answers, does for now.
		if giveWay() {
			pend(errSourceDown, "Trying another source…")
			return
		}
	}
	if err != nil {
		fail(http.StatusBadGateway, errSourceDown, "could not open media: "+err.Error())
		return
	}
	if streamed {
		s.Streaming.Prefetch(it)
		if s.Cfg.Snapshot().Streaming.Mode == "download" && f.StreamID != "" {
			safe.Go("auto download", func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				if _, err := s.Streaming.QueueDownload(ctx, it, p.User.ID); err != nil {
					slog.Debug("auto download", "item", it.ID, "err", err)
				}
			})
		}
	}

	rctx := ctx // for what's still to be read
	if f.StreamID != "" {
		var cancel context.CancelFunc
		rctx, cancel = context.WithTimeout(ctx, playProbe)
		defer cancel()
	}
	info, err := s.ensureProbe(rctx, f, src)
	step("probe")
	if err != nil {
		src.Close()
		fail(http.StatusBadGateway, errUnreadable, "could not read media: "+err.Error())
		return
	}
	if f.StreamID != "" && s.checkLengths(ctx, it, files, false)[f.StreamID] {
		// Longer or shorter than the other versions: an ad spliced in, or cut.
		src.Close()
		pend(errWrongTitle, "Finding another stream…")
		return
	}
	if why := notTheTitle(it, info); why != "" && f.StreamID != "" {
		// A trailer, a promo or another film: find the real one.
		src.Close()
		s.Streaming.Reject(f.StreamID, why)
		pend(errWrongTitle, "Finding another stream…")
		return
	}
	prefs, _ := s.playPrefs(ctx, p.User.ID)
	audioIdx := preferredAudio(info, prefs.AudioLanguage)
	if req.AudioIndex != nil {
		audioIdx = *req.AudioIndex
	}
	dec := media.Decide(info, req.Caps, audioIdx)

	var kf []float64
	if dec.Method == media.MethodRemux {
		kf, err = s.ensureKeyframes(rctx, f, src)
		step("keyframes")
		if err != nil || len(kf) < 2 {
			slog.Warn("keyframe index unavailable, falling back", "file", f.ID, "err", err)
			req.Caps.ForceEngine = ""
			if contains(req.Caps.Engines, "mpv") {
				dec = media.Decision{Engine: "mpv", Method: media.MethodDirect, VideoCopy: true, AudioCopy: true, AudioIndex: dec.AudioIndex,
					Reasons: []string{"no keyframe index for remux; direct play in mpv"}}
			} else if dec.VideoCopy && dec.AudioCopy && !dec.StripDolbyVision && contains(req.Caps.NativeContainers, info.Container) {
				// The player reads the container itself (ExoPlayer and mkv):
				// the remux was only for a track choice, so play the file as it is.
				dec.Method = media.MethodDirect
				dec.Reasons = append(dec.Reasons, "no keyframe index; direct play instead of remux")
			} else {
				dec.Method = media.MethodTranscode
				dec.AudioCodec = "aac"
				dec.AudioCopy = false
				dec.Reasons = append(dec.Reasons, "no keyframe index; transcoding")
			}
		}
	}
	if limits.preferDirect {
		dec = preferDirect(dec, info, req.Caps)
	}
	if why := clip(strings.TrimSpace(req.AudioProblem), 300); !dec.AudioCopy && aboutAudio(why, info, dec.AudioIndex) {
		slog.Warn("original sound didn't play on the device", "title", who.title, "client", who.client, "why", why)
		dec.Reasons = append(dec.Reasons, "the original sound didn't play on this device: "+why)
	}
	if limits.noTranscoding && dec.Method == media.MethodTranscode {
		src.Close()
		fail(http.StatusForbidden, errDenied, "This would have to be converted for this device, which your account doesn't allow.")
		return
	}

	kbps := req.Caps.MaxKbps
	if kbps <= 0 {
		kbps = 20000
	}
	sess, err := s.Streams.Create(stream.NewSessionOpts{
		UserID: p.User.ID, ItemID: it.ID, FileID: f.ID, Src: src, Info: info, Decision: dec,
		Keyframes: kf, KbpsTarget: kbps, MaxWidth: req.MaxWidth,
	})
	step("session")
	if err != nil {
		src.Close()
		code, class := createFailure(err)
		if class == errBusy {
			w.Header().Set("Retry-After", "5")
		}
		fail(code, class, err.Error())
		return
	}
	rc.remember(ctx, p.User.ID, who.device, it, f, rc.handPicked(ctx, f, named))
	s.watchSource(src, info, it, p.User.ID, sess.ID, f.ID)
	// The player was closed while this was set up: it will never learn the
	// session's id to stop it, so don't leave it reading the source.
	if ctx.Err() != nil {
		s.Streams.Stop(sess.ID)
		return
	}
	if f.StreamID != "" {
		s.plays().handed(p.User.ID, sess.ID, f.ID)
	}
	s.attemptUpdate(a, func(a *attempt) {
		a.Method, a.Reasons = string(dec.Method), strings.Join(dec.Reasons, "; ")
	})
	s.attemptReady(a, sess.ID)

	resp := playResponse{
		Status: "ready", SessionID: sess.ID, Engine: dec.Engine, Method: dec.Method, Decision: &dec,
		Duration: info.Duration, Info: info, FileID: f.ID,
		Chapters: nonNil(info.Chapters), Markers: s.markersFor(ctx, it, f, info),
		SubtitleIndex: startingSubtitle(info, prefs, dec.AudioIndex),
	}
	resp.Versions = versionViews(lookalikesOnce(files, map[string]bool{f.ID: true}))
	s.recordPlay(r, it, f, sess, dec, info)
	if iv := s.startThumbs(f, src, info, sess); iv > 0 {
		resp.Thumbs = &thumbsView{URL: "/stream/" + sess.ID + "/thumbs/", Interval: iv, Width: thumbs.Width}
	}
	base := "/stream/" + sess.ID + "/"
	if dec.Method == media.MethodDirect {
		resp.URL = base + "file" + extFor(info.Container)
	} else {
		resp.URL = base + "main.m3u8"
	}
	if ws, _ := s.DB.GetWatchState(ctx, principal(r).User.ID, it.ID); ws != nil {
		resp.Resume = ws.Position
	}
	s.saveSession(ctx, sess.ID, p.User.ID, it.ID, f.ID, savedState{Request: asked, Decision: dec, Kbps: kbps, MaxWidth: req.MaxWidth,
		Position: resp.Resume, Client: who.client, IP: who.ip, DeviceID: who.device, AttemptID: a.ID, Limits: limits.saved()})
	for _, st := range info.Subtitles {
		t := subtitleTrack{Index: st.TypeIdx, Language: st.Language, Title: st.Title, Codec: st.Codec, Forced: st.Forced, Default: st.Default}
		if st.TextBased {
			t.URL = fmt.Sprintf("%ssubs/%d.vtt", base, st.TypeIdx)
		}
		resp.Subtitles = append(resp.Subtitles, t)
	}
	resp.Subtitles = append(resp.Subtitles, s.onlineTracks(ctx, it.ID, sess.ID)...)
	resp.OnlineSubtitles = s.Subtitles.Enabled() && (it.Kind == "movie" || it.Kind == "episode")
	if l := prefs.SubtitleLanguage; resp.OnlineSubtitles && l != "" && preferredSubtitle(info, l) < 0 {
		resp.AutoSubtitles = l
	}
	writeJSON(w, 200, resp)
}

// aboutAudio says whether a player's AudioProblem, which starts with a codec,
// is about the track chosen now: it may be from a version played before.
func aboutAudio(why string, info *media.Info, track int) bool {
	for _, a := range info.Audio {
		if a.TypeIdx == track {
			return strings.HasPrefix(why, a.Codec+":")
		}
	}
	return false
}

// attemptTitle names an item for the record, an episode with its show.
func (s *Server) attemptTitle(ctx context.Context, it *db.Item) string {
	if it.Kind == "episode" {
		if sh, err := s.DB.GetItem(ctx, it.ShowID); err == nil {
			return fmt.Sprintf("%s S%02dE%02d", sh.Title, it.SeasonNumber, it.EpisodeNumber)
		}
	}
	return it.Title
}

// playPrefs are the viewer's preferences, with the server's languages for
// one who has never saved any. Once they have, an empty language is their
// choice: subtitles off, or the file's own audio track.
func (s *Server) playPrefs(ctx context.Context, userID string) (db.Prefs, error) {
	prefs, err := s.DB.GetPrefs(ctx, userID)
	if err != nil || s.DB.HasPrefs(ctx, userID) {
		return prefs, err
	}
	d := s.Cfg.Snapshot().Playback
	if d.AudioLanguage != "" {
		prefs.AudioLanguage = db.NormalizeLang(d.AudioLanguage)
	}
	if d.SubtitleLanguage != "" {
		prefs.SubtitleLanguage = db.NormalizeLang(d.SubtitleLanguage)
	}
	return prefs, nil
}

// preferDirect turns a remux into direct play where the player can read the
// file itself, for a device set to prefer it.
func preferDirect(dec media.Decision, info *media.Info, caps media.ClientCaps) media.Decision {
	if dec.Method != media.MethodRemux || dec.StripDolbyVision {
		return dec
	}
	if contains(caps.Engines, "mpv") {
		dec.Engine, dec.VideoCopy, dec.AudioCopy = "mpv", true, true
	} else if !dec.VideoCopy || !dec.AudioCopy || !contains(caps.NativeContainers, info.Container) {
		return dec
	}
	dec.Method = media.MethodDirect
	dec.Reasons = append(dec.Reasons, "this device prefers direct play")
	return dec
}

// markersFor combines chapter-named markers with fingerprint results, then
// the chapters of the item's other streams, then community timestamps for whatever is still missing; earlier sources win
// where several exist.
func (s *Server) markersFor(ctx context.Context, it *db.Item, f *db.MediaFile, info *media.Info) media.Markers {
	m := media.MarkersFromChapters(info.Chapters, info.Duration)
	// Only episodes have recaps; a movie is complete without one.
	complete := func() bool { return m.Intro != nil && m.Credits != nil && (m.Recap != nil || it.Kind != "episode") }
	if complete() {
		return m
	}
	if fm, err := s.DB.GetFileMarkers(ctx, f.ID); err == nil && fm.Mtime == f.MTime {
		used := false
		if m.Intro == nil && fm.Intro != nil {
			m.Intro, used = &media.Range{Start: fm.Intro[0], End: fm.Intro[1]}, true
		}
		if m.Credits == nil && fm.Credits != nil {
			m.Credits, used = &media.Range{Start: fm.Credits[0], End: fm.Credits[1]}, true
		}
		if used {
			m.Source = joinSource(m.Source, "fingerprint")
		}
	}
	if complete() {
		return m
	}
	if f.StreamID != "" && it.Kind == "episode" {
		if files, err := s.playableFiles(ctx, it); err == nil {
			sm, used := siblingMarkers(files, f.ID, info.Duration), false
			if m.Recap == nil && sm.Recap != nil {
				m.Recap, used = sm.Recap, true
			}
			if m.Intro == nil && sm.Intro != nil {
				m.Intro, used = sm.Intro, true
			}
			if m.Credits == nil && sm.Credits != nil {
				m.Credits, used = sm.Credits, true
			}
			if used {
				m.Source = joinSource(m.Source, "other streams")
			}
			if m.Intro == nil {
				s.readOthers(it, files)
			}
		}
	}
	if complete() {
		return m
	}
	// Playback doesn't wait long on a third party; a slow answer is still
	// cached for the next play.
	cctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	cm := markers.Fit(s.communityMarkers(cctx, it), info.Duration)
	used := false
	if m.Recap == nil && cm.Recap != nil && it.Kind == "episode" {
		m.Recap, used = cm.Recap, true
	}
	if m.Intro == nil && cm.Intro != nil {
		m.Intro, used = cm.Intro, true
	}
	if m.Credits == nil && cm.Credits != nil {
		m.Credits, used = cm.Credits, true
	}
	if used {
		m.Source = joinSource(m.Source, "community")
	}
	return m
}

func joinSource(have, add string) string {
	if have == "" {
		return add
	}
	return have + "+" + add
}

// communityMarkers asks IntroDB about a movie, or an episode by its show's
// IMDb id.
func (s *Server) communityMarkers(ctx context.Context, it *db.Item) media.Markers {
	if s.Community == nil || (it.Kind != "movie" && it.Kind != "episode") {
		return media.Markers{}
	}
	imdb, season, episode := s.imdbTarget(ctx, it)
	m, _ := s.Community.Lookup(ctx, imdb, season, episode)
	return m
}

// handleStopSession ends a playback. A player closing calls it for its own
// session; an admin stopping someone's stream from the dashboard passes
// kill=1 and an optional message, which the player is told instead of the
// stream just failing, and which keeps it from starting straight back up.
func (s *Server) handleStopSession(w http.ResponseWriter, r *http.Request) {
	sid := chi.URLParam(r, "sid")
	kill := r.URL.Query().Get("kill") == "1" && principal(r).IsAdmin()
	reason, message := stopReason(r.URL.Query().Get("reason"))
	if sess := s.Streams.Get(sid); sess != nil && (sess.UserID == principal(r).User.ID || principal(r).IsAdmin()) {
		if kill {
			reason = outStopped
			s.act().kill(sid, sess.UserID, sess.ItemID, r.URL.Query().Get("message"))
			slog.Info("stream stopped by admin", "session", stream.ShortID(sid), "by", principal(r).User.ID)
		}
		// Recorded before the session goes, so the reason given stands.
		if a := s.attemptEnd(sid, reason, message, sess.Delivery().Bytes); a != nil && reason == outFailed {
			s.deviceTrouble(r.Context(), a, r.URL.Query().Get("reason"))
		}
		s.forgetSession(r.Context(), sid)
		s.Streams.Stop(sid)
		if s.Tracking != nil {
			s.Tracking.Stopped(sess.UserID, sess.ItemID)
		}
	} else if saved, err := s.DB.SavedSession(r.Context(), sid); err == nil && (saved.UserID == principal(r).User.ID || principal(r).IsAdmin()) {
		// Saved from before a restart and not picked up: it mustn't be.
		s.forgetSession(r.Context(), sid)
		if s.attemptFor(r.Context(), sid, saved.UserID, saved.ItemID) != nil {
			s.attemptEnd(sid, reason, message, 0)
		}
		if s.Tracking != nil {
			s.Tracking.Stopped(saved.UserID, saved.ItemID)
		}
	} else if s.Tracking != nil {
		if itemID := s.DB.PlayItemBySession(r.Context(), sid, principal(r).User.ID); itemID != "" {
			s.Tracking.Stopped(principal(r).User.ID, itemID)
		}
	}
	if ls := s.LiveTV.Get(sid); ls != nil && kill {
		s.act().kill(sid, ls.UserID, "live:"+ls.ChannelID, r.URL.Query().Get("message"))
		slog.Info("live stream stopped by admin", "session", stream.ShortID(sid), "by", principal(r).User.ID)
	}
	s.LiveTV.Stop(sid, principal(r).User.ID, principal(r).IsAdmin())
	w.WriteHeader(http.StatusNoContent)
}

// skipFailed counts a streamed version that broke while it played and
// leaves it out, so another source plays; when it's the only one it's
// tried again with a fresh link. Only a viewer who was handed that version
// lately can report it, once per play.
func (s *Server) skipFailed(ctx context.Context, userID, itemID string, files []*db.MediaFile, req playRequest) ([]*db.MediaFile, playRequest) {
	for i, f := range files {
		if f.ID != req.FailedFileID || f.StreamID == "" || s.Streaming == nil {
			continue
		}
		if !s.plays().claimFailure(userID, itemID, f.ID, s.maxSwitches()) {
			break
		}
		dropped := s.Streaming.PlaybackFailed(ctx, f.StreamID)
		if dropped || len(files) > 1 {
			// Players say so once, then ask again while another gets ready.
			s.setAside(f.ID)
			files = slices.Delete(slices.Clone(files), i, i+1)
		}
		if req.FileID == f.ID {
			req.FileID = ""
		}
		break
	}
	return files, req
}

// chooseFile returns the requested version, else the one this client plays
// best: a version it can play without transcoding beats one that needs it
// (a 1080p file is served instead of transcoding the 4K one down, a DTS or
// TrueHD one only goes to a player that takes it; one this device couldn't
// play counts as needing it), then a version that fits
// the requested quality, then a file over a stream, then the biggest.
func chooseFile(files []*db.MediaFile, req playRequest) *db.MediaFile {
	for _, f := range files {
		if f.ID == req.FileID {
			return f
		}
	}
	type rank struct {
		tier, pref, like, streamed, fit, height, conv, srank int
		backup                                               bool
		size                                                 int64
	}
	rankOf := func(f *db.MediaFile) rank {
		rk := rank{tier: 1, size: -f.Size, srank: f.StreamRank, backup: req.backups[f.StreamID]}
		h, w := fileHeight(f), f.Width
		fits := req.MaxWidth <= 0 || (w > 0 && w <= req.MaxWidth*11/10) || (w == 0 && h > 0 && h*16/9 <= req.MaxWidth*11/10)
		if f.Probe != "" {
			var info media.Info
			if json.Unmarshal([]byte(f.Probe), &info) == nil && info.Duration > 0 {
				d := media.Decide(&info, req.Caps, -1)
				if d.Method == media.MethodTranscode || !fits {
					rk.tier = 2
				} else {
					rk.tier = 0
				}
				if d.AudioIndex >= 0 && !d.AudioCopy {
					rk.conv = 1 // its sound would be converted for this player
				}
			}
		} else if !fits || guessTranscodes(f, req.Caps) {
			rk.tier = 2
		}
		if req.avoid != nil && req.avoid(f) {
			rk.tier = 2
		}
		if f.StreamID != "" {
			rk.streamed = 1
		}
		if req.prefer != nil {
			rk.pref = -req.prefer(f)
		}
		if req.like != nil {
			rk.like = -req.like(f)
		}
		if fits {
			rk.height = -h // the best version within the limit
		} else {
			rk.fit, rk.height = 1, h // else the smallest version above it: least work to transcode
		}
		return rk
	}
	less := func(a, b rank) bool {
		switch {
		// The viewer's profile decides among versions that play as well.
		case a.pref != b.pref && a.tier == b.tier && a.fit == b.fit:
			return a.pref < b.pref
		// Then the kind of release the last episode played from, among the
		// same quality.
		case a.like != b.like && a.pref == b.pref && a.streamed == b.streamed && a.fit == b.fit && a.height == b.height && a.tier < 2 && b.tier < 2:
			return a.like < b.like
		// A quality's streams go in the owner's order of debrid and Usenet,
		// then biggest first (the most bitrate) unless one
		// is known to need transcoding: playing one once, which looks it
		// over, doesn't make it the default.
		case a.streamed == 1 && b.streamed == 1 && a.fit == b.fit && a.height == b.height && a.tier < 2 && b.tier < 2:
			if a.backup != b.backup {
				return b.backup
			}
			if a.conv != b.conv {
				return a.conv < b.conv
			}
			if a.size != b.size {
				return a.size < b.size
			}
			return a.srank < b.srank
		case a.tier != b.tier:
			return a.tier < b.tier
		case a.streamed != b.streamed:
			return a.streamed < b.streamed
		case a.fit != b.fit:
			return a.fit < b.fit
		case a.height != b.height:
			return a.height < b.height
		case a.conv != b.conv:
			return a.conv < b.conv
		}
		return a.size < b.size
	}
	var best *db.MediaFile
	var bestRank rank
	for _, f := range files {
		if rk := rankOf(f); best == nil || less(rk, bestRank) {
			best, bestRank = f, rk
		}
	}
	return best
}

// guessTranscodes says, from the HDR its name was tagged with, whether a
// file not yet probed would have to be transcoded for this player: HDR on a
// player that needs SDR, or Dolby Vision with no HDR10 base on one without
// Dolby Vision. It only lowers the file's place; probing settles it.
func guessTranscodes(f *db.MediaFile, caps media.ClientCaps) bool {
	switch f.HDR {
	case "":
		return false
	case "DV":
		return !caps.DolbyVision
	}
	return caps.NeedsSDR
}

// preferredAudio is the typeIndex of the best track in the user's language
// (its default track if that matches, else the first non-commentary one), or
// -1 to keep the file's default.
func preferredAudio(info *media.Info, lang string) int {
	if lang == "" {
		return -1
	}
	best := -1
	for _, a := range info.Audio {
		if db.NormalizeLang(a.Language) != lang || strings.Contains(strings.ToLower(a.Title), "commentary") {
			continue
		}
		if a.Default {
			return a.TypeIdx
		}
		if best < 0 {
			best = a.TypeIdx
		}
	}
	return best
}

// preferredSubtitle is the subtitle track to show for a language, or -1.
// Full tracks beat forced ones (which only cover foreign-language parts),
// text beats pictures (browsers only show text), and default-flagged and
// plain tracks beat SDH and commentary.
func preferredSubtitle(info *media.Info, lang string) int {
	if lang == "" {
		return -1
	}
	best, bestScore := -1, -1
	for _, st := range info.Subtitles {
		if db.NormalizeLang(st.Language) != lang {
			continue
		}
		title := strings.ToLower(st.Title)
		score := 0
		if !st.Forced {
			score += 8
		}
		if st.TextBased {
			score += 4
		}
		if !strings.Contains(title, "sdh") && !strings.Contains(title, "commentary") {
			score += 2
		}
		if st.Default {
			score++
		}
		if score > bestScore {
			best, bestScore = st.TypeIdx, score
		}
	}
	return best
}

// startingSubtitle is the subtitle track a title starts with, or -1: the
// user's subtitle language if they keep subtitles on; else, when the audio
// isn't in their language, subtitles in it; else a forced track for any
// foreign-language lines.
func startingSubtitle(info *media.Info, p db.Prefs, audioIdx int) int {
	if t := preferredSubtitle(info, p.SubtitleLanguage); t >= 0 {
		return t
	}
	heard := ""
	for _, a := range info.Audio {
		if a.TypeIdx == audioIdx {
			heard = db.NormalizeLang(a.Language)
		}
	}
	// Untagged audio isn't known to be foreign.
	if p.ForeignAudioSubtitles && p.AudioLanguage != "" && heard != "" && heard != "und" && heard != p.AudioLanguage {
		if t := preferredSubtitle(info, p.AudioLanguage); t >= 0 {
			return t
		}
	}
	if !p.ForcedSubtitles {
		return -1
	}
	for _, lang := range []string{p.SubtitleLanguage, p.AudioLanguage, heard} {
		if t := forcedSubtitle(info, lang); t >= 0 {
			return t
		}
	}
	return -1
}

// forcedSubtitle is a forced track in a language (flagged, or named so), or -1.
// Text beats pictures, as browsers only show text.
func forcedSubtitle(info *media.Info, lang string) int {
	if lang == "" {
		return -1
	}
	best, bestScore := -1, -1
	for _, st := range info.Subtitles {
		if db.NormalizeLang(st.Language) != lang || !(st.Forced || strings.Contains(strings.ToLower(st.Title), "forced")) {
			continue
		}
		score := 0
		if st.TextBased {
			score += 2
		}
		if st.Default {
			score++
		}
		if score > bestScore {
			best, bestScore = st.TypeIdx, score
		}
	}
	return best
}

// versionLabel names a file for version pickers, e.g. "4K · Dolby Vision · 58.2 GB".
func versionLabel(f *db.MediaFile) string {
	var parts []string
	switch h := fileHeight(f); {
	case f.Width >= 3200 || h >= 2000:
		parts = append(parts, "4K")
	case f.Width >= 1800 || h >= 1000:
		parts = append(parts, "1080p")
	case f.Width >= 1200 || h >= 700:
		parts = append(parts, "720p")
	case h > 0:
		parts = append(parts, fmt.Sprintf("%dp", h))
	}
	switch f.HDR {
	case "DV", "DV+HDR10":
		parts = append(parts, "Dolby Vision")
	case "":
	default:
		parts = append(parts, f.HDR)
	}
	if f.VideoCodec != "" {
		parts = append(parts, strings.ToUpper(f.VideoCodec))
	}
	switch {
	case f.Size >= 1<<30:
		parts = append(parts, fmt.Sprintf("%.1f GB", float64(f.Size)/(1<<30)))
	case f.Size > 0:
		parts = append(parts, fmt.Sprintf("%d MB", max(1, f.Size>>20)))
	}
	if f.Size > 0 && f.Duration > 60 {
		parts = append(parts, fmt.Sprintf("%.0f Mbps", float64(f.Size)*8/f.Duration/1e6))
	}
	if f.StreamID != "" {
		parts = append(parts, cmp.Or(f.Tag, "Stream"))
	}
	if len(parts) == 0 {
		return displayFileName(f.Path)
	}
	return strings.Join(parts, " · ")
}

// recordPlay starts a play-history entry for stats.
func (s *Server) recordPlay(r *http.Request, it *db.Item, f *db.MediaFile, sess *stream.Session, dec media.Decision, info *media.Info) {
	ctx := r.Context()
	p := principal(r)
	ip := s.clientIP(r)
	s.act().started(sess.ID, ip, clientName(r))
	out := fileHeight(f)
	if d := sess.Delivery(); d.OutHeight > 0 && !dec.VideoCopy {
		out = d.OutHeight
	}
	ps := db.PlayStart{SessionID: sess.ID, UserID: p.User.ID, FileID: f.ID, Method: string(dec.Method), Engine: dec.Engine,
		Client: clientName(r), Item: it, VideoCopy: dec.VideoCopy, Height: fileHeight(f), Duration: info.Duration,
		IP: ip, Quality: versionLabel(f), StreamHeight: out, Reasons: strings.Join(dec.Reasons, "; ")}
	if ws, _ := s.DB.GetWatchState(ctx, p.User.ID, it.ID); ws != nil {
		ps.Position = ws.Position
	}
	if f.StreamID != "" {
		if st, err := s.DB.GetStream(ctx, f.StreamID); err == nil {
			ps.SourceKind, ps.SourceProvider, ps.SourceAddon = st.Kind, st.Provider, st.Addon
		}
	}
	if it.Kind == "episode" {
		if sh, err := s.DB.GetItem(ctx, it.ShowID); err == nil {
			ps.ShowTitle = sh.Title
			if it.PosterPath == "" {
				c := *it
				c.PosterPath = sh.PosterPath
				ps.Item = &c
			}
		}
	}
	if err := s.DB.StartPlay(ctx, ps); err != nil {
		slog.Warn("play history", "err", err)
	}
}

// clientName describes the player from its User-Agent, e.g. "Chrome on macOS".
func clientName(r *http.Request) string {
	if c := strings.TrimSpace(r.Header.Get("X-WrenTV-Client")); c != "" {
		return c
	}
	ua := r.UserAgent()
	if strings.Contains(ua, "CFNetwork") || strings.Contains(ua, "Wren%20TV") {
		return "Wren TV for Mac"
	}
	browser := "Browser"
	for _, b := range [][2]string{{"Edg/", "Edge"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}} {
		if strings.Contains(ua, b[0]) {
			browser = b[1]
			break
		}
	}
	os := ""
	for _, o := range [][2]string{{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"Mac OS X", "macOS"}, {"Windows", "Windows"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"}} {
		if strings.Contains(ua, o[0]) {
			os = o[1]
			break
		}
	}
	if os == "" {
		return browser
	}
	return browser + " on " + os
}

var reResTag = regexp.MustCompile(`(?i)\b(2160|1440|1080|720|576|480)p\b|\b(4k|uhd)\b`)

// fileHeight is the probed height, else a resolution tag in the file name.
func fileHeight(f *db.MediaFile) int {
	if f.Height > 0 {
		return f.Height
	}
	m := reResTag.FindStringSubmatch(filepath.Base(f.Path))
	switch {
	case m == nil:
		return 0
	case m[1] != "":
		n, _ := strconv.Atoi(m[1])
		return n
	default:
		return 2160
	}
}

func (s *Server) openSource(ctx context.Context, f *db.MediaFile) (stream.Source, error) {
	if f.StreamID == "" {
		return stream.OpenFile(f.Path)
	}
	sctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	return s.Streaming.Source(sctx, f)
}

// openWithin opens f, unless that's still going on at slowAt and giveWay
// finds something to play instead: then it stops and reports slow. With
// nothing else to play, it's waited for.
func (s *Server) openWithin(ctx context.Context, f *db.MediaFile, slowAt time.Time, giveWay func() bool) (_ stream.Source, slow bool, _ error) {
	if f.StreamID == "" {
		src, err := s.openSource(ctx, f)
		return src, false, err
	}
	type opened struct {
		src stream.Source
		err error
	}
	octx, cancel := context.WithCancel(ctx)
	defer cancel()
	c := make(chan opened, 1)
	safe.Go("open stream", func() {
		o := opened{err: errors.New("opening the stream crashed")}
		defer func() { c <- o }()
		o.src, o.err = s.openSource(octx, f)
	})
	t := time.NewTimer(max(time.Until(slowAt), 0))
	defer t.Stop()
	select {
	case o := <-c:
		return o.src, false, o.err
	case <-t.C:
	}
	if ctx.Err() != nil || !giveWay() {
		o := <-c
		return o.src, false, o.err
	}
	cancel()
	safe.Go("close slow stream", func() {
		if o := <-c; o.err == nil {
			o.src.Close()
		}
	})
	return nil, true, nil
}

// playableFiles are an item's versions, best first. A streamed title also
// offers the real file of the same movie or episode (which wins), so files
// and streams mix.
func (s *Server) playableFiles(ctx context.Context, it *db.Item) ([]*db.MediaFile, error) {
	files, err := s.DB.FilesForItem(ctx, it.ID)
	if err != nil {
		return nil, err
	}
	if s.isStreamLibrary(ctx, it.LibraryID) {
		if eq, err := s.DB.FileEquivalent(ctx, it); err == nil {
			local, _ := s.DB.FilesForItem(ctx, eq.ID)
			files = append(local, files...)
		}
		// Camera copies and other films stored before they were told apart
		// stay stored, but aren't offered.
		if s.Streaming != nil && slices.ContainsFunc(files, func(f *db.MediaFile) bool { return f.StreamID != "" }) {
			sts, err := s.Streaming.Fit(ctx, it)
			if err != nil {
				return nil, err
			}
			files = slices.DeleteFunc(files, func(f *db.MediaFile) bool {
				return f.StreamID != "" && !slices.ContainsFunc(sts, func(st *db.Stream) bool { return st.ID == f.StreamID })
			})
		}
	}
	return files, nil
}

// admitPlayback enforces an account's limit on simultaneous playbacks, which
// all its profiles share. Playing
// the same title again (another version, a restart) doesn't count, and a
// session the user left idle (closed without saying so) makes room.
func (s *Server) admitPlayback(u *db.User, itemID string) error {
	max := s.limitsFor(u).MaxStreams
	if max <= 0 {
		return nil
	}
	everyone := s.accountIDs(context.Background(), u.AccountKey())
	var mine []*stream.Session
	for _, x := range s.Streams.List() {
		if slices.Contains(everyone, x.UserID) && (x.UserID != u.ID || x.ItemID != itemID) {
			mine = append(mine, x)
		}
	}
	if len(mine) < max {
		return nil
	}
	idlest := mine[0]
	for _, x := range mine[1:] {
		if x.Idle() > idlest.Idle() {
			idlest = x
		}
	}
	if idlest.Idle() > 2*time.Minute {
		s.forgetSession(context.Background(), idlest.ID)
		s.Streams.Stop(idlest.ID)
		return nil
	}
	if slices.ContainsFunc(mine, func(x *stream.Session) bool { return x.UserID != u.ID }) {
		return fmt.Errorf("Someone on your account is already watching. It allows %d at a time, across all its profiles.", max)
	}
	if max == 1 {
		return errors.New("You're already watching something. Stop it to play this.")
	}
	return fmt.Errorf("You're already watching on %d screens, the most your account allows.", max)
}

func streamErrMessage(err error) string {
	switch {
	case errors.Is(err, streaming.ErrNoStreams):
		return "No stream was found for this title right now."
	case errors.Is(err, streaming.ErrDisabled):
		return "Streaming isn't set up on this server."
	}
	return "Couldn't find a stream: " + err.Error()
}

func (s *Server) ensureProbe(ctx context.Context, f *db.MediaFile, src stream.Source) (*media.Info, error) {
	if f.Probe != "" {
		var info media.Info
		if err := json.Unmarshal([]byte(f.Probe), &info); err == nil && info.Duration > 0 {
			return &info, nil
		}
	}
	info, err := media.Probe(ctx, s.Cfg.Transcode.FFprobePath, src.Input())
	if err != nil {
		return nil, err
	}
	library.ApplyProbe(f, info)
	_ = s.DB.UpdateFileProbe(ctx, f)
	return info, nil
}

func (s *Server) ensureKeyframes(ctx context.Context, f *db.MediaFile, src stream.Source) ([]float64, error) {
	if b, err := s.DB.Keyframes(ctx, f.ID); err == nil && len(b) > 0 {
		var kf []float64
		if json.Unmarshal(b, &kf) == nil && len(kf) > 1 {
			return kf, nil
		}
	}
	kctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	kf, err := media.Keyframes(kctx, s.Cfg.Transcode.FFprobePath, src.Input(), src.ReaderAt(), src.Size())
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(kf)
	_ = s.DB.SetKeyframes(ctx, f.ID, b)
	return kf, nil
}

func extFor(container string) string {
	switch container {
	case "mp4":
		return ".mp4"
	case "mkv":
		return ".mkv"
	case "ts":
		return ".ts"
	case "avi":
		return ".avi"
	}
	return ""
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// startThumbs makes the file's seek thumbnails in the background. A file on
// disk is done whether or not anyone keeps watching; a streamed one only
// while it plays, after a head start for the player's buffer, so it never
// takes a stream slot of its own.
func (s *Server) startThumbs(f *db.MediaFile, src stream.Source, info *media.Info, sess *stream.Session) float64 {
	v := info.PrimaryVideo()
	if s.Thumbs == nil || v == nil || info.Duration <= 0 {
		return 0
	}
	hw := s.Streams.HW()
	hdr := v.HDR != ""
	// Profile 5 Dolby Vision has no HDR10 picture to fall back on, and HDR
	// without tone mapping comes out grey; no thumbnails beats wrong colours.
	if (v.HDR == "DV" && v.DVProfile == 5) || (hdr && hw.Tonemap != "zscale" && !hw.Dovi) {
		return 0
	}
	sw := stream.HW{Kind: "software", Tonemap: hw.Tonemap}
	filter := sw.VideoFilter(v.Width, v.Height, v.BitDepth, thumbs.Width, hdr)
	if hdr && hw.Dovi {
		// The same tone mapping as playback, so previews match the picture.
		filter = sw.HDRFilter(v.Width, v.Height, thumbs.Width)
	}
	j := thumbs.Job{FileID: f.ID, Duration: info.Duration, Remote: f.StreamID != "",
		Filter: filter + ",format=yuvj420p"}
	if !j.Remote {
		j.Input = f.Path
		return s.Thumbs.Start(context.Background(), j)
	}
	// Reading a streamed file costs bandwidth playback needs, so the frames
	// wait until a player asks for one (most never do), and read at low
	// priority when the source offers it.
	j.Input = stream.BackgroundInput(src)
	ctx, cancel := context.WithCancel(context.Background())
	var once sync.Once
	s.thumbJobs.Store(sess.ID, func() { once.Do(func() { s.Thumbs.Start(ctx, j) }) })
	safe.Go("thumbnail cleanup", func() {
		<-sess.Done()
		cancel()
		s.thumbJobs.Delete(sess.ID)
	})
	return thumbs.Interval(info.Duration, true)
}

func (s *Server) serveThumb(w http.ResponseWriter, r *http.Request) {
	sess := s.Streams.Get(chi.URLParam(r, "sid"))
	if sess == nil || s.Thumbs == nil {
		http.Error(w, "session expired", http.StatusGone)
		return
	}
	if start, ok := s.thumbJobs.Load(sess.ID); ok {
		start.(func())()
	}
	n, err := strconv.Atoi(strings.TrimSuffix(chi.URLParam(r, "n"), ".jpg"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_, _, fileID := sess.Current()
	p, ok := s.Thumbs.Nearest(fileID, n)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=600")
	http.ServeFile(w, r, p)
}

// notTheTitle says why a streamed file can't be the item: it has no
// picture, or it is far shorter than the film. "" when it may be.
func notTheTitle(it *db.Item, info *media.Info) string {
	if len(info.Video) == 0 {
		return "no video"
	}
	if it.Kind == "movie" && it.RuntimeMin > 0 && info.Duration > 0 && info.Duration < 0.6*float64(it.RuntimeMin*60) {
		return fmt.Sprintf("runs %.0f min, the film %d min", info.Duration/60, it.RuntimeMin)
	}
	return ""
}
