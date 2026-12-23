package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/auth"
	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/livetv"
	"github.com/LTAGROUP/wrentv/internal/logbuf"
	"github.com/LTAGROUP/wrentv/internal/streaming"
)

type opsHarness struct {
	s     *Server
	d     *db.DB
	token string // an admin's sign-in
	call  func(method, path string, body any, headers ...string) (int, []byte)
}

func opsServer(t *testing.T) *opsHarness {
	t.Helper()
	dir := t.TempDir()
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	u := &db.User{Username: "annabel", DisplayName: "Annabel Lee", IsAdmin: true}
	if err := d.CreateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	local := auth.NewLocal(d, "test-key")
	s := &Server{Version: "test", Cfg: cfg, DB: d, Local: local, Auth: local, Streaming: &streaming.Service{}, LiveTV: livetv.New(cfg, dir)}
	token, err := local.Issue(u, "test")
	if err != nil {
		t.Fatal(err)
	}
	h := s.Router()
	o := &opsHarness{s: s, d: d, token: token}
	o.call = func(method, path string, body any, headers ...string) (int, []byte) {
		var b bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&b).Encode(body)
		}
		req := httptest.NewRequest(method, path, &b)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if len(headers) == 0 {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}
	return o
}

func (o *opsHarness) json(t *testing.T, want int, method, path string, body any) map[string]any {
	t.Helper()
	code, out := o.call(method, path, body)
	if code != want {
		t.Fatalf("%s %s: %d %s", method, path, code, out)
	}
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	return m
}

func TestHealthSaysWhenTheDatabaseIsBroken(t *testing.T) {
	o := opsServer(t)
	if code, out := o.call("GET", "/api/health", nil, "X", "y"); code != 200 || !strings.Contains(string(out), `"ok"`) {
		t.Fatal(code, string(out))
	}
	broken := opsServer(t)
	broken.d.Close()
	code, out := broken.call("GET", "/api/health", nil, "X", "y")
	if code != 503 || strings.TrimSpace(string(out)) != `{"status":"degraded"}` {
		t.Fatal(code, string(out))
	}
}

func TestAPIKeyScopes(t *testing.T) {
	o := opsServer(t)
	create := func(scope string) (string, string) {
		m := o.json(t, 201, "POST", "/api/admin/apikeys", map[string]any{"name": scope + " key", "scope": scope})
		return m["secret"].(string), m["key"].(map[string]any)["id"].(string)
	}
	read, readID := create("read")
	full, _ := create("full")
	if _, out := o.call("GET", "/api/admin/apikeys", nil); strings.Contains(string(out), read) || strings.Contains(string(out), "hash") {
		t.Fatal("secret listed", string(out))
	}
	for _, c := range []struct {
		method, path string
		read, full   bool
	}{
		{"GET", "/api/libraries", true, true},
		{"GET", "/api/admin/problems", true, true},
		{"GET", "/api/admin/settings", false, true},
		{"GET", "/api/admin/notifications", false, true},
		{"POST", "/api/admin/maintenance/nothing/run", false, true},
		{"GET", "/api/admin/backups", false, false},
		{"POST", "/api/admin/backups", false, false},
		{"GET", "/api/admin/apikeys", false, false},
		{"POST", "/api/admin/apikeys", false, false},
		{"DELETE", "/api/admin/apikeys/" + readID, false, false},
		{"GET", "/api/users", false, false},
		{"POST", "/api/users", false, false},
		{"POST", "/api/admin/restart", false, false},
		{"GET", "/api/me", false, false},
		{"PATCH", "/api/admin/problems/x", false, true},
	} {
		for _, k := range []struct {
			secret string
			ok     bool
			header string
		}{{read, c.read, "Authorization"}, {full, c.full, "X-Api-Key"}} {
			v := k.secret
			if k.header == "Authorization" {
				v = "Bearer " + v
			}
			code, out := o.call(c.method, c.path, nil, k.header, v)
			refused := code == 401 || code == 403
			if refused == k.ok {
				t.Errorf("%s %s with %s: %d %s", c.method, c.path, k.header, code, out)
			}
		}
	}
	// Bad, expired, revoked and keys in the address are all refused.
	for _, h := range [][]string{{"X-Api-Key", "wtvk_nope"}, {"Authorization", "Bearer wtvk_nope"}} {
		if code, _ := o.call("GET", "/api/libraries", nil, h...); code != 401 {
			t.Fatal("bad key", code)
		}
	}
	if code, _ := o.call("GET", "/api/libraries?token="+read, nil, "X", "y"); code != 401 {
		t.Fatal("key in the address", code)
	}
	if _, err := o.d.Exec(`UPDATE api_keys SET expires_at=1 WHERE id=?`, readID); err != nil {
		t.Fatal(err)
	}
	if code, _ := o.call("GET", "/api/libraries", nil, "X-Api-Key", read); code != 401 {
		t.Fatal("expired key", code)
	}
	if _, err := o.d.Exec(`DELETE FROM api_keys`); err != nil {
		t.Fatal(err)
	}
	if code, _ := o.call("GET", "/api/libraries", nil, "X-Api-Key", full); code != 401 {
		t.Fatal("revoked key", code)
	}
	// The older integration key still works where it did.
	if code, _ := o.call("GET", "/api/integration/libraries", nil, "X-WrenTV-Key", o.s.Cfg.IntegrationKey); code != 200 {
		t.Fatal("integration key", code)
	}
}

