package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/apikey"
	"github.com/LTAGROUP/wrentv/internal/auth"
	"github.com/LTAGROUP/wrentv/internal/db"
)

// authenticateKey serves a request made with a named API key, if the key is
// good and its scope covers the request.
func (s *Server) authenticateKey(w http.ResponseWriter, r *http.Request, next http.Handler, secret string) {
	k, err := s.DB.APIKeyByHash(r.Context(), apikey.Hash(secret))
	switch {
	case errors.Is(err, db.ErrNotFound) || (err == nil && k.ExpiresAt > 0 && db.Now() >= k.ExpiresAt):
		writeErr(w, http.StatusUnauthorized, "invalid or expired API key")
		return
	case err != nil:
		writeErr(w, 500, "couldn't check the API key")
		return
	case !apikey.ValidScope(k.Scope) || !apikey.Allowed(k.Scope, r):
		writeErr(w, http.StatusForbidden, "this API key isn't allowed to do that")
		return
	}
	_ = s.DB.TouchAPIKey(r.Context(), k.ID)
	// A read key is an admin only where it must be to see the server's pages.
	role := "admin"
	if k.Scope == apikey.Read && !strings.HasPrefix(r.URL.Path, "/api/admin/") {
		role = "user"
	}
	p := &auth.Principal{User: &db.User{ID: "apikey:" + k.ID, DisplayName: "API key " + k.Name}, Role: role}
	next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
}

// byKey says a request was made with a named API key, not by a person.
func byKey(r *http.Request) bool {
	p := principal(r)
	return p != nil && p.User != nil && strings.HasPrefix(p.User.ID, "apikey:")
}

// sessionFor is a playback session's id as r may see it. The id alone plays
// the stream, so API keys get a stand-in that only tells sessions apart.
func sessionFor(r *http.Request, id string) string {
	if id == "" || !byKey(r) {
		return id
	}
	return "s-" + apikey.Hash("session:" + id)[:12]
}

func (s *Server) handleAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.DB.APIKeys(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"keys": keys})
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		Scope       string `json:"scope"`
		ExpiresDays int    `json:"expiresDays"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	switch {
	case req.Name == "" || len(req.Name) > 80:
		writeSettingsErr(w, &fieldError{"name", "Name the key (up to 80 characters)."})
		return
	case !apikey.ValidScope(req.Scope):
		writeSettingsErr(w, &fieldError{"scope", "Choose read or full."})
		return
	case req.ExpiresDays < 0 || req.ExpiresDays > 3650:
		writeSettingsErr(w, &fieldError{"expiresDays", "Keys can last up to 10 years (0 for no end)."})
		return
	}
	secret, shown, hash := apikey.Generate()
	k := &db.APIKey{Name: req.Name, Scope: req.Scope, Prefix: shown}
	if req.ExpiresDays > 0 {
		k.ExpiresAt = db.Now() + int64(req.ExpiresDays)*86400
	}
	if err := s.DB.CreateAPIKey(r.Context(), k, hash); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"key": k, "secret": secret})
}

func (s *Server) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	switch err := s.DB.DeleteAPIKey(r.Context(), chi.URLParam(r, "id")); {
	case errors.Is(err, db.ErrNotFound):
		writeErr(w, 404, "no such key")
	case err != nil:
		writeErr(w, 500, err.Error())
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
