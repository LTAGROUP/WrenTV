package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/media"
)

// A device is one player a viewer uses. The server remembers what each
// turned out not to play, for a week, and chooses around it; an owner can
// also limit one by hand.

const (
	deviceMemory = 7 * 24 * time.Hour
	// A direct play that breaks this soon counts against the file's format.
	quickFailure = 15 * time.Second
)

// deviceID is stable for one user's device: its own id when the player sends
// one, else the player's name.
func deviceID(r *http.Request, userID string) string {
	key := strings.TrimSpace(r.Header.Get("X-WrenTV-Device"))
	if key == "" {
		key = "client:" + clientName(r)
	}
	sum := sha256.Sum256([]byte(userID + "\x00" + clip(key, 128)))
	return hex.EncodeToString(sum[:16])
}

func (s *Server) seeDevice(r *http.Request, userID string, caps media.ClientCaps) string {
	id := deviceID(r, userID)
	b, _ := json.Marshal(caps)
	client := clip(clientName(r), 60)
	if err := s.DB.SeenDevice(r.Context(), db.Device{ID: id, UserID: userID, Name: client, Client: client,
		Version: clip(r.Header.Get("X-WrenTV-Version"), 40), IP: s.clientIP(r), Caps: b}); err != nil {
		slog.Debug("device", "err", err)
	}
	return id
}

// playLimits is what a viewer's rules and device allow a play.
type playLimits struct {
	maxHeight, maxKbps                          int
	forceTranscode, preferDirect, noTranscoding bool
	// badVideo and badDirect are the lowest height class of each codec the
	// device couldn't play at all, or couldn't play directly.
	badVideo, badDirect map[string]int
}

// tighter says whether l allows less than old did.
func (l playLimits) tighter(old savedLimits) bool {
	return lower(old.MaxHeight, l.maxHeight) != old.MaxHeight || lower(old.MaxKbps, l.maxKbps) != old.MaxKbps ||
		(l.noTranscoding && !old.NoTranscoding) || (l.forceTranscode && !old.ForceTranscode)
}

// savedLimits are the limits a session was started under.
type savedLimits struct {
	MaxHeight      int  `json:"maxHeight,omitempty"`
	MaxKbps        int  `json:"maxKbps,omitempty"`
	NoTranscoding  bool `json:"noTranscoding,omitempty"`
	ForceTranscode bool `json:"forceTranscode,omitempty"`

	badVideo map[string]int
}

func (l playLimits) saved() savedLimits {
	return savedLimits{MaxHeight: l.maxHeight, MaxKbps: l.maxKbps, NoTranscoding: l.noTranscoding, ForceTranscode: l.forceTranscode,
		badVideo: l.badVideo}
}

// lower is the smaller of two limits, where 0 is none.
func lower(a, b int) int {
	if a == 0 || (b != 0 && b < a) {
		return b
	}
	return a
}

func (s *Server) playLimitsFor(ctx context.Context, rules db.ViewerRules, device, ip string) playLimits {
	l := playLimits{maxHeight: rules.MaxHeight, badVideo: map[string]int{}, badDirect: map[string]int{}}
	l.noTranscoding = rules.AllowTranscode != nil && !*rules.AllowTranscode
	if !isLocal(ip) {
		l.maxKbps = rules.MaxKbpsRemote
	}
	d, err := s.DB.Device(ctx, device)
	if err != nil {
		return l
	}
	o := d.Overrides
	l.maxHeight, l.maxKbps = lower(l.maxHeight, o.MaxHeight), lower(l.maxKbps, o.MaxKbps)
	l.forceTranscode, l.preferDirect = o.ForceTranscode, o.PreferDirect
	for _, f := range d.Failures {
		parts := strings.Split(f.What, ":")
		if len(parts) != 3 {
			continue
		}
		class, _ := strconv.Atoi(parts[2])
		m := l.badVideo
		switch parts[0] {
		case "direct":
			m = l.badDirect
		case "video":
		default:
			continue
		}
		if old, ok := m[parts[1]]; !ok || class < old {
			m[parts[1]] = class
		}
	}
	return l
}

// heightClass rounds a picture to the resolution it's sold as; a wide film
// is classed by its width.
func heightClass(f *db.MediaFile) int {
	h := fileHeight(f)
	switch {
	case f.Width >= 3200 || h >= 2000:
		return 2160
	case f.Width >= 1800 || h >= 1000:
		return 1080
	case f.Width >= 1200 || h >= 700:
		return 720
	case h > 0:
		return 480
	}
	return 0
}

