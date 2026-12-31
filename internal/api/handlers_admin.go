package api

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/direct"
	"github.com/LTAGROUP/wrentv/internal/library"
	"github.com/LTAGROUP/wrentv/internal/netguard"
	"github.com/LTAGROUP/wrentv/internal/safe"
	"github.com/LTAGROUP/wrentv/internal/streaming"
	"github.com/LTAGROUP/wrentv/internal/usenet"
)

func (s *Server) handleIntegrationLibraries(w http.ResponseWriter, r *http.Request) {
	libs, err := s.DB.ListLibraries(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, nonNil(libs))
}

// ---------- status & settings ----------

func (s *Server) handleAdminStatus(w http.ResponseWriter, r *http.Request) {
	type sess struct {
		ID      string   `json:"id"`
		UserID  string   `json:"userId"`
		ItemID  string   `json:"itemId"`
		Engine  string   `json:"engine"`
		Method  string   `json:"method"`
		Reasons []string `json:"reasons"`
		Started int64    `json:"started"`
	}
	sessions := []sess{}
	for _, x := range s.Streams.List() {
		sessions = append(sessions, sess{sessionFor(r, x.ID), x.UserID, x.ItemID, x.Decision.Engine, string(x.Decision.Method), x.Decision.Reasons, x.Started.Unix()})
	}
	writeJSON(w, 200, map[string]any{
		"version":   s.Version,
		"hardware":  s.Streams.HW(),
		"sessions":  sessions,
		"streaming": s.streamingStatus(),
		"metadata":  s.TMDB.Enabled(),
		"ratings":   s.OMDb.Enabled(),
	})
}

// settingsView is the subset of configuration editable from apps. Secrets are
// write-only: they are reported as set/unset, never echoed back.
type settingsView struct {
	ServerName       string                  `json:"serverName"`
	PublicURL        string                  `json:"publicUrl"`
	HWAccel          string                  `json:"hwaccel"`
	TMDBKeySet       bool                    `json:"tmdbKeySet"`
	OMDbKeySet       bool                    `json:"omdbKeySet"`
	Fingerprint      bool                    `json:"markerFingerprinting"`
	Community        bool                    `json:"markerCommunity"`
	Subtitles        subtitlesView           `json:"subtitles"`
	Streaming        streamingView           `json:"streaming"`
	UserDefaults     config.UserLimitsConfig `json:"userDefaults"`
	Webhooks         []config.WebhookConfig  `json:"webhooks"`
	IntegrationKey   string                  `json:"integrationKey"`
	SimklClientID    string                  `json:"simklClientId"`
	SimklSecret      string                  `json:"simklClientSecret"`
	TraktClientID    string                  `json:"traktClientId"`
	TraktSecret      string                  `json:"traktClientSecret"`
	MDBListClientID  string                  `json:"mdblistClientId"`
	BingecatClientID string                  `json:"bingecatClientId"`
	BingecatSecret   string                  `json:"bingecatClientSecret"`
	RemoteAccess     *remoteAccessView       `json:"remoteAccess,omitempty"`
	LiveTV           liveTVView              `json:"liveTv"`
	RestartRequired  bool                    `json:"restartRequired,omitempty"`
	opsSettings
}

type subtitlesView struct {
	OpenSubtitlesKeySet      bool   `json:"openSubtitlesKeySet"`
	OpenSubtitlesUsername    string `json:"openSubtitlesUsername"`
	OpenSubtitlesPasswordSet bool   `json:"openSubtitlesPasswordSet"`
	SubDLKeySet              bool   `json:"subdlKeySet"`
	First                    string `json:"first"` // opensubtitles, subdl or best
}

type subtitlesPatch struct {
	OpenSubtitlesAPIKey   *string `json:"openSubtitlesApiKey"`
	OpenSubtitlesUsername *string `json:"openSubtitlesUsername"`
	OpenSubtitlesPassword *string `json:"openSubtitlesPassword"`
	SubDLAPIKey           *string `json:"subdlApiKey"`
	First                 *string `json:"first"`
}

