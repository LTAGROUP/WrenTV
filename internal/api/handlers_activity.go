package api

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/media"
	"github.com/LTAGROUP/wrentv/internal/stream"
	"github.com/LTAGROUP/wrentv/internal/sysstat"
)

// ---------- live playback state ----------

// activity remembers what players last reported, where each session came
// from, and the streams an admin stopped.
type activity struct {
	mu       sync.Mutex
	reports  map[string]*report  // session id, or user|item from players that don't name theirs
	sessions map[string]sessFrom // session id
	kills    map[string]killNote // session id
	stopped  map[string]killNote // user|item
}

type report struct {
	pos, dur float64
	at       time.Time
	state    string // as the player said, or ""
	moving   bool   // the position advanced since the report before
}

type sessFrom struct {
	ip, client string
}

type killNote struct {
	msg string
	at  time.Time
}

// How long a stopped title refuses to start again, and how long progress
// reports from the stopped player are answered with the reason.
const (
	refuseFor  = time.Minute
	stoppedFor = 10 * time.Minute
)

// How long a player may go quiet before its playback is left off the
// dashboard: one that was closed, or whose TV was turned off, never says it
// stopped. Players report every ten seconds, but a paused one may be asleep.
// Its session is kept, so it's listed again if it carries on.
var (
	goneAfter       = time.Minute
	pausedGoneAfter = 10 * time.Minute
)

func (s *Server) act() *activity {
	s.activityOnce.Do(func() {
		s.activity = &activity{reports: map[string]*report{}, sessions: map[string]sessFrom{},
			kills: map[string]killNote{}, stopped: map[string]killNote{}}
	})
	return s.activity
}

// progress notes a report under key: the session's id, or user|item.
func (a *activity) progress(k string, pos, dur float64, state string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	prev := a.reports[k]
	r := &report{pos: pos, dur: dur, at: time.Now(), state: state}
	if prev != nil {
		r.moving = pos > prev.pos+0.5 && pos-prev.pos < time.Since(prev.at).Seconds()+30
	} else {
		r.moving = true
	}
	a.reports[k] = r
	// Forget what's long over.
	for k, x := range a.reports {
		if time.Since(x.at) > 6*time.Hour {
			delete(a.reports, k)
		}
	}
}

func (a *activity) started(sid, ip, client string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sessions[sid] = sessFrom{ip, client}
	if len(a.sessions) > 500 {
		for k := range a.sessions {
			delete(a.sessions, k)
			break
		}
	}
}

func (a *activity) from(sid string) sessFrom {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sessions[sid]
}

// live is where a playback is now: its state, the position last reported
// and when. Players report every ten seconds while playing; one that has
// gone quiet with its session still open is paused, and after quiet for long
// enough it's gone.
func (a *activity) live(sess *stream.Session) (state string, pos, dur float64, at time.Time, ok, gone bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.reports[sess.ID]
	if r == nil {
		r = a.reports[sess.UserID+"|"+sess.ItemID]
	}
	// An older report is from an earlier play of the title.
	if r == nil || r.at.Before(sess.Started.Add(-time.Minute)) {
		return "", 0, 0, time.Time{}, false, sess.Idle() > goneAfter
	}
	limit := goneAfter
	if r.state == "" || r.state == "paused" {
		limit = pausedGoneAfter
	}
	gone = sess.Idle() > limit && time.Since(r.at) > limit
	state = r.state
	if state != "paused" {
		switch {
		case time.Since(r.at) > 25*time.Second:
			state = "paused"
		case !r.moving && r.state == "":
			state = "paused"
		case state == "":
			state = "playing"
		}
	}
	return state, r.pos, r.dur, r.at, true, gone
}

func (a *activity) kill(sid, userID, itemID, msg string) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		msg = "The server owner stopped this stream."
	} else {
		msg = "The server owner stopped this stream: " + msg
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	n := killNote{msg, time.Now()}
	a.kills[sid] = n
	a.stopped[userID+"|"+itemID] = n
	for k, x := range a.kills {
		if time.Since(x.at) > time.Hour {
			delete(a.kills, k)
		}
	}
	for k, x := range a.stopped {
		if time.Since(x.at) > stoppedFor {
			delete(a.stopped, k)
		}
	}
}

