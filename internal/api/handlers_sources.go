package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/breaker"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/redact"
	"github.com/LTAGROUP/wrentv/internal/streaming"
	"github.com/LTAGROUP/wrentv/internal/usenet"
)

// The console's Sources page: every place the server plays from as one list
// of cards, each added, tested and paused on its own. Keys, passwords and
// addon links are only ever written, never sent back.

type sourceCard struct {
	ID          string          `json:"id"`
	Kind        string          `json:"kind"` // debrid, usenet, indexer, addon or livetv
	Name        string          `json:"name"`
	Provider    string          `json:"provider"`
	Enabled     bool            `json:"enabled"`
	Configured  bool            `json:"configured"`
	Paused      bool            `json:"paused"`
	State       string          `json:"state"` // ok, degraded, down, off or unchecked
	Reason      string          `json:"reason"`
	Fix         string          `json:"fix"`
	Order       int             `json:"order"`
	Until       int64           `json:"until"` // Unix seconds; 0 when not set aside
	LastOK      int64           `json:"lastOk"`
	LastFail    int64           `json:"lastFail"`
	Account     *sourceAccount  `json:"account,omitempty"`
	Connections *sourceConns    `json:"connections,omitempty"`
	Usage       sourceUsage     `json:"usage"`
	Settings    *sourceSettings `json:"settings,omitempty"`
}

type sourceAccount struct {
	Plan    string `json:"plan"`
	Expires string `json:"expires"`
	Premium bool   `json:"premium"`
}

type sourceConns struct {
	Used  int `json:"used"`
	Limit int `json:"limit"`
}

type usageTotals struct {
	OK     int64 `json:"ok"`
	Failed int64 `json:"failed"`
	Bytes  int64 `json:"bytes"`
	AvgMS  int64 `json:"avgMs"`
	ms     int64
}

type sourceUsage struct {
	Today usageTotals `json:"today"`
	Month usageTotals `json:"month"` // the last 30 days
}

// sourceSettings are a source's editable fields, without its secrets.
type sourceSettings struct {
	Address     string `json:"address,omitempty"` // host only: links can hold keys
	SecretSet   bool   `json:"secretSet"`
	Host        string `json:"host,omitempty"`
	Port        int    `json:"port,omitempty"`
	TLS         bool   `json:"tls"`
	Username    string `json:"username,omitempty"`
	Connections int    `json:"connections,omitempty"`
	Backup      bool   `json:"backup"`
	Type        string `json:"type,omitempty"` // livetv: m3u, xtream or stremio
}

// sourceInput is what adds or changes a source. Fields left out are kept.
type sourceInput struct {
	Kind        string  `json:"kind"`
	Provider    string  `json:"provider"` // debrid: torbox, alldebrid or realdebrid
	Name        *string `json:"name"`
	Enabled     *bool   `json:"enabled"`
	URL         *string `json:"url"`
	Key         *string `json:"key"` // debrid and indexer API key
	Host        *string `json:"host"`
	Port        *int    `json:"port"`
	TLS         *bool   `json:"tls"`
	Username    *string `json:"username"`
	Password    *string `json:"password"`
	Connections *int    `json:"connections"`
	Backup      *bool   `json:"backup"`
	Type        *string `json:"type"` // livetv
	EPGURL      *string `json:"epgUrl"`
	UserAgent   *string `json:"userAgent"`
	// Test tries the source first and saves nothing if it doesn't answer.
	Test bool `json:"test"`
}

// sourceRef is a card and where its source is kept.
type sourceRef struct {
	id, kind, name string
	index          int // in its config list
}

// healthID is what the source's breaker and usage are kept under.
func (r sourceRef) healthID() string { return streaming.SourceID(r.kind, r.name) }

