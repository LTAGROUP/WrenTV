package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/logbuf"
)

func queryInt64(r *http.Request, key string) int64 {
	n, _ := strconv.ParseInt(r.URL.Query().Get(key), 10, 64)
	return n
}

func problemStatus(s string) bool { return s == "open" || s == "resolved" || s == "muted" }

func (s *Server) handleProblems(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status != "" && !problemStatus(status) {
		writeErr(w, 400, "status must be open, resolved or muted")
		return
	}
	problems, err := s.DB.Problems(r.Context(), status)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	open, err := s.DB.OpenProblemCount(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"problems": problems, "open": open})
}

func (s *Server) problemOr404(w http.ResponseWriter, r *http.Request) *db.Problem {
	p, err := s.DB.ProblemByID(r.Context(), chi.URLParam(r, "id"))
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeErr(w, 404, "no such problem")
	case err != nil:
		writeErr(w, 500, err.Error())
	default:
		return p
	}
	return nil
}

func (s *Server) handleProblem(w http.ResponseWriter, r *http.Request) {
	p := s.problemOr404(w, r)
	if p == nil {
		return
	}
	events, err := s.DB.Events(r.Context(), db.EventQuery{Kind: p.Kind, Key: p.Key, Limit: 100})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// An empty key doesn't filter, so other keys of the kind are dropped here.
	events = slices.DeleteFunc(events, func(e db.ServerEvent) bool { return e.Key != p.Key })
	writeJSON(w, 200, map[string]any{"problem": p, "events": events})
}

func (s *Server) handleUpdateProblem(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	if err := decode(r, &req); err != nil || !problemStatus(req.Status) {
		writeErr(w, 400, "status must be open, resolved or muted")
		return
	}
	if s.problemOr404(w, r) == nil {
		return
	}
	if err := s.DB.SetProblemStatus(r.Context(), chi.URLParam(r, "id"), req.Status); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if p := s.problemOr404(w, r); p != nil {
		writeJSON(w, 200, p)
	}
}

func (s *Server) handleServerEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	events, err := s.DB.Events(r.Context(), db.EventQuery{Area: q.Get("area"), Kind: q.Get("kind"), Level: q.Get("level"),
		SessionID: q.Get("sessionId"), ItemID: q.Get("itemId"), Since: queryInt64(r, "since"), Before: queryInt64(r, "before"), Limit: queryInt(r, "limit", 200)})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	for i := range events {
		events[i].SessionID = sessionFor(r, events[i].SessionID)
	}
	writeJSON(w, 200, map[string]any{"events": events})
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	entries, err := s.DB.Audit(r.Context(), r.URL.Query().Get("q"), queryInt64(r, "before"), queryInt(r, "limit", 100))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"entries": entries})
}

// ---------- logs ----------

func logQuery(r *http.Request, limit int) logbuf.Query {
	q := r.URL.Query()
	return logbuf.Query{Level: q.Get("level"), Search: q.Get("q"), Before: queryInt64(r, "before"), Limit: queryInt(r, "limit", limit)}
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	entries, debug := []logbuf.Entry{}, false
	if b := s.Console.Logs; b != nil {
		entries, debug = b.Entries(logQuery(r, 200)), b.Debug()
	}
	writeJSON(w, 200, map[string]any{"entries": entries, "debug": debug})
}

