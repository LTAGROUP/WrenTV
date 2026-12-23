package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/arr"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/netguard"
	"github.com/LTAGROUP/wrentv/internal/redact"
)

// arrCalendar hands the calendar what Sonarr and Radarr expect.
func (s *Server) arrCalendar(ctx context.Context, from, to time.Time) ([]ArrRelease, error) {
	entries, err := s.ops().arr.Calendar(ctx, from, to)
	out := []ArrRelease{}
	for _, e := range entries {
		x := ArrRelease{Kind: e.Kind, Source: e.Source, Title: e.Title, TMDBID: e.TMDBID, SeasonNumber: e.Season,
			EpisodeNumber: e.Number, EpisodeTitle: e.Episode, Date: e.Date, HasFile: e.Downloaded}
		if e.AirsAt > 0 {
			x.AirAt = time.Unix(e.AirsAt, 0)
		}
		out = append(out, x)
	}
	return out, err
}

type integrationView struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	Enabled   bool   `json:"enabled"`
	CanAdd    bool   `json:"canAdd"`
	APIKeySet bool   `json:"apiKeySet"`
}

func viewIntegration(c config.ArrConfig) integrationView {
	address := c.URL
	if u, err := url.Parse(address); err == nil && u.User != nil {
		u.User = nil
		address = u.String()
	}
	return integrationView{ID: c.ID, Kind: c.Kind, Name: c.Name, URL: address, Enabled: c.Enabled, CanAdd: c.CanAdd, APIKeySet: c.APIKey != ""}
}

type integrationPatch struct {
	Kind    *string `json:"kind"`
	Name    *string `json:"name"`
	URL     *string `json:"url"`
	APIKey  *string `json:"apiKey"`
	Enabled *bool   `json:"enabled"`
	CanAdd  *bool   `json:"canAdd"`
}

// apply merges a patch and checks the result. An empty key keeps the saved
// one, unless the address changes: a key mustn't follow it somewhere new.
func (p *integrationPatch) apply(c *config.ArrConfig) error {
	if p.Name != nil {
		c.Name = strings.TrimSpace(*p.Name)
	}
	if p.URL != nil {
		address := strings.TrimRight(strings.TrimSpace(*p.URL), "/")
		if c.URL != "" && address != c.URL && address != viewIntegration(*c).URL {
			c.APIKey = ""
		}
		if address != viewIntegration(*c).URL {
			c.URL = address
		}
	}
	if p.APIKey != nil && strings.TrimSpace(*p.APIKey) != "" {
		c.APIKey = strings.TrimSpace(*p.APIKey)
	}
	if p.Enabled != nil {
		c.Enabled = *p.Enabled
	}
	if p.CanAdd != nil {
		c.CanAdd = *p.CanAdd
	}
	if !arr.ValidKind(c.Kind) {
		return &fieldError{"kind", "Choose Sonarr, Radarr or Seerr."}
	}
	if _, err := netguard.CheckURL(c.URL); err != nil {
		return &fieldError{"url", err.Error()}
	}
	if c.APIKey == "" {
		return &fieldError{"apiKey", "Enter the API key."}
	}
	if c.Name == "" {
		c.Name = map[string]string{arr.Sonarr: "Sonarr", arr.Radarr: "Radarr", arr.Seerr: "Seerr"}[c.Kind]
	}
	return nil
}

func (s *Server) integration(id string) (config.ArrConfig, bool) {
	for _, c := range s.Cfg.Snapshot().Arr {
		if c.ID == id {
			return c, true
		}
	}
	return config.ArrConfig{}, false
}

func (s *Server) handleIntegrations(w http.ResponseWriter, r *http.Request) {
	out := []integrationView{}
	for _, c := range s.Cfg.Snapshot().Arr {
		out = append(out, viewIntegration(c))
	}
	writeJSON(w, 200, map[string]any{"integrations": out})
}

func (s *Server) handleCreateIntegration(w http.ResponseWriter, r *http.Request) {
	var p integrationPatch
	if err := decode(r, &p); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	c := config.ArrConfig{ID: db.NewID(), Enabled: true}
	if p.Kind != nil {
		c.Kind = *p.Kind
	}
	err := p.apply(&c)
	if err == nil {
		err = s.Cfg.Update(func(n *config.Config) error { n.Arr = append(slices.Clone(n.Arr), c); return nil })
	}
	if err != nil {
		writeSettingsErr(w, err)
		return
	}
	writeJSON(w, 201, viewIntegration(c))
}