type streamingView struct {
	Enabled bool `json:"enabled"`
	// Active: enabled with a debrid key and TMDB, so titles can be played.
	Active               bool                   `json:"active"`
	Debrid               []debridView           `json:"debrid"`
	Addons               []config.AddonConfig   `json:"addons"`
	Qualities            []string               `json:"qualities"`
	PerQuality           int                    `json:"perQuality"`
	Usenet               bool                   `json:"usenet"`
	PlayFirst            string                 `json:"playFirst"` // usenet, debrid or best
	MaxSizeGB            map[string]float64     `json:"maxSizeGB"`
	MinSizeGB            map[string]float64     `json:"minSizeGB"`
	Prefetch             bool                   `json:"prefetch"`
	LookupOnOpen         bool                   `json:"lookupOnOpen"`
	DownloadWhilePlaying bool                   `json:"downloadWhilePlaying"`
	CheckAddonLinks      bool                   `json:"checkAddonLinks"`
	LinkTTLMinutes       map[string]int         `json:"linkTTLMinutes"`
	Mode                 string                 `json:"mode"`
	MovieLibrary         string                 `json:"movieLibrary"`
	ShowLibrary          string                 `json:"showLibrary"`
	DownloadQuality      string                 `json:"downloadQuality"`
	Limits               config.StreamingLimits `json:"limits"`
	Indexers             []indexerView          `json:"indexers"`
	NewsServers          []newsServerView       `json:"newsServers"`
	UsenetCacheMB        int                    `json:"usenetCacheMB"`
	UsenetDiskGB         float64                `json:"usenetDiskCacheGB"`
	ExcludeWords         []string               `json:"excludeWords"`
	PreferWords          []string               `json:"preferWords"`
}

// indexerView is a Newznab indexer without its API key.
type indexerView struct {
	config.IndexerConfig
	KeySet  bool   `json:"keySet"`
	KeyHint string `json:"keyHint,omitempty"`
}

// newsServerView is a news server account without its password.
type newsServerView struct {
	config.NewsServerConfig
	PasswordSet bool `json:"passwordSet"`
}

// debridView is one debrid service, in the order they're tried.
type debridView struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	KeySet   bool   `json:"keySet"`
	// KeyHint is the key's last characters, so owners can tell keys apart.
	KeyHint string `json:"keyHint,omitempty"`
}

var debridNames = map[string]string{"torbox": "TorBox", "alldebrid": "AllDebrid", "realdebrid": "Real-Debrid"}

func debridKeys(c *config.StreamingConfig) map[string]*string {
	return map[string]*string{"torbox": &c.TorBoxKey, "alldebrid": &c.AllDebridKey, "realdebrid": &c.RealDebridKey}
}