// sourceRefs lists every configured source in order. Two with one name get
// ids ending -2, -3.
func sourceRefs(c config.Config) []sourceRef {
	var out []sourceRef
	seen := map[string]int{}
	add := func(kind, name, id string, i int) {
		seen[id]++
		if n := seen[id]; n > 1 {
			id += "-" + strconv.Itoa(n)
		}
		out = append(out, sourceRef{id: id, kind: kind, name: name, index: i})
	}
	for i, p := range providerOrder(c.Streaming.ProviderOrder) {
		add(streaming.KindDebrid, p, streaming.SourceID(streaming.KindDebrid, p), i)
	}
	for i, ns := range c.Streaming.NewsServers {
		add(streaming.KindUsenet, ns.Host, streaming.SourceID(streaming.KindUsenet, ns.Host), i)
	}
	for i, ix := range c.Streaming.Indexers {
		add(streaming.KindIndexer, ix.Name, streaming.SourceID(streaming.KindIndexer, ix.Name), i)
	}
	for i, a := range c.Streaming.Addons {
		add(streaming.KindAddon, a.Name, streaming.SourceID(streaming.KindAddon, a.Name), i)
	}
	for i, src := range c.LiveTV.Sources {
		add(streaming.KindLiveTV, src.Name, streaming.KindLiveTV+":"+src.ID, i)
	}
	return out
}

var errSourceGone = errors.New("that source was changed or removed meanwhile: reload and try again")

// entry is a source's saved settings; debrid services have none that move.
func entry(c config.Config, r sourceRef) any {
	switch r.kind {
	case streaming.KindUsenet:
		return c.Streaming.NewsServers[r.index]
	case streaming.KindIndexer:
		return c.Streaming.Indexers[r.index]
	case streaming.KindAddon:
		return c.Streaming.Addons[r.index]
	case streaming.KindLiveTV:
		return c.LiveTV.Sources[r.index]
	}
	return nil
}

// refIn is where the source found in seen is in c now. Lists change between
// a request arriving and its change being made, so an index from before
// mustn't be used.
func refIn(c, seen config.Config, ref sourceRef) (sourceRef, error) {
	for _, now := range sourceRefs(c) {
		if now.id == ref.id && reflect.DeepEqual(entry(c, now), entry(seen, ref)) {
			return now, nil
		}
	}
	return ref, errSourceGone
}

// changeStatus is the status for a change that couldn't be saved.
func changeStatus(err error, otherwise int) int {
	if errors.Is(err, errSourceGone) {
		return http.StatusConflict
	}
	return otherwise
}

func (s *Server) findSource(w http.ResponseWriter, r *http.Request) (sourceRef, config.Config, bool) {
	id, err := url.PathUnescape(chi.URLParam(r, "id"))
	if err != nil {
		id = chi.URLParam(r, "id")
	}
	c := s.Cfg.Snapshot()
	for _, ref := range sourceRefs(c) {
		if ref.id == id {
			return ref, c, true
		}
	}
	writeErr(w, 404, "there's no such source")
	return sourceRef{}, c, false
}

var linkRE = regexp.MustCompile(`(?i)\b(https?|stremio)://[^\s"']+`)

// scrub cuts links in a message down to their host: playlist and addon
// links carry logins.
func scrub(msg string) string {
	return linkRE.ReplaceAllStringFunc(msg, func(l string) string {
		if h := hostOf(l); h != "" {
			return h
		}
		return "the link"
	})
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Host
	}
	return ""
}

// usageBySource totals today's and the last 30 days' counts.
func (s *Server) usageBySource(ctx context.Context) map[string]*sourceUsage {
	s.Streaming.FlushUsage()
	out := map[string]*sourceUsage{}
	now := time.Now().UTC()
	rows, err := s.DB.SourceUsageSince(ctx, now.AddDate(0, 0, -29).Format("2006-01-02"))
	if err != nil {
		return out
	}
	today := now.Format("2006-01-02")
	for _, row := range rows {
		u := out[row.Source]
		if u == nil {
			u = &sourceUsage{}
			out[row.Source] = u
		}
		add := func(t *usageTotals) {
			t.OK, t.Failed, t.Bytes, t.ms = t.OK+row.OK, t.Failed+row.Failed, t.Bytes+row.Bytes, t.ms+row.MS
			if n := t.OK + t.Failed; n > 0 {
				t.AvgMS = t.ms / n
			}
		}
		add(&u.Month)
		if row.Day == today {
			add(&u.Today)
		}
	}
	return out
}