func (s *Server) handleLogDownload(w http.ResponseWriter, r *http.Request) {
	var entries []logbuf.Entry
	if b := s.Console.Logs; b != nil {
		entries = b.Entries(logQuery(r, logbuf.Size))
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="wrentv-log.txt"`)
	_, _ = io.WriteString(w, logbuf.Text(entries))
}

func (s *Server) handleLogLevel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Debug bool `json:"debug"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if s.Console.Logs == nil {
		writeErr(w, 409, "the log isn't kept on this server")
		return
	}
	s.Console.Logs.SetDebug(req.Debug)
	writeJSON(w, 200, map[string]bool{"debug": s.Console.Logs.Debug()})
}

// ---------- support download ----------

var (
	scrubURL     = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^\s"'<>]+`)
	scrubEmail   = regexp.MustCompile(`[^\s"'<>=(),;:]+@[^\s"'<>(),;:]+\.[A-Za-z]{2,}`)
	scrubRelease = regexp.MustCompile(`[^\s"']*(?:[._](?:19|20)\d\d[._]|[._ -][Ss]\d{1,2}[Ee]\d{1,3})[^\s"']*`)
	// A path runs to the end of its quotes or line: folder names have spaces.
	scrubPath = regexp.MustCompile(`(?:[A-Za-z]:\\|/)[^/\\\n"':]+(?:[/\\][^\n"':]*)?`)
	scrubIP   = regexp.MustCompile(`[0-9A-Fa-f]{0,4}(?:[:.][0-9A-Fa-f]{0,4}){2,8}`)
	scrubHost = regexp.MustCompile(`\b(?:[A-Za-z0-9-]+\.)+(?:com|net|org|io|me|tv|info|co|uk|de|fr|nl|app|dev|xyz|cc|to|in|us|eu|ca|au|local|lan|home|arpa)\b`)
	word      = regexp.MustCompile(`[\p{L}\p{N}]+`)
)

// scrubber takes what identifies people and what they watch out of text.
type scrubber struct {
	titles, users, addresses bool // true: keep
	names                    map[string]string
}

const longestName = 10 // words

func phrase(s string) string { return strings.ToLower(strings.Join(word.FindAllString(s, -1), " ")) }

func (x *scrubber) learn(names []string, mark string) {
	for _, n := range names {
		if p := phrase(n); len(p) > 1 {
			x.names[p] = mark
		}
	}
}

// hideNames replaces whole words that are a known title or account name.
func (x *scrubber) hideNames(s string) string {
	spans := word.FindAllStringIndex(s, -1)
	var out strings.Builder
	done := 0
	for i := 0; i < len(spans); i++ {
		p, mark, end := "", "", 0
		for j := i; j < len(spans) && j < i+longestName; j++ {
			if j > i {
				p += " "
			}
			p += strings.ToLower(s[spans[j][0]:spans[j][1]])
			if m := x.names[p]; m != "" {
				mark, end = m, j
			}
		}
		if mark == "" {
			continue
		}
		out.WriteString(s[done:spans[i][0]])
		out.WriteString(mark)
		done, i = spans[end][1], end
	}
	out.WriteString(s[done:])
	return out.String()
}

func (x *scrubber) text(s string) string {
	s = logbuf.Redact(s)
	if !x.addresses {
		s = scrubURL.ReplaceAllString(s, "${1}[address]")
		s = scrubEmail.ReplaceAllString(s, "[email]")
	}
	if !x.titles {
		s = scrubRelease.ReplaceAllString(s, "[release]")
		// Addresses kept by request must not be mistaken for paths.
		parts := strings.Split(s, "://")
		for i := range parts {
			if i == 0 {
				parts[i] = scrubPath.ReplaceAllString(parts[i], "[path]")
			}
		}
		s = strings.Join(parts, "://")
	}
	if !x.addresses {
		s = scrubIP.ReplaceAllStringFunc(s, func(m string) string {
			if _, err := netip.ParseAddr(m); err == nil {
				return "[ip]"
			}
			if _, err := netip.ParseAddrPort(m); err == nil {
				return "[ip]"
			}
			return m
		})
		s = scrubHost.ReplaceAllString(s, "[host]")
	}
	return x.hideNames(s)
}

// Log values that hold one of the three, by their name.
var (
	titleAttrs   = regexp.MustCompile(`(?i)^(.*\.)?(title|release|name|path|file|dir|folder|library|show|movie|episode|query|q|subtitle|data|detail|reasons?_title)$`)
	userAttrs    = regexp.MustCompile(`(?i)^(.*\.)?(user|username|email|viewer|from|to)$`)
	addressAttrs = regexp.MustCompile(`(?i)^(.*\.)?(ip|addr|address|client|url|host|server|listen|remote|domain|device)$`)
)

func (x *scrubber) attrs(in map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		switch {
		case !x.titles && titleAttrs.MatchString(k), !x.users && userAttrs.MatchString(k), !x.addresses && addressAttrs.MatchString(k):
		default:
			out[k] = x.text(v)
		}
	}
	return out
}

