package arr

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
)

const key = "SECRETKEY"

func fake(t *testing.T, calls *atomic.Int32, posted *map[string]any) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("X-Api-Key") != key {
			w.WriteHeader(401)
			return
		}
		reply := map[string]string{
			"/api/v3/system/status":  `{"version":"4.0","appName":"Sonarr"}`,
			"/api/v3/queue":          `{"totalRecords":1,"records":[{"title":"Rel","size":100,"sizeleft":25,"series":{"title":"Show"}}]}`,
			"/api/v3/wanted/missing": `{"totalRecords":7,"records":[]}`,
			"/api/v3/calendar":       `[{"seasonNumber":1,"episodeNumber":2,"title":"Two","airDate":"2026-03-02","airDateUtc":"2026-03-02T20:00:00Z","hasFile":true,"series":{"title":"Show","tmdbId":5}},{"airDate":"2026-04-09","series":{"title":"Late"}}]`,
			"/api/v3/series/lookup":  `[{"title":"New","tvdbId":9}]`,
			"/api/v3/qualityprofile": `[{"id":1,"name":"HD"}]`,
			"/api/v3/rootfolder":     `[{"path":"/tv","freeSpace":10}]`,
		}[r.URL.Path]
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(posted)
			reply = `{}`
		}
		if reply == "" {
			w.WriteHeader(404)
			return
		}
		w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSonarr(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	posted := map[string]any{}
	srv := fake(t, &calls, &posted)
	cfg := []config.ArrConfig{{ID: "a", Kind: Sonarr, Name: "tv", URL: srv.URL + "/", APIKey: key, Enabled: true}}
	s := New(func() []config.ArrConfig { return cfg })
	if v, err := s.Test(ctx, cfg[0]); v != "4.0" || err != nil {
		t.Fatal(v, err)
	}
	st := s.Status(ctx)
	if st[0].State != "ok" || st[0].Queue != 1 || st[0].Wanted != 7 {
		t.Fatalf("%+v", st)
	}
	if q := s.Queue(ctx); len(q) != 1 || q[0].Progress != 0.75 || q[0].Title != "Show" {
		t.Fatalf("%+v", q)
	}
	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	cal, err := s.Calendar(ctx, from, from.AddDate(0, 0, 14))
	if err != nil || len(cal) != 1 || !cal[0].Downloaded || cal[0].TMDBID != 5 || cal[0].AirsAt == 0 {
		t.Fatalf("%+v %v", cal, err)
	}
	before := calls.Load()
	s.Calendar(ctx, from, from.AddDate(0, 0, 14))
	if calls.Load() != before {
		t.Fatal("not cached")
	}
	add := AddRequest{Kind: "show", TVDBID: 9, QualityProfileID: 1, RootFolder: "/tv", Search: true}
	if err := s.Add(ctx, "a", add); !errors.Is(err, ErrCannotAdd) || len(posted) != 0 {
		t.Fatal("added without permission", err)
	}
	cfg[0].CanAdd = true
	if err := s.Add(ctx, "a", add); err != nil || posted["rootFolderPath"] != "/tv" || posted["title"] != "New" {
		t.Fatal(err, posted)
	}
	o, err := s.Options(ctx, "a")
	if err != nil || len(o.Profiles) != 1 || o.RootFolders[0].Path != "/tv" {
		t.Fatal(o, err)
	}
}

func TestDeadServerIsLeftAloneAndKeyNeverShows(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	srv := fake(t, &calls, nil)
	cfg := []config.ArrConfig{{ID: "a", Kind: Radarr, Name: "films", URL: srv.URL, APIKey: "wrong" + key, Enabled: true}}
	s := New(func() []config.ArrConfig { return cfg })
	if st := s.Status(ctx); st[0].State != "down" || strings.Contains(st[0].Error, key) {
		t.Fatalf("%+v", st)
	}
	n := calls.Load()
	s.Status(ctx)
	if _, err := s.Calendar(ctx, time.Now(), time.Now()); err == nil {
		t.Fatal("no error when every server is down")
	}
	if calls.Load() != n {
		t.Fatal("asked a server that just failed", calls.Load()-n)
	}
	cfg[0].URL = "http://127.0.0.1:1/?apikey=" + key
	if _, err := s.Test(ctx, cfg[0]); err == nil || strings.Contains(err.Error(), key) {
		t.Fatal(err)
	}
}