// killed is the message for a stopped session's stream requests.
func (a *activity) killed(sid string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	n, ok := a.kills[sid]
	return n.msg, ok
}

// refused says whether starting this title again is still refused. Once the
// minute is up it may start, and stops answering progress with the reason.
func (a *activity) refused(userID, itemID string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	k := userID + "|" + itemID
	n, ok := a.stopped[k]
	if !ok {
		return "", false
	}
	if time.Since(n.at) > refuseFor {
		delete(a.stopped, k)
		return "", false
	}
	return n.msg, true
}

// stoppedFor says whether a player's progress report is for a playback an
// admin stopped.
func (a *activity) stoppedFor(userID, itemID string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	n, ok := a.stopped[userID+"|"+itemID]
	if !ok || time.Since(n.at) > stoppedFor {
		return "", false
	}
	return n.msg, true
}

// isLocal says whether an address is on the server's own network.
func isLocal(ip string) bool {
	a, err := netip.ParseAddr(ip)
	return err == nil && (a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast())
}

// ---------- now playing ----------

// trackInfo describes a file's picture and sound, or what is sent of them.
type trackInfo struct {
	Container     string  `json:"container,omitempty"`
	Kbps          int     `json:"kbps,omitempty"`
	VideoCodec    string  `json:"videoCodec,omitempty"`
	VideoProfile  string  `json:"videoProfile,omitempty"`
	Width         int     `json:"width,omitempty"`
	Height        int     `json:"height,omitempty"`
	FrameRate     float64 `json:"frameRate,omitempty"`
	HDR           string  `json:"hdr,omitempty"`
	BitDepth      int     `json:"bitDepth,omitempty"`
	AudioCodec    string  `json:"audioCodec,omitempty"`
	AudioChannels int     `json:"audioChannels,omitempty"`
	AudioLayout   string  `json:"audioLayout,omitempty"`
	AudioLanguage string  `json:"audioLanguage,omitempty"`
	AudioTitle    string  `json:"audioTitle,omitempty"`
	// Video and Audio say what happens to each on the way:
	// "direct", "copy" or "transcode".
	Video string `json:"video,omitempty"`
	Audio string `json:"audio,omitempty"`
}

type nowPlaying struct {
	SessionID  string `json:"sessionId"`
	UserID     string `json:"userId"`
	UserName   string `json:"userName"`
	ItemID     string `json:"itemId"`
	Kind       string `json:"kind"` // movie, episode or live
	Title      string `json:"title"`
	Subtitle   string `json:"subtitle,omitempty"`
	Year       int    `json:"year,omitempty"`
	PosterPath string `json:"posterPath,omitempty"`
	Backdrop   string `json:"backdropPath,omitempty"`
	Library    string `json:"library,omitempty"`

	// State is playing or paused. Position was reported at PositionAt (Unix
	// seconds); while playing it advances in real time from there.
	State      string  `json:"state"`
	Position   float64 `json:"position"`
	PositionAt float64 `json:"positionAt"`
	Duration   float64 `json:"duration"`
	Started    int64   `json:"started"`

	Client string `json:"client"`
	IP     string `json:"ip,omitempty"`
	Local  bool   `json:"local"`

	Method     string   `json:"method"`
	Engine     string   `json:"engine"`
	VideoCopy  bool     `json:"videoCopy"`
	AudioCopy  bool     `json:"audioCopy"`
	AudioCodec string   `json:"audioCodec,omitempty"`
	Reasons    []string `json:"reasons,omitempty"`
	Quality    string   `json:"quality"`

	Source   trackInfo       `json:"source"`
	Stream   trackInfo       `json:"stream"`
	Delivery stream.Delivery `json:"delivery"`
	// Transcode details: the hardware doing it and Dolby Vision handling.
	HW          string `json:"hw,omitempty"`
	HWDecode    bool   `json:"hwDecode,omitempty"`
	Tonemap     bool   `json:"tonemap,omitempty"`
	StripDV     bool   `json:"stripDolbyVision,omitempty"`
	ChannelLogo string `json:"channelLogo,omitempty"`
	// From the play's attempt and its source.
	AttemptID    string `json:"attemptId,omitempty"`
	Release      string `json:"release,omitempty"`
	Stalls       int    `json:"stalls,omitempty"`
	StallMs      int64  `json:"stallMs,omitempty"`
	FirstFrameMs int64  `json:"firstFrameMs,omitempty"`
	// Encoder is "running", "ahead" (resting until the viewer catches up),
	// "paused" or "done", for a transcode.
	Encoder     string `json:"encoder,omitempty"`
	SourceName  string `json:"sourceName,omitempty"`
	SourceState string `json:"sourceState,omitempty"`
}