// providerOrder is the configured order with any missing services appended.
func providerOrder(order []string) []string {
	out := []string{}
	for _, p := range append(slices.Clone(order), "torbox", "alldebrid", "realdebrid") {
		if debridNames[p] != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) settings() settingsView {
	snap := s.Cfg.Snapshot()
	c := &snap
	hooks := make([]config.WebhookConfig, len(c.Webhooks))
	for i, h := range c.Webhooks {
		hooks[i] = config.WebhookConfig{URL: h.URL, Events: h.Events}
		if h.Secret != "" {
			hooks[i].Secret = "••••••"
		}
	}
	st := c.Streaming
	sv := streamingView{Enabled: st.Enabled, Active: s.Streaming.Active(), Addons: nonNil(st.Addons), Qualities: nonNil(st.Qualities),
		PerQuality: max(st.PerQuality, 1), Usenet: st.First() == config.FirstUsenet, PlayFirst: st.First(), MaxSizeGB: st.MaxSizeGB, Prefetch: st.Prefetch, LookupOnOpen: st.LookupOnOpen, DownloadWhilePlaying: st.DownloadWhilePlaying, CheckAddonLinks: st.CheckAddonLinks, LinkTTLMinutes: nonNilMap(st.LinkTTLMinutes), Mode: st.Mode, MovieLibrary: st.MovieLibrary, ShowLibrary: st.ShowLibrary,
		DownloadQuality: st.DownloadQuality, Limits: st.Limits, Debrid: []debridView{},
		UsenetCacheMB: st.UsenetCacheMB, UsenetDiskGB: st.UsenetDiskCacheGB, ExcludeWords: nonNil(st.ExcludeWords),
		MinSizeGB: nonNilMap(st.MinSizeGB), PreferWords: nonNil(st.PreferWords)}
	if sv.MaxSizeGB == nil {
		sv.MaxSizeGB = map[string]float64{}
	}
	keys := debridKeys(&st)
	for _, p := range providerOrder(st.ProviderOrder) {
		k := *keys[p]
		v := debridView{Provider: p, Name: debridNames[p], KeySet: k != ""}
		if len(k) > 8 {
			v.KeyHint = "…" + k[len(k)-4:]
		}
		sv.Debrid = append(sv.Debrid, v)
	}
	sv.Indexers, sv.NewsServers = []indexerView{}, []newsServerView{}
	for _, ix := range st.Indexers {
		v := indexerView{IndexerConfig: ix, KeySet: ix.APIKey != ""}
		if len(ix.APIKey) > 8 {
			v.KeyHint = "…" + ix.APIKey[len(ix.APIKey)-4:]
		}
		sv.Indexers = append(sv.Indexers, v)
	}
	for _, ns := range st.NewsServers {
		sv.NewsServers = append(sv.NewsServers, newsServerView{NewsServerConfig: ns, PasswordSet: ns.Password != ""})
	}
	return settingsView{
		opsSettings: opsSettingsFrom(c),
		ServerName:  c.ServerName, PublicURL: c.PublicURL, HWAccel: c.Transcode.HWAccel, TMDBKeySet: c.Metadata.TMDBAPIKey != "",
		OMDbKeySet: c.Metadata.OMDbAPIKey != "", Fingerprint: c.Markers.Fingerprint, Community: c.Markers.Community, Streaming: sv,
		Subtitles: subtitlesView{OpenSubtitlesKeySet: c.Subtitles.OpenSubtitles.APIKey != "", OpenSubtitlesUsername: c.Subtitles.OpenSubtitles.Username,
			OpenSubtitlesPasswordSet: c.Subtitles.OpenSubtitles.Password != "", SubDLKeySet: c.Subtitles.SubDL.APIKey != "", First: cmp.Or(c.Subtitles.First, config.SubsBest)}, UserDefaults: c.Users,
		Webhooks: hooks, IntegrationKey: c.IntegrationKey, SimklClientID: c.Simkl.ClientID, SimklSecret: maskSecret(c.Simkl.ClientSecret),
		TraktClientID: c.Trakt.ClientID, TraktSecret: maskSecret(c.Trakt.ClientSecret),
		MDBListClientID: c.MDBList.ClientID, BingecatClientID: c.Bingecat.ClientID, BingecatSecret: maskSecret(c.Bingecat.ClientSecret),
		RemoteAccess: s.remoteAccess(), LiveTV: s.liveTVView(),
	}
}

func (s *Server) streamingStatus() map[string]any {
	names := []string{}
	for _, p := range s.Streaming.Providers() {
		names = append(names, p.Name())
	}
	return map[string]any{"active": s.Streaming.Active(), "providers": names, "activeStreams": s.Streaming.ActiveStreams()}
}

func (s *Server) remoteAccess() *remoteAccessView {
	if s.Direct == nil {
		return nil
	}
	rc := s.Cfg.Snapshot().RemoteAccess
	return &remoteAccessView{Enabled: rc.Enabled, UPnP: rc.UPnP, PublicPort: rc.PublicPort, Status: s.Direct.Status()}
}

type remoteAccessView struct {
	Enabled    bool          `json:"enabled"`
	UPnP       bool          `json:"upnp"`
	PublicPort int           `json:"publicPort"`
	Status     direct.Status `json:"status"`
}

// settingsFor leaves out the integration key for API keys: it would go on
// working after they're revoked.
func (s *Server) settingsFor(r *http.Request) settingsView {
	v := s.settings()
	if byKey(r) {
		v.IntegrationKey = ""
	}
	return v
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.settingsFor(r))
}

