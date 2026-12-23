package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/ops"
)

type hits struct {
	mu   sync.Mutex
	got  []map[string]any
	fail int
}

func (h *hits) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var m map[string]any
	_ = json.NewDecoder(r.Body).Decode(&m)
	m["path"], m["sig"] = r.URL.Path, r.Header.Get("X-WrenTV-Signature")
	h.got = append(h.got, m)
	if h.fail > 0 {
		h.fail--
		w.WriteHeader(500)
	}
}

func setup(t *testing.T, h *hits, events ...string) (*Service, *db.DB, *db.NotificationChannel, *time.Time) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := &db.NotificationChannel{Name: "hook", Kind: "webhook", Config: map[string]string{"url": srv.URL + "/in/SECRET", "secret": "s"}, Events: events, Enabled: true}
	if err := d.SaveNotificationChannel(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	s := New(d, func() string { return "Home" })
	clock := time.Now()
	s.now = func() time.Time { return clock }
	s.pause = []time.Duration{time.Millisecond}
	return s, d, c, &clock
}

func (s *Service) do(e ops.Event) {
	s.dispatch(context.Background(), e)
	s.wg.Wait()
}

func TestDedupeAndRecovery(t *testing.T) {
	h := &hits{}
	s, _, _, clock := setup(t, h, ops.SourceDown, ops.DiskOK)
	down := ops.Event{Kind: ops.SourceDown, Key: "a", Level: ops.Warn, Message: "a is down"}
	up := ops.Event{Kind: ops.SourceUp, Key: "a", Level: ops.Info, Resolves: ops.SourceDown, Message: "a is back"}
	s.do(ops.Event{Kind: ops.DiskOK, Key: "d", Resolves: ops.DiskLow}) // nothing was low
	s.do(up)                                                           // nothing was down
	s.do(down)
	s.do(down)
	s.do(ops.Event{Kind: ops.SourceDown, Key: "b", Level: ops.Warn})
	if len(h.got) != 2 {
		t.Fatalf("dedupe: %v", h.got)
	}
	s.do(up) // not ticked, but the channel heard it go down
	s.do(up)
	if len(h.got) != 3 || !strings.Contains(h.got[2]["title"].(string), "working again") {
		t.Fatalf("recovery: %v", h.got)
	}
	s.do(down) // flapping inside the quiet time
	s.do(up)
	if len(h.got) != 3 {
		t.Fatalf("flapping: %v", h.got)
	}
	*clock = clock.Add(31 * time.Minute)
	s.do(down)
	if len(h.got) != 4 || h.got[3]["sig"] == "" {
		t.Fatalf("after the quiet time: %v", h.got)
	}
}

func TestRetryAndLog(t *testing.T) {
	h := &hits{fail: 2}
	s, d, c, _ := setup(t, h, ops.DiskLow)
	s.do(ops.Event{Kind: ops.DiskLow, Level: ops.Warn, Message: "full"})
	log, err := d.NotificationLog(context.Background(), c.ID, 0)
	if err != nil || len(h.got) != 3 || len(log) != 1 || !log[0].OK {
		t.Fatalf("%d %+v %v", len(h.got), log, err)
	}
	h.fail = 1
	if err := s.Test(context.Background(), c.ID); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatal(err)
	}
	log, _ = d.NotificationLog(context.Background(), "", 0)
	if log[0].OK || strings.Contains(log[0].Error, "SECRET") {
		t.Fatalf("%+v", log[0])
	}
}

func TestEachKindSends(t *testing.T) {
	h := &hits{}
	srv := httptest.NewServer(h)
	defer srv.Close()
	old := telegramAPI
	telegramAPI = srv.URL
	defer func() { telegramAPI = old }()
	s := New(nil, nil)
	for kind, cfg := range map[string]map[string]string{
		"discord":  {"url": srv.URL + "/d"},
		"ntfy":     {"url": srv.URL, "topic": "t"},
		"telegram": {"token": "1:abc", "chatId": "5"},
		"webhook":  {"url": srv.URL + "/w"},
	} {
		if _, err := Validate(kind, cfg); err != nil {
			t.Fatal(kind, err)
		}
		if err := s.send(context.Background(), kind, cfg, Message{Title: "T", Body: "B"}); err != nil {
			t.Fatal(kind, err)
		}
	}
	if len(h.got) != 4 {
		t.Fatal(h.got)
	}
}

func TestValidate(t *testing.T) {
	for name, c := range map[string]struct {
		kind string
		cfg  map[string]string
	}{
		"metadata":     {"webhook", map[string]string{"url": "http://169.254.169.254/x"}},
		"file":         {"discord", map[string]string{"url": "file:///etc/passwd"}},
		"missing":      {"ntfy", map[string]string{}},
		"header break": {"email", map[string]string{"host": "h", "from": "a@b.test", "to": "c@d.test\r\nBcc: x@y.test"}},
		"unknown":      {"pager", nil},
	} {
		if _, err := Validate(c.kind, c.cfg); err == nil {
			t.Error(name, "accepted")
		}
	}
}