func kbps(bps int64) int { return int(bps / 1000) }

func sourceInfo(info *media.Info, audioIdx int) trackInfo {
	t := trackInfo{}
	if info == nil {
		return t
	}
	t.Container, t.Kbps = info.Container, kbps(info.Bitrate)
	if v := info.PrimaryVideo(); v != nil {
		t.VideoCodec, t.VideoProfile, t.Width, t.Height, t.FrameRate, t.HDR, t.BitDepth =
			v.Codec, v.Profile, v.Width, v.Height, v.FrameRate, v.HDR, v.BitDepth
		if v.DVProfile > 0 {
			t.HDR = "Dolby Vision " + strconv.Itoa(v.DVProfile)
		}
	}
	for _, a := range info.Audio {
		if a.TypeIdx == audioIdx || (audioIdx < 0 && t.AudioCodec == "") {
			t.AudioCodec, t.AudioChannels, t.AudioLayout, t.AudioLanguage, t.AudioTitle =
				a.Codec, a.Channels, a.ChannelLayout, a.Language, a.Title
		}
	}
	return t
}

// streamInfo is what the player is sent.
func streamInfo(src trackInfo, dec media.Decision, d stream.Delivery) trackInfo {
	out := src
	switch dec.Method {
	case media.MethodDirect:
		out.Video, out.Audio = "direct", "direct"
		return out
	case media.MethodRemux:
		out.Container, out.Video, out.Audio = "HLS", "copy", "copy"
		if dec.StripDolbyVision {
			out.HDR = "HDR10"
		}
		if !dec.AudioCopy && dec.AudioCodec != "" {
			out.Audio, out.AudioCodec = "transcode", dec.AudioCodec
		}
		return out
	}
	out.Container = "HLS"
	if dec.VideoCopy {
		out.Video = "copy"
	} else {
		out.Video = "transcode"
		out.VideoCodec, out.VideoProfile, out.BitDepth, out.HDR = cmp.Or(d.OutCodec, "h264"), "", 8, ""
		out.Width, out.Height, out.Kbps = d.OutWidth, d.OutHeight, d.OutKbps
	}
	if dec.AudioCopy {
		out.Audio = "copy"
	} else if src.AudioCodec != "" {
		out.Audio, out.AudioCodec, out.AudioChannels, out.AudioLayout = "transcode", "aac", 2, "stereo"
	}
	return out
}

func (s *Server) nowPlayingFor(r *http.Request) []nowPlaying {
	list := s.nowPlaying(r.Context())
	for i := range list {
		list[i].SessionID = sessionFor(r, list[i].SessionID)
	}
	return list
}

