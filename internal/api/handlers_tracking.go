package api

import (
	"net/http"
	"slices"
	"strings"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/tracking"
)

// ---------- trackers ----------
//
// Simkl, Trakt, MDBList and BingeCat share these handlers: /api/me/simkl/…,
// /api/me/trakt/… and so on.

func (s *Server) trackerReady(w http.ResponseWriter) bool {
	if s.Tracking == nil {
		writeErr(w, http.StatusServiceUnavailable, "tracking isn't running")
		return false
	}
	return true
}

// trackerOf is the tracker a /api/me/{simkl,trakt,…} route is for.
func trackerOf(r *http.Request) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/me/"), "/")
	if slices.Contains(db.Trackers, name) {
		return name
	}
	return db.Simkl
}

// trackerView is a tracker in the list the apps build their settings from.
type trackerView struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	tracking.TrackerStatus
}

// handleTrackers lists every tracker and where the user stands with it, so
// apps show the ones a server has without knowing them by name.
func (s *Server) handleTrackers(w http.ResponseWriter, r *http.Request) {
	if !s.trackerReady(w) {
		return
	}
	out := make([]trackerView, 0, len(db.Trackers))
	for _, id := range db.Trackers {
		st, err := s.Tracking.Status(r.Context(), id, principal(r).User.ID)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		out = append(out, trackerView{ID: id, Label: s.Tracking.Label(id), TrackerStatus: st})
	}
	writeJSON(w, 200, map[string]any{"trackers": out})
}

func (s *Server) handleTrackerStatus(w http.ResponseWriter, r *http.Request) {
	if !s.trackerReady(w) {
		return
	}
	st, err := s.Tracking.Status(r.Context(), trackerOf(r), principal(r).User.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, st)
}

// handleTrackerLink starts the sign-in: the user opens the returned URL (or
// enters the code at simkl.com/pin or trakt.tv/activate) and approves;
// GET /api/me/{simkl,trakt,…} shows when it's linked.
func (s *Server) handleTrackerLink(w http.ResponseWriter, r *http.Request) {
	if !s.trackerReady(w) {
		return
	}
	p, err := s.Tracking.Link(r.Context(), trackerOf(r), principal(r).User.ID)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) handleTrackerCancelLink(w http.ResponseWriter, r *http.Request) {
	if !s.trackerReady(w) {
		return
	}
	s.Tracking.CancelLinkFor(trackerOf(r), principal(r).User.ID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTrackerUnlink(w http.ResponseWriter, r *http.Request) {
	if !s.trackerReady(w) {
		return
	}
	if err := s.Tracking.Unlink(r.Context(), trackerOf(r), principal(r).User.ID); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTrackerPatch(w http.ResponseWriter, r *http.Request) {
	if !s.trackerReady(w) {
		return
	}
	var req struct {
		Scrobble  *bool `json:"scrobble"`
		Watchlist *bool `json:"watchlist"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	uid := principal(r).User.ID
	if req.Scrobble != nil {
		if err := s.DB.SetTrackerScrobble(r.Context(), trackerOf(r), uid, *req.Scrobble); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	if req.Watchlist != nil {
		if err := s.DB.SetTrackerWatchlist(r.Context(), trackerOf(r), uid, *req.Watchlist); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		if *req.Watchlist {
			s.Tracking.WatchlistChanged(uid)
		}
	}
	s.handleTrackerStatus(w, r)
}

func (s *Server) handleTrackerImport(w http.ResponseWriter, r *http.Request) {
	if !s.trackerReady(w) {
		return
	}
	uid := principal(r).User.ID
	if a, err := s.DB.GetTracker(r.Context(), trackerOf(r), uid); err != nil || a == nil {
		writeErr(w, 409, "link the account first")
		return
	}
	s.Tracking.ImportFrom(trackerOf(r), uid)
	w.WriteHeader(http.StatusAccepted)
}
