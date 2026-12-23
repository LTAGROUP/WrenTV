package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/notify"
	"github.com/LTAGROUP/wrentv/internal/redact"
)

// channelView is a channel without its secrets, which are only ever written.
type channelView struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Kind    string            `json:"kind"`
	Enabled bool              `json:"enabled"`
	Events  []string          `json:"events"`
	Config  map[string]string `json:"config"`
	// SecretsSet says which secret settings have a value.
	SecretsSet map[string]bool `json:"secretsSet"`
}

func secretFields(kind string) map[string]bool {
	out := map[string]bool{}
	for _, k := range notify.Kinds() {
		if k.Kind != kind {
			continue
		}
		for _, f := range k.Fields {
			if f.Secret {
				out[f.Name] = true
			}
		}
	}
	return out
}

func viewChannel(c *db.NotificationChannel) channelView {
	v := channelView{ID: c.ID, Name: c.Name, Kind: c.Kind, Enabled: c.Enabled, Events: c.Events, Config: map[string]string{}, SecretsSet: map[string]bool{}}
	secret := secretFields(c.Kind)
	for name := range secret {
		v.SecretsSet[name] = c.Config[name] != ""
	}
	for name, val := range c.Config {
		if !secret[name] {
			v.Config[name] = val
		}
	}
	return v
}

type channelPatch struct {
	Name    *string           `json:"name"`
	Kind    *string           `json:"kind"`
	Enabled *bool             `json:"enabled"`
	Events  *[]string         `json:"events"`
	Config  map[string]string `json:"config"`
}

// Changing where a channel sends means its saved secrets must be typed
// again, so they can't be redirected somewhere else.
var destinations = []string{"host", "url"}

// apply merges a patch. A secret left empty keeps the saved one.
func (p *channelPatch) apply(c *db.NotificationChannel) error {
	if p.Name != nil {
		c.Name = strings.TrimSpace(*p.Name)
	}
	if p.Enabled != nil {
		c.Enabled = *p.Enabled
	}
	if p.Events != nil {
		events := []string{}
		for _, e := range *p.Events {
			if !notify.KnownEvent(e) {
				return &fieldError{"events", "Unknown event: " + e}
			}
			events = append(events, e)
		}
		c.Events = events
	}
	secret := secretFields(c.Kind)
	cfg := map[string]string{}
	for k, v := range c.Config {
		cfg[k] = v
	}
	for _, d := range destinations {
		if v := strings.TrimSpace(p.Config[d]); v != "" && v != c.Config[d] && c.Config[d] != "" {
			for name := range secret {
				delete(cfg, name)
			}
		}
	}
	for k, v := range p.Config {
		if secret[k] && v == "" {
			continue
		}
		cfg[k] = v
	}
	clean, err := notify.Validate(c.Kind, cfg)
	var fe *notify.FieldError
	if errors.As(err, &fe) {
		return &fieldError{fe.Field, fe.Message}
	} else if err != nil {
		return err
	}
	c.Config = clean
	if c.Name == "" {
		c.Name = c.Kind
	}
	return nil
}

func (s *Server) handleChannels(w http.ResponseWriter, r *http.Request) {
	channels, err := s.DB.NotificationChannels(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	views := []channelView{}
	for _, c := range channels {
		views = append(views, viewChannel(c))
	}
	writeJSON(w, 200, map[string]any{"channels": views, "kinds": notify.Kinds(), "events": notify.Events()})
}

func (s *Server) handleNotificationKinds(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"kinds": notify.Kinds(), "events": notify.Events()})
}

func (s *Server) saveChannel(w http.ResponseWriter, r *http.Request, c *db.NotificationChannel, p *channelPatch, status int) {
	if err := p.apply(c); err != nil {
		writeSettingsErr(w, err)
		return
	}
	if err := s.DB.SaveNotificationChannel(r.Context(), c); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, status, viewChannel(c))
}

func (s *Server) handleCreateChannel(w http.ResponseWriter, r *http.Request) {
	var p channelPatch
	if err := decode(r, &p); err != nil || p.Kind == nil {
		writeSettingsErr(w, &fieldError{"kind", "Choose what kind of channel to add."})
		return
	}
	if p.Events == nil {
		suggested := []string{}
		for _, e := range notify.Events() {
			if e.Suggested {
				suggested = append(suggested, e.Kind)
			}
		}
		p.Events = &suggested
	}
	s.saveChannel(w, r, &db.NotificationChannel{Kind: *p.Kind, Enabled: true, Config: map[string]string{}, Events: []string{}}, &p, 201)
}

func (s *Server) channelOr404(w http.ResponseWriter, r *http.Request) *db.NotificationChannel {
	c, err := s.DB.NotificationChannel(r.Context(), chi.URLParam(r, "id"))
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeErr(w, 404, "no such channel")
	case err != nil:
		writeErr(w, 500, err.Error())
	default:
		return c
	}
	return nil
}

func (s *Server) handleUpdateChannel(w http.ResponseWriter, r *http.Request) {
	c := s.channelOr404(w, r)
	if c == nil {
		return
	}
	var p channelPatch
	if err := decode(r, &p); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	s.saveChannel(w, r, c, &p, 200)
}

func (s *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	switch err := s.DB.DeleteNotificationChannel(r.Context(), chi.URLParam(r, "id")); {
	case errors.Is(err, db.ErrNotFound):
		writeErr(w, 404, "no such channel")
	case err != nil:
		writeErr(w, 500, err.Error())
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) handleTestChannel(w http.ResponseWriter, r *http.Request) {
	c := s.channelOr404(w, r)
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	if err := s.ops().notify.Test(ctx, c.ID); err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": redact.Plain(err)})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleNotificationLog(w http.ResponseWriter, r *http.Request) {
	entries, err := s.DB.NotificationLog(r.Context(), r.URL.Query().Get("channel"), queryInt(r, "limit", 100))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"entries": entries})
}