func (s *Server) nowPlaying(ctx context.Context) []nowPlaying {
	out := []nowPlaying{}
	names := map[string]string{}
	userName := func(id string) string {
		if n, ok := names[id]; ok {
			return n
		}
		n := id
		if u, err := s.DB.UserByID(ctx, id); err == nil {
			n = firstNonEmpty(u.DisplayName, u.Username, u.Email, u.ID)
		}
		names[id] = n
		return n
	}
	libs := map[string]string{}
	if ls, err := s.DB.ListLibraries(ctx); err == nil {
		for _, l := range ls {
			libs[l.ID] = l.Name
		}
	}
	for _, sess := range s.Streams.List() {
		state, pos, dur, at, reported, gone := s.act().live(sess)
		if gone {
			continue
		}
		dec := sess.Decision
		np := nowPlaying{SessionID: sess.ID, UserID: sess.UserID, UserName: userName(sess.UserID), ItemID: sess.ItemID,
			Method: string(dec.Method), Engine: dec.Engine, VideoCopy: dec.VideoCopy, AudioCopy: dec.AudioCopy,
			AudioCodec: dec.AudioCodec, Reasons: dec.Reasons, Started: sess.Started.Unix(), StripDV: dec.StripDolbyVision}
		if it, err := s.DB.GetItem(ctx, sess.ItemID); err == nil {
			np.Kind, np.Title, np.Year, np.PosterPath, np.Backdrop, np.Library = it.Kind, it.Title, it.Year, it.PosterPath, it.BackdropPath, libs[it.LibraryID]
			if it.Kind == "episode" {
				np.Subtitle = it.Title
				np.Backdrop = it.StillPath
				if sh, err := s.DB.GetItem(ctx, it.ShowID); err == nil {
					np.Title, np.PosterPath, np.Year = sh.Title, sh.PosterPath, sh.Year
					if np.Backdrop == "" {
						np.Backdrop = sh.BackdropPath
					}
					np.Subtitle = "S" + strconv.Itoa(it.SeasonNumber) + " · E" + strconv.Itoa(it.EpisodeNumber) + " — " + it.Title
				}
			}
		}
		_, curInfo, curFile := sess.Current()
		if f, err := s.DB.GetFile(ctx, curFile); err == nil {
			np.Quality = versionLabel(f)
		}
		var client string
		np.Position, np.Duration, client = s.DB.PlayBySession(ctx, sess.ID)
		from := s.act().from(sess.ID)
		np.Client, np.IP = cmp.Or(from.client, client), from.ip
		np.Local = isLocal(np.IP)
		np.PositionAt = float64(time.Now().Unix())
		np.State = "playing"
		if reported {
			np.State, np.Position, np.PositionAt = state, pos, float64(at.UnixMilli())/1000
			if dur > 0 {
				np.Duration = dur
			}
		} else if time.Since(sess.Started) > 30*time.Second && sess.Idle() > 30*time.Second {
			np.State = "paused"
		}
		if curInfo != nil && np.Duration == 0 {
			np.Duration = curInfo.Duration
		}
		np.Delivery = sess.Delivery()
		np.Source = sourceInfo(curInfo, dec.AudioIndex)
		np.Stream = streamInfo(np.Source, dec, np.Delivery)
		if dec.Method == media.MethodTranscode {
			np.HW, np.HWDecode, np.Tonemap = np.Delivery.HWKind, np.Delivery.HWDecode, np.Delivery.Tonemap && !dec.VideoCopy
		}
		if np.Delivery.Kbps > 0 && np.Stream.Kbps == 0 {
			np.Stream.Kbps = np.Delivery.Kbps
		}
		s.describeAttempt(ctx, &np)
		if dec.Method == media.MethodTranscode {
			np.Encoder = encoderState(sess.Delivery(), np.State)
		}
		out = append(out, np)
	}
	for _, x := range s.LiveTV.Sessions() {
		np := nowPlaying{SessionID: x.ID, UserID: x.UserID, UserName: userName(x.UserID), Kind: "live", Method: "direct",
			State: "playing", Started: x.Started.Unix(), PositionAt: float64(time.Now().Unix()), Title: "Live TV"}
		if x.Remuxed() {
			np.Method = "remux"
		}
		if c := s.LiveTV.Channel(x.ChannelID); c != nil {
			np.Title, np.ChannelLogo = c.Name, c.Logo
			if c.Number != "" {
				np.Subtitle = "Channel " + c.Number
			}
		}
		np.Position = time.Since(x.Started).Seconds()
		out = append(out, np)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started > out[j].Started })
	return out
}