type streamingPatch struct {
	Enabled              *bool                   `json:"enabled"`
	TorBoxKey            *string                 `json:"torboxKey"`
	AllDebridKey         *string                 `json:"alldebridKey"`
	RealDebridKey        *string                 `json:"realdebridKey"`
	ProviderOrder        *[]string               `json:"providerOrder"`
	Addons               *[]config.AddonConfig   `json:"addons"`
	Qualities            *[]string               `json:"qualities"`
	PerQuality           *int                    `json:"perQuality"`
	Usenet               *bool                   `json:"usenet"`
	PlayFirst            *string                 `json:"playFirst"`
	MaxSizeGB            *map[string]float64     `json:"maxSizeGB"`
	MinSizeGB            *map[string]float64     `json:"minSizeGB"`
	Prefetch             *bool                   `json:"prefetch"`
	LookupOnOpen         *bool                   `json:"lookupOnOpen"`
	DownloadWhilePlaying *bool                   `json:"downloadWhilePlaying"`
	CheckAddonLinks      *bool                   `json:"checkAddonLinks"`
	LinkTTLMinutes       *map[string]int         `json:"linkTTLMinutes"`
	Mode                 *string                 `json:"mode"`
	MovieLibrary         *string                 `json:"movieLibrary"`
	ShowLibrary          *string                 `json:"showLibrary"`
	DownloadQuality      *string                 `json:"downloadQuality"`
	Limits               *config.StreamingLimits `json:"limits"`
	Indexers             *[]indexerPatch         `json:"indexers"`
	NewsServers          *[]newsServerPatch      `json:"newsServers"`
	UsenetCacheMB        *int                    `json:"usenetCacheMB"`
	UsenetDiskGB         *float64                `json:"usenetDiskCacheGB"`
	ExcludeWords         *[]string               `json:"excludeWords"`
	PreferWords          *[]string               `json:"preferWords"`
}

// indexerPatch and newsServerPatch leave the saved key or password alone
// when it's sent empty.
type indexerPatch struct {
	config.IndexerConfig
	APIKey string `json:"apiKey"`
}

type newsServerPatch struct {
	config.NewsServerConfig
	Password string `json:"password"`
}

// usenetFromPatch turns the settings page's indexers and servers into
// config, keeping saved secrets that weren't retyped.
func usenetFromPatch(c *config.StreamingConfig, ixs *[]indexerPatch, nss *[]newsServerPatch) ([]config.IndexerConfig, []config.NewsServerConfig, error) {
	indexers, servers := c.Indexers, c.NewsServers
	if ixs != nil {
		indexers = nil
		for _, p := range *ixs {
			ix := p.IndexerConfig
			u, err := usenet.Endpoint(ix.URL)
			if err != nil {
				return nil, nil, err
			}
			ix.URL, ix.Name, ix.APIKey = u, strings.TrimSpace(ix.Name), strings.TrimSpace(p.APIKey)
			if ix.Name == "" {
				if pu, err := url.Parse(u); err == nil {
					ix.Name = strings.TrimPrefix(strings.TrimPrefix(pu.Hostname(), "api."), "www.")
				}
			}
			if ix.APIKey == "" {
				// Keep the saved key for the same address, else the same site
				// (an edited address). It must not be sent anywhere else.
				for _, same := range []func(config.IndexerConfig) bool{
					func(old config.IndexerConfig) bool { return old.URL == ix.URL },
					func(old config.IndexerConfig) bool { return (usenet.Indexer{URL: old.URL}).Owns(ix.URL) },
				} {
					for _, old := range c.Indexers {
						if ix.APIKey == "" && old.APIKey != "" && same(old) {
							ix.APIKey = old.APIKey
						}
					}
				}
			}
			if ix.APIKey == "" && slices.ContainsFunc(c.Indexers, func(old config.IndexerConfig) bool {
				return old.APIKey != "" && strings.EqualFold(old.Name, ix.Name)
			}) {
				return nil, nil, fmt.Errorf("enter the API key for %s again: its address changed", ix.Name)
			}
			indexers = append(indexers, ix)
		}
	}
	if nss != nil {
		servers = nil
		for _, p := range *nss {
			ns := p.NewsServerConfig
			ns.Host, ns.Username, ns.Password = strings.TrimSpace(ns.Host), strings.TrimSpace(ns.Username), p.Password
			if ns.Host == "" {
				return nil, nil, fmt.Errorf("enter the news server's address")
			}
			if ns.Port < 0 || ns.Port > 65535 {
				return nil, nil, fmt.Errorf("news server port must be between 1 and 65535")
			}
			if ns.Connections < 1 || ns.Connections > 100 {
				return nil, nil, fmt.Errorf("news server connections must be between 1 and 100")
			}
			if ns.Password == "" {
				for _, old := range c.NewsServers {
					if old.Host == ns.Host && old.Username == ns.Username {
						ns.Password = old.Password
					}
				}
			}
			servers = append(servers, ns)
		}
	}
	return indexers, servers, nil
}