var errNoIntegration = errors.New("no such integration")

func (s *Server) handleUpdateIntegration(w http.ResponseWriter, r *http.Request) {
	var p integrationPatch
	if err := decode(r, &p); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	var saved config.ArrConfig
	err := s.Cfg.Update(func(n *config.Config) error {
		for i := range n.Arr {
			if n.Arr[i].ID == chi.URLParam(r, "id") {
				err := p.apply(&n.Arr[i])
				saved = n.Arr[i]
				return err
			}
		}
		return errNoIntegration
	})
	switch {
	case errors.Is(err, errNoIntegration):
		writeErr(w, 404, err.Error())
	case err != nil:
		writeSettingsErr(w, err)
	default:
		writeJSON(w, 200, viewIntegration(saved))
	}
}

func (s *Server) handleDeleteIntegration(w http.ResponseWriter, r *http.Request) {
	err := s.Cfg.Update(func(n *config.Config) error {
		keep := slices.DeleteFunc(slices.Clone(n.Arr), func(c config.ArrConfig) bool { return c.ID == chi.URLParam(r, "id") })
		if len(keep) == len(n.Arr) {
			return errNoIntegration
		}
		n.Arr = keep
		return nil
	})
	switch {
	case errors.Is(err, errNoIntegration):
		writeErr(w, 404, err.Error())
	case err != nil:
		writeErr(w, 500, err.Error())
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) writeIntegrationTest(w http.ResponseWriter, r *http.Request, c config.ArrConfig) {
	version, err := s.ops().arr.Test(r.Context(), c)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": redact.Plain(err)})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "version": version})
}

func (s *Server) handleTestIntegration(w http.ResponseWriter, r *http.Request) {
	c, ok := s.integration(chi.URLParam(r, "id"))
	if !ok {
		writeErr(w, 404, errNoIntegration.Error())
		return
	}
	s.writeIntegrationTest(w, r, c)
}

// handleTestNewIntegration tries settings before they're saved.
func (s *Server) handleTestNewIntegration(w http.ResponseWriter, r *http.Request) {
	var p integrationPatch
	if err := decode(r, &p); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	var c config.ArrConfig
	if p.Kind != nil {
		c.Kind = *p.Kind
	}
	if err := p.apply(&c); err != nil {
		writeSettingsErr(w, err)
		return
	}
	s.writeIntegrationTest(w, r, c)
}

func (s *Server) handleIntegrationOverview(w http.ResponseWriter, r *http.Request) {
	a, ctx := s.ops().arr, r.Context()
	requests := a.Requests(ctx)
	s.nameRequests(ctx, requests)
	writeJSON(w, 200, map[string]any{"servers": a.Status(ctx), "queue": a.Queue(ctx), "wanted": a.Wanted(ctx), "requests": requests})
}

// How long, and for how many, requests are looked up by name: the page is
// waiting, and an id is a fair answer for the rest.
const (
	namePatience = 5 * time.Second
	namedMost    = 50
)

// nameRequests says what each request is for.
func (s *Server) nameRequests(ctx context.Context, requests []arr.Request) {
	if s.TMDB == nil || !s.TMDB.Enabled() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, namePatience)
	defer cancel()
	for i := range requests[:min(len(requests), namedMost)] {
		q := &requests[i]
		if q.TMDBID <= 0 {
			continue
		}
		if q.Kind == "show" {
			if show, err := s.TMDB.Show(ctx, q.TMDBID); err == nil {
				q.Title = show.Name
			}
		} else if movie, err := s.TMDB.Movie(ctx, q.TMDBID); err == nil {
			q.Title = movie.Title
		}
	}
}

func arrStatus(err error) int {
	switch {
	case errors.Is(err, arr.ErrNotFound):
		return 404
	case errors.Is(err, arr.ErrCannotAdd):
		return 403
	case errors.Is(err, arr.ErrExists):
		return 409
	case errors.Is(err, arr.ErrUnsupported):
		return 400
	}
	return 502
}

func (s *Server) handleIntegrationOptions(w http.ResponseWriter, r *http.Request) {
	o, err := s.ops().arr.Options(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, arrStatus(err), err.Error())
		return
	}
	writeJSON(w, 200, o)
}

func (s *Server) handleIntegrationAdd(w http.ResponseWriter, r *http.Request) {
	var req arr.AddRequest
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.ops().arr.Add(r.Context(), chi.URLParam(r, "id"), req); err != nil {
		writeErr(w, arrStatus(err), err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"added": true})
}