// handleActivity is the dashboard's live view, polled every few seconds:
// what's playing, the bandwidth it takes and the machine's load.
func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	np := s.nowPlayingFor(r)
	type totals struct {
		Streams   int `json:"streams"`
		Direct    int `json:"direct"`
		Remux     int `json:"remux"`
		Transcode int `json:"transcode"`
		Kbps      int `json:"kbps"`
		LANKbps   int `json:"lanKbps"`
		WANKbps   int `json:"wanKbps"`
	}
	t := totals{Streams: len(np)}
	for _, n := range np {
		switch n.Method {
		case "direct":
			t.Direct++
		case "remux":
			t.Remux++
		default:
			t.Transcode++
		}
		// Bandwidth is what the streams need, as Plex counts it: players
		// fetch in bursts, so the rate of the moment swings to nothing.
		k := cmp.Or(n.Stream.Kbps, n.Delivery.Kbps)
		t.Kbps += k
		if n.Local {
			t.LANKbps += k
		} else {
			t.WANKbps += k
		}
	}
	resp := map[string]any{"serverTime": float64(time.Now().UnixMilli()) / 1000, "sessions": np, "totals": t}
	if s.Sys != nil {
		if x, ok := s.Sys.Latest(); ok {
			resp["system"] = x
		}
		resp["systemInfo"] = s.Sys.Info()
	}
	writeJSON(w, 200, resp)
}

// handleSystem is the machine's CPU and memory over the last hour (every
// five seconds) or day (by minute), with the disks under each library.
func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	span := time.Hour
	switch r.URL.Query().Get("range") {
	case "6h":
		span = 6 * time.Hour
	case "24h":
		span = 24 * time.Hour
	}
	type disk struct {
		sysstat.Disk
		Label string `json:"label"`
	}
	disks := []disk{}
	seen := map[uint64]bool{} // one row per volume
	addDisk := func(label, path string) {
		d, ok := sysstat.DiskUsage(path)
		if !ok || d.Total == 0 {
			return
		}
		key := d.Total<<1 ^ d.Free
		if seen[key] {
			for i := range disks {
				if disks[i].Total == d.Total && disks[i].Free == d.Free && !strings.Contains(disks[i].Label, label) {
					disks[i].Label += ", " + label
				}
			}
			return
		}
		seen[key] = true
		disks = append(disks, disk{d, label})
	}
	addDisk("Server data", s.Cfg.DataDir)
	if ls, err := s.DB.ListLibraries(ctx); err == nil {
		for _, l := range ls {
			for _, p := range l.Paths {
				addDisk(l.Name, p)
			}
		}
	}
	resp := map[string]any{"version": s.Version, "hardware": s.Streams.HW(), "disks": disks, "samples": []sysstat.Sample{}}
	if s.Sys != nil {
		resp["info"] = s.Sys.Info()
		resp["samples"] = s.Sys.Since(span)
		resp["uptime"] = int64(s.Sys.Uptime().Seconds())
	}
	writeJSON(w, 200, resp)
}

// handleHistory pages through play history with filters:
// days, user, kind, method, item, library, q, offset and limit.
func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := db.HistoryFilter{UserID: q.Get("user"), Kind: q.Get("kind"), Method: q.Get("method"), ItemID: q.Get("item"),
		LibraryID: q.Get("library"), Query: q.Get("q"), Offset: queryInt(r, "offset", 0), Limit: min(max(queryInt(r, "limit", 50), 1), 500)}
	if days := queryInt(r, "days", 0); days > 0 {
		f.Since = time.Now().AddDate(0, 0, -days).Unix()
	}
	rows, total, err := s.DB.History(r.Context(), f)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"total": total, "rows": rows})
}

