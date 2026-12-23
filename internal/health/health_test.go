package health

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/config"
	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/ops"
)

func monitor(t *testing.T) *Monitor {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return &Monitor{DB: d, Cfg: &config.Config{DataDir: t.TempDir()}}
}

func find(t *testing.T, r Report, id string) Check {
	for _, c := range r.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no check %q in %+v", id, r.Checks)
	return Check{}
}

func TestBrokenDatabaseIsNotOK(t *testing.T) {
	m := monitor(t)
	if !m.Usable(context.Background()) {
		t.Fatal("a fresh database should be usable")
	}
	m.DB.Close()
	m.quickAt = time.Time{}
	if m.Usable(context.Background()) {
		t.Fatal("a closed database reported usable")
	}
	r := m.Refresh(context.Background())
	if find(t, r, "database").State != Down || r.State != Down {
		t.Fatalf("report: %+v", r)
	}
}

func TestDiskLowAndRecoveryAreToldOnce(t *testing.T) {
	m := monitor(t)
	events := ops.New(m.DB)
	m.Events = events
	ctx, cancel := context.WithCancel(context.Background())
	var got []ops.Event
	events.Subscribe(func(e ops.Event) { got = append(got, e) })
	done := make(chan struct{})
	go func() { events.Run(ctx); close(done) }()
	free := int64(1 << 20)
	m.Free = func(string) (int64, int64, bool) { return free, 100 << 30, true }
	r := m.Refresh(ctx)
	if s := find(t, r, "disk:data").State; s != Down && s != Degraded {
		t.Fatalf("state %s", s)
	}
	m.Refresh(ctx)
	free = 50 << 30
	m.Refresh(ctx)
	m.Refresh(ctx)
	cancel()
	<-done
	var kinds []string
	for _, e := range got {
		kinds = append(kinds, e.Kind)
	}
	if strings.Join(kinds, " ") != ops.DiskLow+" "+ops.DiskOK || got[1].Resolves != ops.DiskLow {
		t.Fatalf("events: %v", kinds)
	}
}

func TestChecks(t *testing.T) {
	m := monitor(t)
	m.Cfg.Transcode.FFmpegPath = "/nonexistent/ffmpeg"
	m.Cfg.Backup.Enabled = true
	m.LastBackup = func() (time.Time, bool) { return time.Now().Add(-72 * time.Hour), true }
	m.Sources = func(context.Context) (string, string) { panic("boom") }
	r := m.Report(context.Background())
	if find(t, r, "ffmpeg").State != Down || find(t, r, "backup").State != Degraded || find(t, r, "sources").State != Unknown {
		t.Fatalf("%+v", r.Checks)
	}
	if again := m.Report(context.Background()); again.CheckedAt != r.CheckedAt {
		t.Fatal("not cached")
	}
}

func TestMarkerAndPing(t *testing.T) {
	dir := t.TempDir()
	if unclean, err := MarkRunning(dir); unclean || err != nil {
		t.Fatal(unclean, err)
	}
	if unclean, _ := MarkRunning(dir); !unclean {
		t.Fatal("a run that never stopped should be noticed")
	}
	MarkStopped(dir)
	if unclean, _ := MarkRunning(dir); unclean {
		t.Fatal("a clean stop reported as unclean")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	err := Ping(context.Background(), srv.Client(), srv.URL+"/ping/SECRETKEY")
	if err == nil || strings.Contains(err.Error(), "SECRETKEY") {
		t.Fatal(err)
	}
}