func (s *Server) scrubber(ctx context.Context, include string) (*scrubber, error) {
	x := &scrubber{names: map[string]string{}}
	for _, part := range strings.Split(include, ",") {
		switch strings.TrimSpace(part) {
		case "titles":
			x.titles = true
		case "users":
			x.users = true
		case "addresses":
			x.addresses = true
		}
	}
	if !x.titles {
		titles, err := s.DB.PlayedTitles(ctx)
		if err != nil {
			return nil, err
		}
		libs, err := s.DB.ListLibraries(ctx)
		if err != nil {
			return nil, err
		}
		for _, l := range libs {
			titles = append(titles, l.Name)
		}
		x.learn(titles, "[title]")
		// Plain words the server itself uses would be lost with them.
		for _, plain := range []string{"server", "database", "backup", "disk", "library", "stream", "source", "error", "failed", "started", "movies", "shows"} {
			delete(x.names, plain)
		}
	}
	if !x.users {
		users, err := s.DB.AccountNames(ctx)
		if err != nil {
			return nil, err
		}
		x.learn(users, "[user]")
	}
	return x, nil
}

// settingsSummary says how the server is set up without any of its values.
func (s *Server) settingsSummary(ctx context.Context) map[string]any {
	c := s.Cfg.Snapshot()
	st := c.Streaming
	libs, _ := s.DB.ListLibraries(ctx)
	users, _ := s.DB.CountUsers(ctx)
	return map[string]any{
		"libraries": len(libs), "users": users,
		"hwaccel": c.Transcode.HWAccel, "maxTranscodes": c.Transcode.MaxTranscodes,
		"tmdbKeySet": c.Metadata.TMDBAPIKey != "", "publicUrlSet": c.PublicURL != "",
		"remoteAccess": c.RemoteAccess.Enabled, "upnp": c.RemoteAccess.UPnP,
		"streaming": st.Enabled, "playFirst": st.First(), "indexers": len(st.Indexers), "newsServers": len(st.NewsServers), "addons": len(st.Addons),
		"torboxKeySet": st.TorBoxKey != "", "alldebridKeySet": st.AllDebridKey != "", "realdebridKeySet": st.RealDebridKey != "",
		"liveTv": c.LiveTV.Enabled, "liveTvSources": len(c.LiveTV.Sources), "webhooks": len(c.Webhooks), "integrations": len(c.Arr),
		"storage": c.Storage, "backupEnabled": c.Backup.Enabled, "backupKeep": c.Backup.Keep, "maintenance": c.Maintenance,
	}
}