func (s *Server) handleViewers(w http.ResponseWriter, r *http.Request) {
	vs, err := s.DB.Viewers(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	for i := range vs {
		if !vs[i].Admin {
			rules, _ := s.DB.ViewerRules(r.Context(), vs[i].UserID)
			vs[i].Limits = limitsSummary(rules)
		}
	}
	writeJSON(w, 200, vs)
}

func (s *Server) handleViewer(w http.ResponseWriter, r *http.Request) {
	v, err := s.DB.ViewerDetail(r.Context(), chi.URLParam(r, "id"))
	if err == db.ErrNotFound {
		writeErr(w, 404, "viewer not found")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if !v.Admin {
		rules, _ := s.DB.ViewerRules(r.Context(), v.UserID)
		v.Limits = limitsSummary(rules)
	}
	writeJSON(w, 200, v)
}

// describeAttempt adds what a playing session's attempt says about it.
func (s *Server) describeAttempt(ctx context.Context, np *nowPlaying) {
	l := s.pb().attempts
	l.mu.Lock()
	a := l.bySession[np.SessionID]
	var kind, provider, addon string
	if a != nil {
		np.AttemptID, np.Release, np.Stalls, np.StallMs, np.FirstFrameMs = a.ID, a.Release, a.Stalls, a.StallMs, a.FirstFrameMs
		kind, provider, addon = a.SourceKind, a.SourceProvider, a.SourceAddon
	}
	l.mu.Unlock()
	np.SourceName = cmp.Or(provider, addon, kind)
	if np.SourceName != "" {
		np.SourceState = s.DB.SourceState(ctx, np.SourceName)
	}
}

// ---------- attempts ----------

type attemptRow struct {
	*db.PlayAttempt
	UserName string `json:"userName"`
}

// handleAttempts pages through every press of play: days, user, item,
// outcome, method, q, offset and limit.
func (s *Server) handleAttempts(w http.ResponseWriter, r *http.Request) {
	s.flushAttempts(r.Context())
	q := r.URL.Query()
	f := db.AttemptQuery{UserID: q.Get("user"), ItemID: q.Get("item"), Outcome: q.Get("outcome"), Method: q.Get("method"), Search: q.Get("q"),
		Offset: max(queryInt(r, "offset", 0), 0), Limit: min(max(queryInt(r, "limit", 50), 1), 500)}
	if days := queryInt(r, "days", 0); days > 0 {
		f.Since = time.Now().AddDate(0, 0, -days).Unix()
	}
	list, total, err := s.DB.Attempts(r.Context(), f)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	names := s.DB.UserNames(r.Context())
	rows := []attemptRow{}
	for _, a := range list {
		a.SessionID = sessionFor(r, a.SessionID)
		rows = append(rows, attemptRow{a, names[a.UserID]})
	}
	writeJSON(w, 200, map[string]any{"total": total, "rows": rows})
}

// handleAttempt is one attempt and its timeline.
func (s *Server) handleAttempt(w http.ResponseWriter, r *http.Request) {
	s.flushAttempts(r.Context())
	a, err := s.DB.Attempt(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, 404, "attempt not found")
		return
	}
	events, err := s.DB.AttemptEvents(r.Context(), a)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	a.SessionID = sessionFor(r, a.SessionID)
	for i := range events {
		events[i].SessionID = sessionFor(r, events[i].SessionID)
	}
	writeJSON(w, 200, map[string]any{"attempt": attemptRow{a, s.DB.UserNames(r.Context())[a.UserID]}, "events": events})
}

type experienceGroup struct {
	Name          string `json:"name,omitempty"`
	Date          string `json:"date,omitempty"`
	Attempts      int    `json:"attempts"`
	Failed        int    `json:"failed"`
	StartMedianMs int64  `json:"startMedianMs"`
	Stalls        int    `json:"stalls"`
	starts        []int64
}

func (g *experienceGroup) add(a *db.PlayAttempt) {
	g.Attempts++
	g.Stalls += a.Stalls
	if failedStart(a) {
		g.Failed++
	}
	if t := startTime(a); t > 0 {
		g.starts = append(g.starts, t)
	}
}

// failedStart is an attempt that broke before any picture.
func failedStart(a *db.PlayAttempt) bool { return a.Outcome == outFailed && a.FirstFrameMs == 0 }

// startTime is how long an attempt took to show a picture: as the player
// says, else until the server was ready.
func startTime(a *db.PlayAttempt) int64 {
	if a.FirstFrameMs > 0 {
		return a.FirstFrameMs
	}
	if a.Outcome == outGaveUp || a.Outcome == outFailed {
		return 0
	}
	return a.ReadyMs
}

// percentile of sorted values, nearest rank.
func percentile(v []int64, p int) int64 {
	if len(v) == 0 {
		return 0
	}
	return v[max((len(v)*p+99)/100-1, 0)]
}

// experience sums up how playing has gone for viewers.
func (s *Server) experience(ctx context.Context, days int) (map[string]any, error) {
	since := time.Now().AddDate(0, 0, -days).Unix()
	list, err := s.DB.AttemptsSince(ctx, since)
	if err != nil {
		return nil, err
	}
	devices := map[string]string{}
	if ds, err := s.DB.Devices(ctx, ""); err == nil {
		for _, d := range ds {
			devices[d.ID] = d.Name
		}
	}
	var all experienceGroup
	byDevice, bySource, byDay := map[string]*experienceGroup{}, map[string]*experienceGroup{}, map[string]*experienceGroup{}
	group := func(m map[string]*experienceGroup, key string) *experienceGroup {
		if m[key] == nil {
			m[key] = &experienceGroup{Name: key}
		}
		return m[key]
	}
	gaveUp, direct, methods := 0, 0, 0
	for _, a := range list {
		// A refusal says nothing about how well playing works.
		if a.ErrorClass == errDenied || a.Outcome == outStarting {
			continue
		}
		all.add(a)
		if a.Outcome == outGaveUp {
			gaveUp++
		}
		if a.Method != "" {
			methods++
			if a.Method == "direct" {
				direct++
			}
		}
		group(byDevice, cmp.Or(devices[a.Device], a.Client, "Unknown")).add(a)
		if a.FileID != "" {
			group(bySource, cmp.Or(a.SourceProvider, a.SourceAddon, a.SourceKind, "files")).add(a)
		}
		group(byDay, time.Unix(a.StartedAt, 0).Format(time.DateOnly)).add(a)
	}
	finish := func(m map[string]*experienceGroup) []*experienceGroup {
		out := []*experienceGroup{}
		for _, g := range m {
			slices.Sort(g.starts)
			g.StartMedianMs = percentile(g.starts, 50)
			out = append(out, g)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Attempts != out[j].Attempts {
				return out[i].Attempts > out[j].Attempts
			}
			return out[i].Name < out[j].Name
		})
		return out
	}
	dayRows := finish(byDay)
	for _, g := range dayRows {
		g.Date, g.Name = g.Name, ""
	}
	sort.Slice(dayRows, func(i, j int) bool { return dayRows[i].Date < dayRows[j].Date })
	slices.Sort(all.starts)
	pct := func(n, of int) float64 {
		if of == 0 {
			return 0
		}
		return math.Round(float64(n)*1000/float64(of)) / 10
	}
	perHour := 0.0
	if h := s.DB.WatchedHours(ctx, since); h > 0 {
		perHour = math.Round(float64(all.Stalls)/h*100) / 100
	}
	return map[string]any{"days": days, "attempts": all.Attempts, "failed": all.Failed, "gaveUp": gaveUp,
		"startMedianMs": percentile(all.starts, 50), "startP90Ms": percentile(all.starts, 90), "stalls": all.Stalls,
		"stallsPerHour": perHour, "failedStartsPct": pct(all.Failed, all.Attempts), "directPct": pct(direct, methods),
		"byDevice": finish(byDevice), "bySource": finish(bySource), "byDay": dayRows}, nil
}