// hwaccels are the values hardware acceleration can be set to.
var hwaccels = []string{"", "auto", "none", "software", "videotoolbox", "nvenc", "qsv", "vaapi", "amf"}

// applyStreaming validates a streaming patch and applies it to c.
func (s *Server) applyStreaming(r *http.Request, c *config.StreamingConfig, p *streamingPatch) error {
	if p.Enabled != nil {
		c.Enabled = *p.Enabled
	}
	for name, v := range map[string]*string{"torbox": p.TorBoxKey, "alldebrid": p.AllDebridKey, "realdebrid": p.RealDebridKey} {
		if v != nil {
			*debridKeys(c)[name] = strings.TrimSpace(*v)
		}
	}
	if p.ProviderOrder != nil {
		c.ProviderOrder = providerOrder(*p.ProviderOrder)
	}
	if p.Addons != nil {
		var addons []config.AddonConfig
		for _, a := range *p.Addons {
			ad, err := streaming.ParseAddon(a.Name, a.URL)
			if err != nil {
				return err
			}
			name := strings.TrimSpace(a.Name)
			if name == "" {
				name = ad.Name
			}
			addons = append(addons, config.AddonConfig{Name: name, URL: ad.BaseURL + "/manifest.json", Enabled: a.Enabled})
		}
		c.Addons = addons
	}
	if p.Qualities != nil {
		var qs []string
		for _, q := range *p.Qualities {
			if (q == "2160p" || q == "1080p" || q == "720p") && !slices.Contains(qs, q) {
				qs = append(qs, q)
			}
		}
		if len(qs) == 0 {
			return fmt.Errorf("pick at least one quality")
		}
		c.Qualities = qs
	}
	if p.MaxSizeGB != nil {
		for q, v := range *p.MaxSizeGB {
			if v < 0 {
				return fmt.Errorf("size limits can't be negative")
			}
			if c.MaxSizeGB == nil {
				c.MaxSizeGB = map[string]float64{}
			}
			c.MaxSizeGB[q] = v
		}
	}
	if p.MinSizeGB != nil {
		for q, v := range *p.MinSizeGB {
			if v < 0 {
				return fmt.Errorf("size limits can't be negative")
			}
			if m := c.MaxSizeGB[q]; m > 0 && v > m {
				return fmt.Errorf("the %s minimum size is above its maximum", q)
			}
			if c.MinSizeGB == nil {
				c.MinSizeGB = map[string]float64{}
			}
			c.MinSizeGB[q] = v
		}
	}
	if p.PerQuality != nil {
		if *p.PerQuality < 1 || *p.PerQuality > 5 {
			return fmt.Errorf("keep between 1 and 5 streams per quality")
		}
		c.PerQuality = *p.PerQuality
	}
	if p.Usenet != nil {
		c.Usenet, c.PlayFirst = *p.Usenet, ""
	}
	if p.PlayFirst != nil {
		switch *p.PlayFirst {
		case config.FirstUsenet, config.FirstDebrid, config.FirstBest:
			c.PlayFirst, c.Usenet = *p.PlayFirst, *p.PlayFirst == config.FirstUsenet
		default:
			return fmt.Errorf("play first is %s, %s or %s", config.FirstUsenet, config.FirstDebrid, config.FirstBest)
		}
	}
	if p.Indexers != nil || p.NewsServers != nil {
		ixs, nss, err := usenetFromPatch(c, p.Indexers, p.NewsServers)
		if err != nil {
			return err
		}
		c.Indexers, c.NewsServers = ixs, nss
	}
	if p.UsenetCacheMB != nil {
		if *p.UsenetCacheMB < 0 || *p.UsenetCacheMB > 16384 {
			return fmt.Errorf("keep the article memory cache between 0 and 16384 MB")
		}
		c.UsenetCacheMB = *p.UsenetCacheMB
	}
	if p.UsenetDiskGB != nil {
		if *p.UsenetDiskGB < 0 {
			return fmt.Errorf("the article disk cache can't be negative")
		}
		c.UsenetDiskCacheGB = *p.UsenetDiskGB
	}
	if p.ExcludeWords != nil {
		var ws []string
		for _, w := range *p.ExcludeWords {
			if w = strings.TrimSpace(w); w != "" {
				if _, err := streaming.ExcludeMatcher([]string{w}); err != nil {
					return fmt.Errorf("exclude %w", err)
				}
				ws = append(ws, w)
			}
		}
		c.ExcludeWords = ws
	}
	if p.PreferWords != nil {
		var ws []string
		for _, w := range *p.PreferWords {
			if w = strings.TrimSpace(w); w != "" {
				if _, err := streaming.PreferMatcher([]string{w}); err != nil {
					return fmt.Errorf("prefer %w", err)
				}
				ws = append(ws, w)
			}
		}
		c.PreferWords = ws
	}
	if p.Prefetch != nil {
		c.Prefetch = *p.Prefetch
	}
	if p.LookupOnOpen != nil {
		c.LookupOnOpen = *p.LookupOnOpen
	}
	if p.DownloadWhilePlaying != nil {
		c.DownloadWhilePlaying = *p.DownloadWhilePlaying
	}
	if p.CheckAddonLinks != nil {
		c.CheckAddonLinks = *p.CheckAddonLinks
	}
	if p.LinkTTLMinutes != nil {
		ttl := map[string]int{}
		for k, v := range *p.LinkTTLMinutes {
			if v < 0 || v > 7*24*60 {
				return fmt.Errorf("a link lifetime must be between 0 and a week")
			}
			if v > 0 {
				ttl[k] = v
			}
		}
		c.LinkTTLMinutes = ttl
	}
	if p.Mode != nil {
		if *p.Mode != "stream" && *p.Mode != "download" {
			return fmt.Errorf("mode must be stream or download")
		}
		c.Mode = *p.Mode
	}
	for _, lib := range []struct {
		v   *string
		dst *string
		typ string
	}{{p.MovieLibrary, &c.MovieLibrary, "movies"}, {p.ShowLibrary, &c.ShowLibrary, "shows"}} {
		if lib.v == nil {
			continue
		}
		if *lib.v != "" {
			l, err := s.DB.GetLibrary(r.Context(), *lib.v)
			if err != nil || l.Source != "files" || l.Type != lib.typ || len(l.Paths) == 0 {
				return fmt.Errorf("downloads need a %s library with a folder", lib.typ)
			}
		}
		*lib.dst = *lib.v
	}
	if p.DownloadQuality != nil {
		c.DownloadQuality = *p.DownloadQuality
	}
	if p.Limits != nil {
		l := *p.Limits
		if l.MaxStreams < 0 || l.MaxDownloads < 0 || l.PrefetchWorkers < 0 || l.BandwidthMbps < 0 || l.PerStreamMbps < 0 ||
			l.DownloadMbps < 0 || l.DownloadQuotaGB < 0 || l.MinFreeGB < 0 {
			return fmt.Errorf("limits can't be negative")
		}
		c.Limits = l
	}
	if c.Mode == "download" && (c.MovieLibrary == "" || c.ShowLibrary == "") {
		return fmt.Errorf("download mode needs a movie library and a show library")
	}
	return nil
}