// handleSupport is one zip to attach to a bug report. Titles, names and
// addresses are left out unless asked for with ?include=.
func (s *Server) handleSupport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	x, err := s.scrubber(ctx, r.URL.Query().Get("include"))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	problems, err := s.DB.Problems(ctx, "")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	for i := range problems {
		p := &problems[i]
		p.Message, p.Fix, p.Key = x.text(p.Message), x.text(p.Fix), x.text(p.Key)
		detail := map[string]string{}
		for k, v := range p.Detail {
			b, _ := json.Marshal(v)
			detail[k] = strings.Trim(string(b), `"`)
		}
		p.Detail = map[string]any{}
		for k, v := range x.attrs(detail) {
			p.Detail[k] = v
		}
	}
	report := s.healthReport(ctx, false)
	checks := slices.Clone(report.Checks)
	for i := range checks {
		checks[i].Label, checks[i].Detail = x.text(checks[i].Label), x.text(checks[i].Detail)
	}
	report.Checks = checks
	info := map[string]any{"version": s.Version, "os": runtime.GOOS, "arch": runtime.GOARCH, "cpus": runtime.NumCPU(),
		"go": runtime.Version(), "madeAt": time.Now().UTC().Format(time.RFC3339)}
	if s.Streams != nil {
		info["encoder"] = s.Streams.HW()
	}
	var logs []logbuf.Entry
	if b := s.Console.Logs; b != nil {
		logs = b.Entries(logbuf.Query{Limit: logbuf.Size})
	}
	for i := range logs {
		logs[i].Message, logs[i].Attrs = x.text(logs[i].Message), x.attrs(logs[i].Attrs)
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	write := func(name string, v any) {
		f, err := z.Create(name)
		if err != nil {
			return
		}
		if text, ok := v.(string); ok {
			_, _ = io.WriteString(f, text)
			return
		}
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		_ = enc.Encode(v)
	}
	write("server.json", info)
	write("settings.json", s.settingsSummary(ctx))
	write("health.json", report)
	write("problems.json", problems)
	write("log.txt", logbuf.Text(logs))
	if err := z.Close(); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="wrentv-support.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

// ---------- audit ----------

var (
	auditThings = map[string]string{
		"users": "user", "libraries": "library", "collections": "collection", "hubs": "hub", "hub-categories": "hub category",
		"backups": "backup", "apikeys": "API key", "notifications": "notification channel", "integrations": "integration",
		"problems": "problem", "items": "item", "downloads": "download", "streams": "stream", "devices": "device",
	}
	// Last words of a route that say what was done.
	auditVerbs = map[string]string{
		"scan": "Scanned", "sync": "Synced", "run": "Ran", "restore": "Restored", "undo": "Undid", "retry": "Retried",
		"signout": "Signed out", "match": "Rematched", "order": "Reordered", "refresh": "Refreshed", "auto": "Generated",
		"upload": "Uploaded", "add": "Added a title to", "restart": "Restarted", "server-download": "Downloaded to the server",
		"signout-everywhere": "Signed out", "level": "Changed the level of",
	}
	fieldName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,40}$`)
)

// auditAction puts a route into words, such as "Added user".
func auditAction(method, pattern string) string {
	var words []string
	for _, p := range strings.Split(strings.Trim(pattern, "/"), "/") {
		if p != "api" && p != "admin" && p != "*" && !strings.HasPrefix(p, "{") {
			words = append(words, p)
		}
	}
	if len(words) == 0 {
		return method + " " + pattern
	}
	verb := map[string]string{"POST": "Added", "PUT": "Changed", "PATCH": "Changed", "DELETE": "Removed"}[method]
	if v, ok := auditVerbs[words[len(words)-1]]; ok && len(words) > 1 {
		verb, words = v, words[:len(words)-1]
	} else if v, ok := auditVerbs[words[0]]; ok && len(words) == 1 {
		return v + " the server"
	}
	for i, w := range words {
		if t, ok := auditThings[w]; ok {
			words[i] = t
		}
	}
	return verb + " " + strings.Join(words, " ")
}

// checkOnly are requests that try something out and change nothing.
func checkOnly(pattern string) bool {
	last := pattern[strings.LastIndex(pattern, "/")+1:]
	return last == "test" || strings.HasPrefix(last, "check") || last == "preview" || last == "warm"
}

// changedFields names what a request set, never the values.
func changedFields(body []byte) []string {
	var top map[string]json.RawMessage
	if json.Unmarshal(body, &top) != nil {
		return nil
	}
	out := []string{}
	for k, v := range top {
		if !fieldName.MatchString(k) {
			continue
		}
		var inner map[string]json.RawMessage
		if json.Unmarshal(v, &inner) == nil && len(inner) > 0 {
			for k2 := range inner {
				if fieldName.MatchString(k2) {
					out = append(out, k+"."+k2)
				}
			}
			continue
		}
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

type readCloser struct {
	io.Reader
	io.Closer
}

// audit records every change an admin makes that worked.
func (s *Server) audit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		var body []byte
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || r.ContentLength < 1<<20 && r.ContentLength > 0 {
			body, _ = io.ReadAll(io.LimitReader(r.Body, 1<<20))
			r.Body = readCloser{io.MultiReader(bytes.NewReader(body), r.Body), r.Body}
		}
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		rc := chi.RouteContext(r.Context())
		p := principal(r)
		if ww.Status() >= 400 || rc == nil || p == nil || checkOnly(rc.RoutePattern()) {
			return
		}
		targets := []string{}
		for i, v := range rc.URLParams.Values {
			if rc.URLParams.Keys[i] != "*" && v != "" {
				targets = append(targets, v)
			}
		}
		e := db.AuditEntry{UserID: p.User.ID, UserName: p.User.DisplayName, Action: auditAction(r.Method, rc.RoutePattern()),
			Target: strings.Join(targets, " "), IP: s.clientIP(r)}
		if e.UserName == "" {
			e.UserName = p.User.Username
		}
		if f := changedFields(body); len(f) > 0 {
			e.Detail = map[string]any{"fields": f}
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
		defer cancel()
		if err := s.DB.AddAudit(ctx, e); err != nil {
			slog.Warn("couldn't record a change in the audit log", "err", err)
		}
	})
}
