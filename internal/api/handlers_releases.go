package api

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/streaming"
)

// The console's Releases page: what was looked at and why, what is blocked
// or pinned, and who gets which quality.

func (s *Server) handleReleaseHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	rows, err := s.DB.Lookups(r.Context(), q.Get("itemId"), strings.TrimSpace(q.Get("q")), before, limit)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"lookups": nonNil(rows)})
}

func (s *Server) handleReleaseLookup(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	rec, err := s.DB.LookupByID(r.Context(), id)
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeErr(w, 404, "that lookup isn't kept any more")
	case err != nil:
		writeErr(w, 500, err.Error())
	default:
		rec.Candidates = nonNil(rec.Candidates)
		writeJSON(w, 200, rec)
	}
}

func (s *Server) handleBlocked(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Streaming.BlockedReleases(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"blocked": nonNil(rows)})
}

// releaseInput names a release by a stored stream, a version on screen, or
// its key from the history.
type releaseInput struct {
	StreamID string `json:"streamId"`
	FileID   string `json:"fileId"`
	Key      string `json:"key"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Reason   string `json:"reason"`
	ItemID   string `json:"itemId"`
}

// streamOf is the stored stream the input names, or nil.
func (s *Server) streamOf(r *http.Request, in releaseInput) (*db.Stream, error) {
	if in.FileID != "" {
		f, err := s.DB.GetFile(r.Context(), in.FileID)
		if err != nil || f.StreamID == "" {
			return nil, errors.New("that version isn't a stream")
		}
		in.StreamID = f.StreamID
	}
	if in.StreamID == "" {
		return nil, nil
	}
	st, err := s.DB.GetStream(r.Context(), in.StreamID)
	if err != nil {
		return nil, streaming.ErrNoRelease
	}
	return st, nil
}

func (s *Server) handleBlockRelease(w http.ResponseWriter, r *http.Request) {
	var in releaseInput
	if err := decode(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	st, err := s.streamOf(r, in)
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	if st != nil {
		err = s.Streaming.BlockStream(r.Context(), st.ID, strings.TrimSpace(in.Reason))
	} else {
		err = s.Streaming.Block(r.Context(), in.Key, in.Kind, in.Name, strings.TrimSpace(in.Reason), in.ItemID)
	}
	switch {
	case errors.Is(err, streaming.ErrNoRelease):
		writeErr(w, 400, "give a streamId, fileId or key")
	case err != nil:
		writeErr(w, 500, err.Error())
	default:
		writeJSON(w, 201, map[string]bool{"ok": true})
	}
}

func (s *Server) handleUnblockRelease(w http.ResponseWriter, r *http.Request) {
	ok, err := s.Streaming.Unblock(r.Context(), r.URL.Query().Get("key"))
	switch {
	case err != nil:
		writeErr(w, 500, err.Error())
	case !ok:
		writeErr(w, 404, "that release isn't blocked")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) handlePinned(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.PinnedReleases(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"pinned": nonNil(rows)})
}

func (s *Server) handlePin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		releaseInput
		Mode string `json:"mode"` // prefer (default) or strict
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	st, err := s.streamOf(r, in.releaseInput)
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	if st != nil {
		in.ItemID, in.Key, in.Name = st.ItemID, streaming.StreamDigest(st), st.Release
	}
	if in.ItemID == "" {
		writeErr(w, 400, "give an itemId and a key, or a streamId")
		return
	}
	switch err := s.Streaming.Pin(r.Context(), in.ItemID, in.Key, in.Name, in.Mode); {
	case errors.Is(err, db.ErrNotFound):
		writeErr(w, 404, "there's no such title")
	case err != nil:
		writeErr(w, 400, err.Error())
	default:
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
}

func (s *Server) handleUnpin(w http.ResponseWriter, r *http.Request) {
	ok, err := s.Streaming.Unpin(r.Context(), r.URL.Query().Get("itemId"))
	switch {
	case err != nil:
		writeErr(w, 500, err.Error())
	case !ok:
		writeErr(w, 404, "nothing is pinned for that title")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) handleProfiles(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"profiles": nonNil(s.Streaming.Profiles(r.Context())), "default": s.Streaming.DefaultProfile()})
}

// saveProfile applies the body over p, so fields left out are kept.
func (s *Server) saveProfile(w http.ResponseWriter, r *http.Request, p streaming.Profile, status int) {
	id := p.ID
	if err := decode(r, &p); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	p.ID = id
	p, err := s.Streaming.SaveProfile(r.Context(), p)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, status, p)
}

func (s *Server) handleAddProfile(w http.ResponseWriter, r *http.Request) {
	s.saveProfile(w, r, streaming.Profile{Position: len(s.Streaming.Profiles(r.Context()))}, 201)
}

func (s *Server) handleEditProfile(w http.ResponseWriter, r *http.Request) {
	for _, p := range s.Streaming.Profiles(r.Context()) {
		if p.ID == chi.URLParam(r, "id") {
			// Decoding reuses slices; these are the cache's.
			p.Applies.Users, p.Applies.Devices = slices.Clone(p.Applies.Users), slices.Clone(p.Applies.Devices)
			p.Spec.Qualities = slices.Clone(p.Spec.Qualities)
			p.Spec.PreferWords, p.Spec.ExcludeWords = slices.Clone(p.Spec.PreferWords), slices.Clone(p.Spec.ExcludeWords)
			s.saveProfile(w, r, p, 200)
			return
		}
	}
	writeErr(w, 404, "there's no such profile")
}

func (s *Server) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	ok, err := s.Streaming.DeleteProfile(r.Context(), chi.URLParam(r, "id"))
	switch {
	case err != nil:
		writeErr(w, 500, err.Error())
	case !ok:
		writeErr(w, 404, "there's no such profile")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

type simulated struct {
	StreamID string `json:"streamId"`
	Name     string `json:"name"`
	Quality  string `json:"quality"`
	Size     int64  `json:"size"`
	Provider string `json:"provider"`
	Allowed  bool   `json:"allowed"`
	Pinned   bool   `json:"pinned"`
	Rank     int    `json:"rank"`
	Reason   string `json:"reason"`
}

// handleSimulate shows which stored version a viewer would get, without
// searching anything, and what the last lookup passed over.
func (s *Server) handleSimulate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ItemID   string `json:"itemId"`
		UserID   string `json:"userId"`
		DeviceID string `json:"deviceId"`
		Away     bool   `json:"away"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if _, err := s.DB.GetItem(r.Context(), in.ItemID); err != nil {
		writeErr(w, 404, "there's no such title")
		return
	}
	sts, err := s.DB.StreamsForItem(r.Context(), in.ItemID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	p := s.Streaming.ProfileFor(r.Context(), in.UserID, in.DeviceID, !in.Away)
	pinned, strict := s.Streaming.PinnedStreams(r.Context(), in.ItemID)
	ranked := []simulated{}
	allowed := 0
	for _, st := range sts {
		info := streaming.FileInfo{Name: st.Release, Quality: st.Quality, Size: st.Size}
		x := simulated{StreamID: st.ID, Name: st.Release, Quality: st.Quality, Size: st.Size, Provider: st.Provider,
			Allowed: p.Allows(info), Pinned: pinned[st.ID], Rank: p.Rank(info)}
		switch {
		case strict && !x.Pinned:
			x.Allowed, x.Reason = false, "another release is pinned"
		case x.Pinned:
			x.Allowed, x.Reason = true, "pinned"
		case !x.Allowed:
			x.Reason = "the " + p.Name + " profile doesn't allow it"
		}
		if x.Allowed {
			allowed++
		}
		ranked = append(ranked, x)
	}
	// Nothing allowed plays anything rather than nothing.
	for i := range ranked {
		if allowed == 0 && !ranked[i].Allowed {
			ranked[i].Reason += ": used only because nothing else is stored"
		}
	}
	first := func(v bool) int {
		if v {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(ranked, func(a, b simulated) int {
		if d := first(a.Pinned) - first(b.Pinned); d != 0 {
			return d
		}
		if d := first(a.Allowed) - first(b.Allowed); d != 0 {
			return d
		}
		return b.Rank - a.Rank
	})
	out := map[string]any{"profile": p, "ranked": ranked, "considered": []db.Candidate{}, "lookupAt": int64(0)}
	if last, err := s.DB.Lookups(r.Context(), in.ItemID, "", 0, 1); err == nil && len(last) > 0 {
		if rec, err := s.DB.LookupByID(r.Context(), last[0].ID); err == nil {
			out["considered"], out["lookupAt"] = nonNil(rec.Candidates), rec.At
		}
	}
	writeJSON(w, 200, out)
}