func (s *Server) sourceCards(ctx context.Context) []sourceCard {
	c := s.Cfg.Snapshot()
	usage := s.usageBySource(ctx)
	conns := s.Streaming.Connections()
	out := []sourceCard{}
	for _, ref := range sourceRefs(c) {
		out = append(out, s.sourceCard(ref, c, usage, conns))
	}
	return out
}

func (s *Server) sourceCard(ref sourceRef, c config.Config, usage map[string]*sourceUsage, conns map[string][2]int) sourceCard {
	hid := ref.healthID()
	card := sourceCard{ID: ref.id, Kind: ref.kind, Name: ref.name, Provider: ref.kind, Order: ref.index, Enabled: true, Configured: true}
	if u := usage[hid]; u != nil {
		card.Usage = *u
	}
	st := s.Streaming.SourceState(hid, ref.name)
	card.Paused, card.State, card.Reason, card.Fix = st.Paused, st.State, st.Reason, st.Fix
	card.Until, card.LastOK, card.LastFail = st.Until, st.LastOK, st.LastFail
	off := ""
	switch ref.kind {
	case streaming.KindDebrid:
		key := *debridKeys(&c.Streaming)[ref.name]
		card.Name, card.Provider = debridNames[ref.name], ref.name
		card.Configured, card.Enabled = key != "", key != "" && !st.Paused
		card.Settings = &sourceSettings{SecretSet: key != ""}
		if a, ok := s.Streaming.DebridAccount(ref.name, key); ok && key != "" {
			// An account that couldn't be read has no plan to report.
			if a.OK {
				plan := "free"
				if a.Premium {
					plan = "premium"
				}
				card.Account = &sourceAccount{Plan: plan, Expires: a.Expires, Premium: a.Premium}
			}
			if !a.OK {
				card.State, card.Reason, card.Fix = breaker.Down, a.Error, "Check the key for "+card.Name+"."
			} else if card.State == "unchecked" {
				card.State = breaker.OK
			}
		}
		if key == "" {
			off = "No key yet."
		}
	case streaming.KindUsenet:
		ns := c.Streaming.NewsServers[ref.index]
		card.Enabled = ns.Enabled
		card.Settings = &sourceSettings{Host: ns.Host, Port: ns.Port, TLS: ns.TLS, Username: ns.Username, SecretSet: ns.Password != "",
			Connections: ns.Connections, Backup: ns.Backup}
		card.Connections = &sourceConns{Used: conns[hid][0], Limit: conns[hid][1]}
		if card.Connections.Limit == 0 {
			card.Connections.Limit = ns.Connections
		}
	case streaming.KindIndexer:
		ix := c.Streaming.Indexers[ref.index]
		card.Enabled, card.Configured = ix.Enabled, ix.URL != "" && ix.APIKey != ""
		card.Settings = &sourceSettings{Address: hostOf(ix.URL), SecretSet: ix.APIKey != ""}
		if !card.Configured {
			off = "No key yet."
		}
	case streaming.KindAddon:
		a := c.Streaming.Addons[ref.index]
		card.Enabled = a.Enabled
		card.Settings = &sourceSettings{Address: hostOf(a.URL), SecretSet: a.URL != ""}
	case streaming.KindLiveTV:
		src := c.LiveTV.Sources[ref.index]
		card.Provider, card.Enabled, card.Paused = src.Kind, src.Enabled, false
		card.Settings = &sourceSettings{Address: hostOf(src.URL), Username: src.Username, SecretSet: src.Password != "" || src.URL != "", Type: src.Kind}
		if !c.LiveTV.Enabled {
			off = "Live TV is turned off."
		}
		if s.LiveTV != nil {
			status := s.LiveTV.Status()
			for _, e := range status.Errors {
				if msg, ok := strings.CutPrefix(e, src.Name+": "); ok {
					card.State, card.Reason = breaker.Down, scrub(msg)
					card.Fix = "Check the link or login for " + src.Name + "."
				}
			}
			if card.State == "unchecked" && !status.Refreshed.IsZero() {
				card.State, card.LastOK = breaker.OK, status.Refreshed.Unix()
			}
		}
	}
	switch {
	case off != "":
		card.State, card.Reason, card.Fix = "off", off, ""
	case card.Paused:
		card.State, card.Reason, card.Fix = "off", "Paused.", ""
	case !card.Enabled:
		card.State, card.Reason, card.Fix = "off", "Turned off.", ""
	}
	return card
}