// failedOn says the device couldn't play files like this one.
func failedOn(m map[string]int, f *db.MediaFile) bool {
	class, ok := m[f.VideoCodec]
	return ok && f.VideoCodec != "" && heightClass(f) >= class
}

// adjust keeps the server from asking the device for what it couldn't play.
func (l playLimits) adjust(caps media.ClientCaps, f *db.MediaFile) media.ClientCaps {
	caps.MaxKbps = lower(caps.MaxKbps, l.maxKbps)
	caps.ForceTranscode = caps.ForceTranscode || l.forceTranscode
	// What it couldn't decode is converted for it.
	if failedOn(l.badVideo, f) {
		caps.ForceTranscode = true
		caps.NativeVideo = without(caps.NativeVideo, f.VideoCodec)
	}
	if failedOn(l.badDirect, f) {
		caps.NativeContainers = nil
		caps.Engines = without(caps.Engines, "mpv")
		caps.ForceEngine = ""
		if len(caps.Engines) == 0 {
			caps.Engines = []string{"avplayer"}
		}
	}
	return caps
}

func without(list []string, v string) []string {
	out := []string{}
	for _, x := range list {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}

// deviceTrouble remembers a failure: at once when the player says it can't
// decode the picture, else when a direct play breaks almost at once, twice.
func (s *Server) deviceTrouble(ctx context.Context, a *db.PlayAttempt, message string) {
	f, err := s.DB.GetFile(ctx, a.FileID)
	if err != nil || f.VideoCodec == "" || a.Device == "" {
		return
	}
	what := f.VideoCodec + ":" + strconv.Itoa(heightClass(f))
	quick := time.Since(time.Unix(a.StartedAt, 0)) < quickFailure+time.Duration(a.ReadyMs)*time.Millisecond
	switch {
	case decodeError(message) && !soundError(message):
		err = s.DB.DeviceFailed(ctx, a.Device, "video:"+what, deviceMemory)
	case a.Method == string(media.MethodDirect) && quick:
		var seen []db.DeviceFailure
		seen, err = s.DB.DeviceFailures(ctx, a.Device)
		next := "strike:" + what
		for _, x := range seen {
			if x.What == next {
				next = "direct:" + what
			}
		}
		if err == nil {
			err = s.DB.DeviceFailed(ctx, a.Device, next, deviceMemory)
		}
	}
	if err != nil {
		slog.Debug("device failure", "err", err)
	}
}

// deviceWorked forgets a device's failures with what it has now played.
func (s *Server) deviceWorked(ctx context.Context, a *db.PlayAttempt) {
	f, err := s.DB.GetFile(ctx, a.FileID)
	if err != nil || f.VideoCodec == "" || a.Device == "" {
		return
	}
	what := f.VideoCodec + ":" + strconv.Itoa(heightClass(f))
	if a.Method != string(media.MethodTranscode) {
		_ = s.DB.DeviceRecovered(ctx, a.Device, "video:"+what)
	}
	if a.Method == string(media.MethodDirect) {
		_ = s.DB.DeviceRecovered(ctx, a.Device, "direct:"+what)
		_ = s.DB.DeviceRecovered(ctx, a.Device, "strike:"+what)
	}
}

// ---------- admin ----------

func (s *Server) handleViewerDevices(w http.ResponseWriter, r *http.Request) {
	list, err := s.DB.Devices(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, list)
}

// handleForgetDevice drops a device's record and stops what it's playing.
// Its sign-in can't be ended by itself: signing the viewer out everywhere does that.
func (s *Server) handleForgetDevice(w http.ResponseWriter, r *http.Request) {
	userID, id := chi.URLParam(r, "id"), chi.URLParam(r, "device")
	err := s.DB.DeleteDevice(r.Context(), userID, id)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, 404, "device not found")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	for _, sid := range s.sessionsOnDevice(id) {
		s.forgetSession(r.Context(), sid)
		s.Streams.Stop(sid)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePatchDevice(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Overrides     db.DeviceOverrides `json:"overrides"`
		ClearFailures bool               `json:"clearFailures"`
	}
	d, err := s.DB.Device(r.Context(), id)
	if err != nil {
		writeErr(w, 404, "device not found")
		return
	}
	req.Overrides = d.Overrides // fields left out stay
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.Overrides.MaxHeight < 0 || req.Overrides.MaxKbps < 0 {
		writeErr(w, 400, "limits can't be negative")
		return
	}
	if err := s.DB.SetDeviceOverrides(r.Context(), id, req.Overrides); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if req.ClearFailures {
		for _, f := range d.Failures {
			_ = s.DB.DeviceRecovered(r.Context(), id, f.What)
		}
	}
	d, err = s.DB.Device(r.Context(), id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, d)
}