func (s *Server) handlePatchSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ServerName     *string                  `json:"serverName"`
		PublicURL      *string                  `json:"publicUrl"`
		HWAccel        *string                  `json:"hwaccel"`
		TMDBAPIKey     *string                  `json:"tmdbApiKey"`
		OMDbAPIKey     *string                  `json:"omdbApiKey"`
		Fingerprint    *bool                    `json:"markerFingerprinting"`
		Community      *bool                    `json:"markerCommunity"`
		Subtitles      *subtitlesPatch          `json:"subtitles"`
		Streaming      *streamingPatch          `json:"streaming"`
		LiveTV         *liveTVPatch             `json:"liveTv"`
		UserDefaults   *config.UserLimitsConfig `json:"userDefaults"`
		Webhooks       *[]config.WebhookConfig  `json:"webhooks"`
		SimklID        *string                  `json:"simklClientId"`
		SimklSecret    *string                  `json:"simklClientSecret"`
		TraktID        *string                  `json:"traktClientId"`
		TraktSecret    *string                  `json:"traktClientSecret"`
		MDBListID      *string                  `json:"mdblistClientId"`
		BingecatID     *string                  `json:"bingecatClientId"`
		BingecatSecret *string                  `json:"bingecatClientSecret"`
		RemoteAccess   *struct {
			Enabled    *bool `json:"enabled"`
			UPnP       *bool `json:"upnp"`
			PublicPort *int  `json:"publicPort"`
		} `json:"remoteAccess"`
		opsPatch
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// Fewer copies, or another folder, would be a way around keys not being
	// allowed near the backups.
	if byKey(r) && req.Backup != nil {
		writeErr(w, http.StatusForbidden, "API keys can't change how backups are kept")
		return
	}
	// The patch is made on a copy and takes effect all at once, or (when
	// something in it is invalid) not at all.
	var restart, kickMarkers, liveRefetch, liveRegroup, adultChanged bool
	err := s.Cfg.Update(func(c *config.Config) error {
		if req.ServerName != nil && strings.TrimSpace(*req.ServerName) != "" {
			c.ServerName = strings.TrimSpace(*req.ServerName)
		}
		if req.PublicURL != nil {
			c.PublicURL = strings.TrimSpace(*req.PublicURL)
		}
		// Only a real change needs a restart: the settings page sends some
		// values back with every save.
		if req.HWAccel != nil && *req.HWAccel != c.Transcode.HWAccel {
			if !slices.Contains(hwaccels, *req.HWAccel) {
				return &fieldError{"hwaccel", "Unknown hardware acceleration."}
			}
			c.Transcode.HWAccel = *req.HWAccel
			restart = true
		}
		if req.TMDBAPIKey != nil && strings.TrimSpace(*req.TMDBAPIKey) != c.Metadata.TMDBAPIKey {
			c.Metadata.TMDBAPIKey = strings.TrimSpace(*req.TMDBAPIKey)
			restart = true
		}
		memory, language, adult := c.Storage.MemoryMB, c.Metadata.Language, c.Metadata.AllowAdult
		if err := req.opsPatch.apply(c); err != nil {
			return err
		}
		adultChanged = c.Metadata.AllowAdult != adult
		// Both are read once, at startup.
		if c.Storage.MemoryMB != memory || c.Metadata.Language != language {
			restart = true
		}
		if req.OMDbAPIKey != nil {
			c.Metadata.OMDbAPIKey = strings.TrimSpace(*req.OMDbAPIKey) // read per request: no restart
		}
		if req.Fingerprint != nil {
			c.Markers.Fingerprint = *req.Fingerprint
			kickMarkers = c.Markers.Fingerprint
		}
		if req.Community != nil {
			c.Markers.Community = *req.Community
		}
		if p := req.Subtitles; p != nil {
			oc := &c.Subtitles.OpenSubtitles
			for _, f := range []struct {
				from *string
				to   *string
			}{{p.OpenSubtitlesAPIKey, &oc.APIKey}, {p.OpenSubtitlesUsername, &oc.Username}, {p.SubDLAPIKey, &c.Subtitles.SubDL.APIKey}} {
				if f.from != nil {
					*f.to = strings.TrimSpace(*f.from)
				}
			}
			if p.OpenSubtitlesPassword != nil {
				oc.Password = *p.OpenSubtitlesPassword
			}
			if p.First != nil {
				switch *p.First {
				case config.SubsBest:
					c.Subtitles.First = ""
				case config.SubsOpenSubtitles, config.SubsSubDL:
					c.Subtitles.First = *p.First
				default:
					return &fieldError{"subtitles.first", "That isn't a subtitle site."}
				}
			}
		}
		if req.Streaming != nil {
			if err := s.applyStreaming(r, &c.Streaming, req.Streaming); err != nil {
				return &fieldError{"streaming", err.Error()}
			}
		}
		if req.LiveTV != nil {
			var err error
			if liveRefetch, liveRegroup, err = applyLiveTV(&c.LiveTV, req.LiveTV); err != nil {
				return &fieldError{"liveTv", err.Error()}
			}
		}
		if u := req.UserDefaults; u != nil {
			if u.MaxStreams < 0 || u.MaxDownloads < 0 {
				return &fieldError{"userDefaults", "limits can't be negative"}
			}
			c.Users = *u
		}
		if req.Webhooks != nil {
			// Keep existing secrets when the client sends the masked placeholder.
			old := map[string]string{}
			for _, h := range c.Webhooks {
				old[h.URL] = h.Secret
			}
			hooks := *req.Webhooks
			for _, h := range hooks {
				if _, saved := old[h.URL]; saved {
					continue
				}
				if _, err := netguard.CheckURL(h.URL); err != nil {
					return &fieldError{"webhooks", err.Error()}
				}
			}
			for i := range hooks {
				if hooks[i].Secret == "••••••" {
					hooks[i].Secret = old[hooks[i].URL]
				}
			}
			c.Webhooks = hooks
		}
		if req.SimklID != nil {
			id := strings.TrimSpace(*req.SimklID)
			if id != c.Simkl.ClientID {
				c.Simkl.ClientSecret = "" // it belonged to the other app
			}
			c.Simkl.ClientID = id
		}
		if req.SimklSecret != nil && *req.SimklSecret != maskedPassword {
			c.Simkl.ClientSecret = strings.TrimSpace(*req.SimklSecret)
		}
		if req.TraktID != nil {
			c.Trakt.ClientID = strings.TrimSpace(*req.TraktID)
		}
		if req.TraktSecret != nil && *req.TraktSecret != maskedPassword {
			c.Trakt.ClientSecret = strings.TrimSpace(*req.TraktSecret)
		}
		if req.MDBListID != nil {
			c.MDBList.ClientID = strings.TrimSpace(*req.MDBListID)
		}
		if req.BingecatID != nil {
			id := strings.TrimSpace(*req.BingecatID)
			if id != c.Bingecat.ClientID {
				c.Bingecat.ClientSecret = "" // it belonged to the other app
			}
			c.Bingecat.ClientID = id
		}
		if req.BingecatSecret != nil && *req.BingecatSecret != maskedPassword {
			c.Bingecat.ClientSecret = strings.TrimSpace(*req.BingecatSecret)
		}
		if ra := req.RemoteAccess; ra != nil {
			if ra.Enabled != nil {
				c.RemoteAccess.Enabled = *ra.Enabled
			}
			if ra.UPnP != nil {
				c.RemoteAccess.UPnP = *ra.UPnP
			}
			if ra.PublicPort != nil {
				if *ra.PublicPort < 0 || *ra.PublicPort > 65535 {
					return &fieldError{"remoteAccess.publicPort", "public port must be between 1 and 65535 (0 for automatic)"}
				}
				c.RemoteAccess.PublicPort = *ra.PublicPort
			}
		}
		return nil
	})
	if err != nil {
		writeSettingsErr(w, err)
		return
	}
	if kickMarkers && s.Markers != nil {
		s.Markers.Kick()
	}
	if req.Streaming != nil && s.Streaming.Active() {
		_, _ = s.Streaming.Libraries(r.Context())
	}
	if req.RemoteAccess != nil && s.Direct != nil {
		s.Direct.Refresh()
	}
	if liveRefetch {
		s.LiveTV.Refresh(true)
	} else if (liveRegroup || adultChanged) && s.LiveTV != nil {
		s.LiveTV.Regroup()
	}
	if adultChanged && s.Hub != nil {
		// Open apps reload what they're showing.
		libs, _ := s.DB.ListLibraries(r.Context())
		for _, l := range libs {
			s.Hub.Publish(library.Event{Type: "library.updated", LibraryID: l.ID})
		}
	}
	v := s.settingsFor(r)
	v.RestartRequired = restart
	safe.Go("account heartbeat", s.heartbeat)
	writeJSON(w, 200, v)
}

// ---------- background ----------

// heartbeat publishes this server's addresses and libraries to Wren TV accounts.
func (s *Server) heartbeat() {
	if s.Supa == nil || !s.Supa.Claimed() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	libs, _ := s.DB.ListLibraries(ctx)
	if libs == nil {
		libs = []*db.Library{}
	}
	remote := ""
	if s.Direct != nil {
		remote = s.Direct.Status().RemoteURL
	}
	if err := s.Supa.Heartbeat(ctx, s.advertisedLocalURLs(), remote, s.Version, libs); err != nil {
		slog.Warn("heartbeat failed", "err", err)
	}
}

// HeartbeatNow publishes immediately (e.g. when the server's addresses change).
func (s *Server) HeartbeatNow() { s.heartbeat() }

// RunHeartbeat keeps the account service informed while the server runs.
func (s *Server) RunHeartbeat(ctx context.Context) {
	s.heartbeat()
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.heartbeat()
		}
	}
}

// maskSecret hides a saved secret from the settings page.
func maskSecret(s string) string {
	if s == "" {
		return ""
	}
	return maskedPassword
}