func TestAuditRecordsChangesWithoutValues(t *testing.T) {
	o := opsServer(t)
	o.json(t, 201, "POST", "/api/admin/notifications", map[string]any{"name": "hook", "kind": "webhook",
		"config": map[string]string{"url": "https://hooks.example.test/SECRETVALUE", "secret": "SECRETVALUE"}})
	o.json(t, 400, "POST", "/api/admin/notifications", map[string]any{"kind": "webhook"})
	o.json(t, 200, "GET", "/api/admin/notifications", nil)
	entries, err := o.d.Audit(context.Background(), "", 0, 0)
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	b, _ := json.Marshal(entries[0])
	if entries[0].Action != "Added notification channel" || entries[0].UserName != "Annabel Lee" ||
		!strings.Contains(string(b), "config.url") || strings.Contains(string(b), "SECRETVALUE") {
		t.Fatal(string(b))
	}
	_, out := o.call("GET", "/api/admin/notifications", nil)
	if strings.Contains(string(out), "SECRETVALUE") || !strings.Contains(string(out), `"url":true`) {
		t.Fatal(string(out))
	}
	if got := auditAction("POST", "/api/admin/backups/{name}/restore"); got != "Restored backup" {
		t.Fatal(got)
	}
	if got := auditAction("DELETE", "/api/users/{id}"); got != "Removed user" {
		t.Fatal(got)
	}
}

func TestSettingsRestartAndFieldErrors(t *testing.T) {
	o := opsServer(t)
	current := o.s.Cfg.Snapshot().Transcode.HWAccel
	m := o.json(t, 200, "PATCH", "/api/admin/settings", map[string]any{"hwaccel": current, "serverName": "Den",
		"heartbeatUrl": "https://up.example.test/ping/SECRETVALUE", "backup": map[string]any{"keep": 3}, "playback": map[string]any{"maxSwitches": 4}})
	if m["restartRequired"] != nil {
		t.Fatal("sending the same value asked for a restart")
	}
	if m["heartbeatSet"] != true || m["heartbeatHost"] != "up.example.test" || m["backup"].(map[string]any)["keep"] != 3.0 {
		t.Fatal(m)
	}
	if b, _ := json.Marshal(m); strings.Contains(string(b), "SECRETVALUE") {
		t.Fatal("the heartbeat address was echoed")
	}
	if m := o.json(t, 200, "PATCH", "/api/admin/settings", map[string]any{"hwaccel": "none"}); m["restartRequired"] != true {
		t.Fatal("a real change needs a restart")
	}
	for field, body := range map[string]map[string]any{
		"webhooks":              {"webhooks": []map[string]any{{"url": "ftp://example.com/x"}}},
		"backup.keep":           {"backup": map[string]any{"keep": 0}},
		"maintenance.startHour": {"maintenance": map[string]any{"startHour": 25}},
		"heartbeatUrl":          {"heartbeatUrl": "http://169.254.169.254/"},
		"hwaccel":               {"hwaccel": "warp"},
		"storage.memoryMB":      {"storage": map[string]any{"memoryMB": 5}},
	} {
		if m := o.json(t, 400, "PATCH", "/api/admin/settings", body); m["field"] != field || m["error"] == "" {
			t.Fatal(field, m)
		}
	}
	// A refused patch changes nothing.
	o.json(t, 400, "PATCH", "/api/admin/settings", map[string]any{"serverName": "Other", "backup": map[string]any{"keep": -1}})
	if o.s.Cfg.Snapshot().ServerName != "Den" {
		t.Fatal("half a patch was saved")
	}
}

func TestSupportDownloadLeavesPeopleOut(t *testing.T) {
	o := opsServer(t)
	ctx := context.Background()
	lib := &db.Library{Name: "Kids Films", Type: "movies", Paths: []string{t.TempDir()}}
	if err := o.d.CreateLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	if err := o.d.InsertItem(ctx, &db.Item{LibraryID: lib.ID, Kind: "movie", Title: "The Quiet Harbour", MatchKey: "q"}); err != nil {
		t.Fatal(err)
	}
	buf := logbuf.New(&slog.LevelVar{})
	o.s.Console.Logs = buf
	log := slog.New(buf.Handler(slog.NewTextHandler(io.Discard, nil)))
	log.Info("couldn't play The Quiet Harbour for annabel from 203.0.113.9", "title", "The Quiet Harbour", "apikey", "SECRETVALUE")
	log.Error("open /media/Old Films/The Quiet Harbour (1999)/a.mkv: no such file",
		"url", "https://indexer.example.com/api?apikey=SECRETVALUE", "release", "The.Quiet.Harbour.1999.1080p")
	if err := o.d.AddEvents(ctx, []db.ServerEvent{{At: db.Now(), Level: "warn", Area: "playback", Kind: "play.failed", Key: "k",
		Message: "Annabel Lee couldn't play The Quiet Harbour", Detail: map[string]any{"ip": "203.0.113.9"}}}); err != nil {
		t.Fatal(err)
	}
	read := func(query string) string {
		code, out := o.call("GET", "/api/admin/support"+query, nil)
		if code != 200 {
			t.Fatal(code, string(out))
		}
		z, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
		if err != nil {
			t.Fatal(err)
		}
		all := ""
		for _, f := range z.File {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			r.Close()
			all += string(b)
		}
		return all
	}
	all := read("")
	for _, private := range []string{"Quiet", "annabel", "Annabel", "203.0.113.9", "SECRETVALUE", "Old Films", "indexer.example.com", "Kids Films", o.s.Cfg.IntegrationKey} {
		if strings.Contains(all, private) {
			t.Errorf("support download holds %q", private)
		}
	}
	if !strings.Contains(all, "couldn't play [title]") {
		t.Error("too much was removed:", all)
	}
	if with := read("?include=titles,users,addresses"); !strings.Contains(with, "The Quiet Harbour") || !strings.Contains(with, "203.0.113.9") || strings.Contains(with, "SECRETVALUE") {
		t.Error("include didn't include, or leaked a key")
	}
}