func (s *Server) handleSources(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.sourceCards(r.Context()))
}

func (s *Server) writeSource(w http.ResponseWriter, r *http.Request, status int, id string) {
	for _, card := range s.sourceCards(r.Context()) {
		if card.ID == id {
			writeJSON(w, status, card)
			return
		}
	}
	writeErr(w, 404, "there's no such source")
}

func target(ref sourceRef, c config.Config) streaming.TestTarget {
	t := streaming.TestTarget{ID: ref.healthID(), Kind: ref.kind, Name: ref.name}
	switch ref.kind {
	case streaming.KindDebrid:
		t.Key = *debridKeys(&c.Streaming)[ref.name]
	case streaming.KindUsenet:
		t.Server = c.Streaming.NewsServers[ref.index]
	case streaming.KindIndexer:
		ix := c.Streaming.Indexers[ref.index]
		t.URL, t.Key = ix.URL, ix.APIKey
	case streaming.KindAddon:
		t.URL = c.Streaming.Addons[ref.index].URL
	}
	return t
}

func (s *Server) handleTestSource(w http.ResponseWriter, r *http.Request) {
	ref, c, ok := s.findSource(w, r)
	if !ok {
		return
	}
	if ref.kind != streaming.KindLiveTV {
		writeJSON(w, 200, s.Streaming.TestSource(r.Context(), target(ref, c)))
		return
	}
	if s.LiveTV == nil {
		writeErr(w, 503, "live TV isn't running")
		return
	}
	began := time.Now()
	channels, _, err := s.LiveTV.Check(r.Context(), c.LiveTV.Sources[ref.index])
	res := streaming.TestResult{MS: time.Since(began).Milliseconds()}
	if err != nil {
		res.Message = scrub(redact.URL(err).Error())
	} else {
		res.OK, res.Message = true, fmt.Sprintf("Working: %d channels.", channels)
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleSpeedSource(w http.ResponseWriter, r *http.Request) {
	ref, c, ok := s.findSource(w, r)
	if !ok {
		return
	}
	res, err := s.Streaming.SpeedTest(r.Context(), target(ref, c))
	switch {
	case errors.Is(err, streaming.ErrNoSample):
		writeErr(w, 409, err.Error())
	case err != nil && (ref.kind == streaming.KindDebrid || ref.kind == streaming.KindUsenet):
		writeErr(w, 502, redact.URL(err).Error())
	case err != nil:
		writeErr(w, 400, err.Error())
	default:
		writeJSON(w, 200, res)
	}
}

// changeSources saves a change and lets what depends on it catch up.
func (s *Server) changeSources(r *http.Request, kind string, fn func(*config.Config) error) error {
	if err := s.Cfg.Update(fn); err != nil {
		return err
	}
	if kind == streaming.KindLiveTV {
		if s.LiveTV != nil {
			s.LiveTV.Refresh(true)
		}
	} else if s.Streaming.Active() {
		_, _ = s.Streaming.Libraries(r.Context())
	}
	return nil
}

func (s *Server) handlePauseSource(w http.ResponseWriter, r *http.Request) {
	ref, seen, ok := s.findSource(w, r)
	if !ok {
		return
	}
	var req struct {
		On bool `json:"on"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	var err error
	if ref.kind == streaming.KindLiveTV {
		// Live TV has no breaker: pausing a source turns it off.
		err = s.changeSources(r, ref.kind, func(c *config.Config) error {
			now, err := refIn(*c, seen, ref)
			if err != nil {
				return err
			}
			c.LiveTV.Sources[now.index].Enabled = !req.On
			return nil
		})
	} else {
		err = s.Streaming.PauseSource(r.Context(), ref.healthID(), ref.name, req.On)
	}
	if err != nil {
		writeErr(w, changeStatus(err, 500), err.Error())
		return
	}
	s.writeSource(w, r, 200, ref.id)
}

func (s *Server) handleResumeSource(w http.ResponseWriter, r *http.Request) {
	ref, seen, ok := s.findSource(w, r)
	if !ok {
		return
	}
	var err error
	if ref.kind == streaming.KindLiveTV {
		err = s.changeSources(r, ref.kind, func(c *config.Config) error {
			now, err := refIn(*c, seen, ref)
			if err != nil {
				return err
			}
			c.LiveTV.Sources[now.index].Enabled = true
			return nil
		})
	} else {
		err = s.Streaming.ResumeSource(r.Context(), ref.healthID(), ref.name)
	}
	if err != nil {
		writeErr(w, changeStatus(err, 500), err.Error())
		return
	}
	s.writeSource(w, r, 200, ref.id)
}

func str(p *string, old string) string {
	if p == nil {
		return old
	}
	return strings.TrimSpace(*p)
}

// secret keeps what's saved unless something was typed.
func secret(p *string, old string) string {
	if p == nil || strings.TrimSpace(*p) == "" || *p == maskedPassword {
		return old
	}
	return strings.TrimSpace(*p)
}

func flag(p *bool, old bool) bool {
	if p == nil {
		return old
	}
	return *p
}

func number(p *int, old int) int {
	if p == nil {
		return old
	}
	return *p
}

// copySources is the configuration with its source lists copied, so a change
// can be tried without touching the live one.
func copySources(c config.Config) config.Config {
	st := &c.Streaming
	st.NewsServers, st.Indexers = slices.Clone(st.NewsServers), slices.Clone(st.Indexers)
	st.Addons, c.LiveTV.Sources = slices.Clone(st.Addons), slices.Clone(c.LiveTV.Sources)
	return c
}

// tryAdd tests a source that isn't saved yet, answering the request itself
// when it can't be used. An addon takes the name it gives itself.
func (s *Server) tryAdd(w http.ResponseWriter, r *http.Request, in *sourceInput, add func(*config.Config) error) bool {
	next := copySources(s.Cfg.Snapshot())
	if err := add(&next); err != nil {
		writeErr(w, 400, err.Error())
		return false
	}
	ref := sourceRef{kind: in.Kind}
	switch in.Kind {
	case streaming.KindDebrid:
		ref.name = in.Provider
	case streaming.KindUsenet:
		ref.index = len(next.Streaming.NewsServers) - 1
		ref.name = next.Streaming.NewsServers[ref.index].Host
	case streaming.KindIndexer:
		ref.index = len(next.Streaming.Indexers) - 1
		ref.name = next.Streaming.Indexers[ref.index].Name
	case streaming.KindAddon:
		ref.index = len(next.Streaming.Addons) - 1
		ref.name = next.Streaming.Addons[ref.index].Name
	case streaming.KindLiveTV:
		ref.index = len(next.LiveTV.Sources) - 1
		ref.name = next.LiveTV.Sources[ref.index].Name
	}
	res, ok := s.probeSource(w, r, ref, next)
	if ok && in.Kind == streaming.KindAddon && str(in.Name, "") == "" && res.Name != "" {
		in.Name = &res.Name
	}
	return ok
}

func (s *Server) passes(w http.ResponseWriter, r *http.Request, ref sourceRef, c config.Config) bool {
	_, ok := s.probeSource(w, r, ref, c)
	return ok
}

// probeSource answers 422 with why when the source in c doesn't work.
func (s *Server) probeSource(w http.ResponseWriter, r *http.Request, ref sourceRef, c config.Config) (streaming.TestResult, bool) {
	var res streaming.TestResult
	if ref.kind == streaming.KindLiveTV {
		if s.LiveTV == nil {
			writeErr(w, 503, "live TV isn't running")
			return res, false
		}
		if _, _, err := s.LiveTV.Check(r.Context(), c.LiveTV.Sources[ref.index]); err != nil {
			writeErr(w, 422, scrub(redact.Plain(err)))
			return res, false
		}
		return res, true
	}
	if res = s.Streaming.ProbeSource(r.Context(), target(ref, c)); !res.OK {
		writeErr(w, 422, scrub(res.Message))
		return res, false
	}
	return res, true
}

// testSaved records a first good answer against a source just saved, so its
// card doesn't say it was never checked.
func (s *Server) testSaved(ctx context.Context, id string) {
	c := s.Cfg.Snapshot()
	for _, ref := range sourceRefs(c) {
		if ref.id == id && ref.kind != streaming.KindLiveTV {
			s.Streaming.RecordTest(target(ref, c), streaming.TestResult{OK: true}, false, 0)
		}
	}
}

// putSource adds (index -1) or changes one source in c.
func putSource(c *config.Config, kind string, index int, in sourceInput) error {
	taken := func(n int, name func(int) string, v string) bool {
		for i := range n {
			if i != index && strings.EqualFold(name(i), v) {
				return true
			}
		}
		return false
	}
	st := &c.Streaming
	switch kind {
	case streaming.KindUsenet:
		ns := config.NewsServerConfig{TLS: true, Port: 563, Connections: 10, Enabled: true}
		if index >= 0 {
			ns = st.NewsServers[index]
		}
		old := ns
		ns.Host, ns.Username = str(in.Host, ns.Host), str(in.Username, ns.Username)
		ns.Port, ns.Connections = number(in.Port, ns.Port), number(in.Connections, ns.Connections)
		ns.TLS, ns.Backup, ns.Enabled = flag(in.TLS, ns.TLS), flag(in.Backup, ns.Backup), flag(in.Enabled, ns.Enabled)
		ns.Password = secret(in.Password, ns.Password)
		switch {
		case ns.Host == "" || strings.ContainsAny(ns.Host, "/ "):
			return errors.New("enter the news server's address, without http://")
		case ns.Port < 0 || ns.Port > 65535:
			return errors.New("news server port must be between 1 and 65535")
		case ns.Connections < 1 || ns.Connections > 100:
			return errors.New("news server connections must be between 1 and 100")
		case index >= 0 && !strings.EqualFold(ns.Host, old.Host) && secret(in.Password, "") == "":
			// A saved password must not be sent somewhere else.
			return errors.New("enter the password again for the new address")
		}
		if index < 0 {
			st.NewsServers = append(st.NewsServers, ns)
		} else {
			st.NewsServers[index] = ns
		}
	case streaming.KindIndexer:
		ix := config.IndexerConfig{Enabled: true}
		if index >= 0 {
			ix = st.Indexers[index]
		}
		old := ix
		if in.URL != nil && strings.TrimSpace(*in.URL) != "" {
			u, err := usenet.Endpoint(*in.URL)
			if err != nil {
				return err
			}
			ix.URL = u
		}
		if ix.URL == "" {
			return errors.New("enter the indexer's address")
		}
		ix.Name = str(in.Name, ix.Name)
		if ix.Name == "" {
			ix.Name = strings.TrimPrefix(strings.TrimPrefix(hostOf(ix.URL), "api."), "www.")
		}
		ix.APIKey, ix.Enabled = secret(in.Key, ix.APIKey), flag(in.Enabled, ix.Enabled)
		if index >= 0 && !sameHost(ix.URL, old.URL) && secret(in.Key, "") == "" {
			return errors.New("enter the API key again for the new address")
		}
		if taken(len(st.Indexers), func(i int) string { return st.Indexers[i].Name }, ix.Name) {
			return errors.New("another indexer already has that name")
		}
		if index < 0 {
			st.Indexers = append(st.Indexers, ix)
		} else {
			st.Indexers[index] = ix
		}
	case streaming.KindAddon:
		a := config.AddonConfig{Enabled: true}
		if index >= 0 {
			a = st.Addons[index]
		}
		ad, err := streaming.ParseAddon(str(in.Name, a.Name), secret(in.URL, a.URL))
		if err != nil {
			// The address may hold keys, so it isn't repeated back.
			return errors.New("enter the addon's link, starting with https:// or stremio://")
		}
		a.Name, a.URL, a.Enabled = str(in.Name, a.Name), ad.BaseURL+"/manifest.json", flag(in.Enabled, a.Enabled)
		if a.Name == "" {
			a.Name = ad.Name
		}
		if taken(len(st.Addons), func(i int) string { return st.Addons[i].Name }, a.Name) {
			return errors.New("another addon already has that name")
		}
		if index < 0 {
			st.Addons = append(st.Addons, a)
		} else {
			st.Addons[index] = a
		}
	case streaming.KindLiveTV:
		src := config.LiveTVSource{Enabled: true}
		if index >= 0 {
			src = c.LiveTV.Sources[index]
		}
		old := src
		src.Name, src.Kind = str(in.Name, src.Name), str(in.Type, src.Kind)
		src.URL, src.Username = secret(in.URL, src.URL), str(in.Username, src.Username)
		src.Password, src.EPGURL = secret(in.Password, src.Password), str(in.EPGURL, src.EPGURL)
		src.UserAgent, src.Enabled = str(in.UserAgent, src.UserAgent), flag(in.Enabled, src.Enabled)
		if index >= 0 && src.Kind == "xtream" && old.Password != "" && !sameHost(src.URL, old.URL) && secret(in.Password, "") == "" {
			return errors.New("enter the password again for the new address")
		}
		src, err := cleanSource(src, old)
		if err != nil {
			return err
		}
		if index < 0 {
			c.LiveTV.Sources = append(c.LiveTV.Sources, src)
			c.LiveTV.Enabled = true
		} else {
			c.LiveTV.Sources[index] = src
		}
	default:
		return errors.New("kind must be debrid, usenet, indexer, addon or livetv")
	}
	return nil
}

func (s *Server) handleAddSource(w http.ResponseWriter, r *http.Request) {
	var in sourceInput
	if err := decode(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	before := map[string]bool{}
	for _, ref := range sourceRefs(s.Cfg.Snapshot()) {
		before[ref.id] = true
	}
	add := func(c *config.Config) error {
		if in.Kind == streaming.KindDebrid {
			key := debridKeys(&c.Streaming)[in.Provider]
			if key == nil {
				return errors.New("provider must be torbox, alldebrid or realdebrid")
			}
			if secret(in.Key, "") == "" {
				return errors.New("enter the API key")
			}
			*key = secret(in.Key, "")
			return nil
		}
		return putSource(c, in.Kind, -1, in)
	}
	if in.Test && !s.tryAdd(w, r, &in, add) {
		return
	}
	err := s.changeSources(r, in.Kind, add)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	id := streaming.SourceID(streaming.KindDebrid, in.Provider)
	if in.Kind != streaming.KindDebrid {
		for _, ref := range sourceRefs(s.Cfg.Snapshot()) {
			if ref.kind == in.Kind && !before[ref.id] {
				id = ref.id
			}
		}
	}
	if in.Test {
		s.testSaved(r.Context(), id)
	}
	s.writeSource(w, r, 201, id)
}

func (s *Server) handleEditSource(w http.ResponseWriter, r *http.Request) {
	ref, seen, ok := s.findSource(w, r)
	if !ok {
		return
	}
	var in sourceInput
	if err := decode(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	at := ref.index // where it was when the change was made
	edit := func(c *config.Config) error {
		if ref.kind == streaming.KindDebrid {
			key := debridKeys(&c.Streaming)[ref.name]
			*key = secret(in.Key, *key)
			return nil
		}
		now, err := refIn(*c, seen, ref)
		if err != nil {
			return err
		}
		at = now.index
		return putSource(c, ref.kind, at, in)
	}
	if in.Test {
		next := copySources(s.Cfg.Snapshot())
		if err := edit(&next); err != nil {
			writeErr(w, changeStatus(err, 400), err.Error())
			return
		}
		now := sourceRef{kind: ref.kind, name: ref.name, index: at}
		if !s.passes(w, r, now, next) {
			return
		}
	}
	err := s.changeSources(r, ref.kind, edit)
	if err != nil {
		writeErr(w, changeStatus(err, 400), err.Error())
		return
	}
	id := ref.id
	for _, now := range sourceRefs(s.Cfg.Snapshot()) {
		if now.kind == ref.kind && now.index == at {
			id = now.id
			if ref.kind != streaming.KindDebrid && ref.kind != streaming.KindLiveTV {
				if err := s.Streaming.RenameSource(r.Context(), ref.healthID(), now.healthID()); err != nil {
					writeErr(w, 500, err.Error())
					return
				}
			}
		}
	}
	// A changed login deserves a fresh start.
	if ref.kind != streaming.KindLiveTV && (in.Key != nil || in.Password != nil || in.URL != nil || in.Host != nil) {
		for _, now := range sourceRefs(s.Cfg.Snapshot()) {
			if now.id == id {
				paused := s.Streaming.SourceState(now.healthID(), now.name).Paused
				_ = s.Streaming.ResumeSource(r.Context(), now.healthID(), now.name)
				if paused {
					_ = s.Streaming.PauseSource(r.Context(), now.healthID(), now.name, true)
				}
			}
		}
	}
	if in.Test {
		s.testSaved(r.Context(), id)
	}
	s.writeSource(w, r, 200, id)
}

func (s *Server) handleDeleteSource(w http.ResponseWriter, r *http.Request) {
	ref, seen, ok := s.findSource(w, r)
	if !ok {
		return
	}
	err := s.changeSources(r, ref.kind, func(c *config.Config) error {
		now, err := refIn(*c, seen, ref)
		if err != nil {
			return err
		}
		st := &c.Streaming
		switch ref.kind {
		case streaming.KindDebrid:
			*debridKeys(st)[ref.name] = ""
		case streaming.KindUsenet:
			st.NewsServers = slices.Delete(st.NewsServers, now.index, now.index+1)
		case streaming.KindIndexer:
			st.Indexers = slices.Delete(st.Indexers, now.index, now.index+1)
		case streaming.KindAddon:
			st.Addons = slices.Delete(st.Addons, now.index, now.index+1)
		case streaming.KindLiveTV:
			c.LiveTV.Sources = slices.Delete(c.LiveTV.Sources, now.index, now.index+1)
		}
		return nil
	})
	if err != nil {
		writeErr(w, changeStatus(err, 500), err.Error())
		return
	}
	if ref.kind != streaming.KindLiveTV {
		if err := s.Streaming.ForgetSource(r.Context(), ref.healthID()); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// reorder puts list in the order of ids; every item must be named once.
func reorder[T any](list []T, refs []sourceRef, ids []string) ([]T, error) {
	at := map[string]int{}
	for _, r := range refs {
		at[r.id] = r.index
	}
	if len(ids) != len(list) {
		return nil, errors.New("list every source of that kind once")
	}
	out := make([]T, 0, len(list))
	for _, id := range ids {
		i, ok := at[id]
		if !ok {
			return nil, errors.New("list every source of that kind once")
		}
		delete(at, id)
		out = append(out, list[i])
	}
	return out, nil
}

func (s *Server) handleOrderSources(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind string   `json:"kind"`
		IDs  []string `json:"ids"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	err := s.changeSources(r, req.Kind, func(c *config.Config) (err error) {
		var refs []sourceRef
		for _, ref := range sourceRefs(*c) {
			if ref.kind == req.Kind {
				refs = append(refs, ref)
			}
		}
		st := &c.Streaming
		switch req.Kind {
		case streaming.KindDebrid:
			st.ProviderOrder, err = reorder(providerOrder(st.ProviderOrder), refs, req.IDs)
		case streaming.KindUsenet:
			st.NewsServers, err = reorder(st.NewsServers, refs, req.IDs)
		case streaming.KindIndexer:
			st.Indexers, err = reorder(st.Indexers, refs, req.IDs)
		case streaming.KindAddon:
			st.Addons, err = reorder(st.Addons, refs, req.IDs)
		case streaming.KindLiveTV:
			c.LiveTV.Sources, err = reorder(c.LiveTV.Sources, refs, req.IDs)
		default:
			err = errors.New("kind must be debrid, usenet, indexer, addon or livetv")
		}
		return err
	})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, s.sourceCards(r.Context()))
}

func (s *Server) handleSourceStats(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 {
		days = 30
	}
	days = min(days, 90)
	s.Streaming.FlushUsage()
	rows, err := s.DB.SourceUsageSince(r.Context(), time.Now().UTC().AddDate(0, 0, 1-days).Format("2006-01-02"))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"days": days, "rows": nonNil(rows)})
}