func (s *Server) handleExperience(w http.ResponseWriter, r *http.Request) {
	s.flushAttempts(r.Context())
	out, err := s.experience(r.Context(), min(max(queryInt(r, "days", 30), 1), 90))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, out)
}

// handleViewerUsage is one viewer's watching day by day, their devices and
// their latest attempts.
func (s *Server) handleViewerUsage(w http.ResponseWriter, r *http.Request) {
	s.flushAttempts(r.Context())
	ctx, id := r.Context(), chi.URLParam(r, "id")
	if _, err := s.DB.UserByID(ctx, id); err != nil {
		writeErr(w, 404, "viewer not found")
		return
	}
	days := min(max(queryInt(r, "days", 30), 1), 90)
	byDay, err := s.DB.ViewerDays(ctx, id, days)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	devices, err := s.DB.Devices(ctx, id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	attempts, _, err := s.DB.Attempts(ctx, db.AttemptQuery{UserID: id, Limit: 20})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"days": days, "byDay": byDay, "devices": devices, "attempts": attempts})
}

// encoderState is what a transcode's encoder is doing.
func encoderState(d stream.Delivery, state string) string {
	switch {
	case d.EncodeDone:
		return "done"
	case d.Throttled:
		return "ahead"
	case d.Encoding:
		return "running"
	case state == "paused":
		return "paused"
	}
	return ""
}