func TestOpsRoutes(t *testing.T) {
	o := opsServer(t)
	ctx := context.Background()
	// Unclean stop is noticed, and a clean one isn't.
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := o.s.StartOps(runCtx)
	stop()
	o.json(t, 200, "GET", "/api/admin/overview", nil)
	o.json(t, 200, "GET", "/api/admin/health?refresh=1", nil)
	if err := o.d.AddEvents(ctx, []db.ServerEvent{{At: db.Now(), Level: "error", Area: "backup", Kind: "backup.failed", Message: "no"}}); err != nil {
		t.Fatal(err)
	}
	m := o.json(t, 200, "GET", "/api/admin/problems?status=open", nil)
	id := m["problems"].([]any)[0].(map[string]any)["id"].(string)
	o.json(t, 200, "GET", "/api/admin/problems/"+id, nil)
	if p := o.json(t, 200, "PATCH", "/api/admin/problems/"+id, map[string]string{"status": "muted"}); p["status"] != "muted" {
		t.Fatal(p)
	}
	o.json(t, 404, "GET", "/api/admin/problems/nope", nil)
	o.json(t, 200, "GET", "/api/admin/events", nil)
	o.json(t, 200, "GET", "/api/admin/audit", nil)
	o.json(t, 200, "GET", "/api/admin/logs", nil)
	tasks := o.json(t, 200, "GET", "/api/admin/maintenance", nil)["tasks"].([]any)
	if len(tasks) < 8 {
		t.Fatal(tasks)
	}
	o.json(t, 200, "PATCH", "/api/admin/maintenance", map[string]any{"startHour": 1})
	o.json(t, 404, "POST", "/api/admin/maintenance/nope/run", nil)
	made := o.json(t, 201, "POST", "/api/admin/backups", nil)
	name := made["name"].(string)
	o.json(t, 200, "GET", "/api/admin/backups", nil)
	if code, out := o.call("GET", "/api/admin/backups/"+name+"/download", nil); code != 200 || !bytes.HasPrefix(out, []byte("PK")) {
		t.Fatal(code)
	}
	o.json(t, 200, "POST", "/api/admin/backups/"+name+"/restore", nil)
	o.json(t, 204, "DELETE", "/api/admin/backups/pending", nil)
	o.json(t, 204, "DELETE", "/api/admin/backups/"+name, nil)
	o.json(t, 409, "POST", "/api/admin/restart", nil)
	in := o.json(t, 201, "POST", "/api/admin/integrations", map[string]any{"kind": "sonarr", "url": "http://127.0.0.1:1", "apiKey": "SECRETVALUE"})
	if in["apiKey"] != nil || in["apiKeySet"] != true {
		t.Fatal(in)
	}
	iid := in["id"].(string)
	o.json(t, 400, "PATCH", "/api/admin/integrations/"+iid, map[string]any{"url": "http://127.0.0.2:1"})
	o.json(t, 200, "PATCH", "/api/admin/integrations/"+iid, map[string]any{"name": "TV", "apiKey": ""})
	o.json(t, 200, "GET", "/api/admin/integrations/overview", nil)
	o.json(t, 403, "POST", "/api/admin/integrations/"+iid+"/add", map[string]any{"kind": "show", "tvdbId": 1})
	o.json(t, 204, "DELETE", "/api/admin/integrations/"+iid, nil)
	// A viewer may not see any of it.
	v := &db.User{Username: "viewer"}
	if err := o.d.CreateUser(ctx, v); err != nil {
		t.Fatal(err)
	}
	tok, _ := o.s.Local.Issue(v, "d")
	for _, p := range []string{"/api/admin/backups", "/api/admin/logs", "/api/admin/apikeys", "/api/admin/support"} {
		if code, _ := o.call("GET", p, nil, "Authorization", "Bearer "+tok); code != http.StatusForbidden {
			t.Fatal(p, code)
		}
	}
}
