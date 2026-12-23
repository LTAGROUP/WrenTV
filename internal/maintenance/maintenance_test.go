package maintenance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
	"github.com/LTAGROUP/wrentv/internal/idle"
)

func registry(t *testing.T, hour *int, watching *bool) *Registry {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	day := time.Date(2026, 3, 1, 0, 0, 0, 0, time.Local)
	return &Registry{Store: d, Window: func() (int, int) { return 2, 6 }, Idle: &idle.Gate{Watching: func() bool { return *watching }},
		now: func() time.Time { return day.Add(time.Duration(*hour) * time.Hour) }}
}

func TestWindowIdleAndOverdue(t *testing.T) {
	ctx := context.Background()
	hour, watching := 12, false
	r := registry(t, &hour, &watching)
	ran := map[string]int{}
	add := func(name string, heavy bool, overdue time.Duration) {
		r.Add(Task{Name: name, Label: name, Every: 24 * time.Hour, Heavy: heavy, Overdue: overdue,
			Run: func(context.Context) (string, error) { ran[name]++; return "done", nil }})
	}
	add("light", false, 0)
	add("heavy", true, 0)
	add("backup", true, 30*time.Hour)
	r.Tick(ctx)
	if ran["light"] != 1 || ran["heavy"] != 0 || ran["backup"] != 1 {
		t.Fatalf("at noon: %v", ran)
	}
	hour, watching = 27, true // 3 am the next day, someone watching
	r.Tick(ctx)
	if ran["heavy"] != 0 {
		t.Fatal("heavy task ran while someone watched")
	}
	watching = false
	r.Tick(ctx)
	r.Tick(ctx)
	if ran["heavy"] != 1 || ran["light"] != 1 || ran["backup"] != 1 {
		t.Fatalf("in the window: %v", ran)
	}
	hour = 36 // noon: the backup is 24 h old, not yet overdue
	r.Tick(ctx)
	if ran["backup"] != 1 {
		t.Fatal("backup ran early")
	}
	hour = 43
	r.Tick(ctx)
	if ran["backup"] != 2 {
		t.Fatal("an overdue backup should run outside the window")
	}
}

func TestFailuresAndPanics(t *testing.T) {
	ctx := context.Background()
	hour, watching := 3, false
	r := registry(t, &hour, &watching)
	calls := 0
	r.Add(Task{Name: "bad", Label: "Bad", Every: time.Hour, Run: func(context.Context) (string, error) { calls++; panic("boom") }})
	r.Add(Task{Name: "worse", Label: "Worse", Every: time.Hour, Run: func(context.Context) (string, error) { return "", errors.New("no") }})
	r.Add(Task{Name: "scan", Label: "Scans"})
	r.Tick(ctx)
	r.Tick(ctx)
	if calls != 1 {
		t.Fatal("a failed task was retried at once", calls)
	}
	list, err := r.List(ctx)
	if err != nil || len(list) != 3 || list[0].OK || list[1].Message != "no" || list[2].CanRun {
		t.Fatalf("%+v %v", list, err)
	}
	if !errors.Is(r.RunNow(ctx, "scan"), ErrListed) || !errors.Is(r.RunNow(ctx, "nope"), ErrNotFound) {
		t.Fatal("RunNow errors")
	}
	release := make(chan struct{})
	r.Add(Task{Name: "slow", Label: "Slow", Run: func(context.Context) (string, error) { <-release; return "", nil }})
	if err := r.RunNow(ctx, "slow"); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(r.RunNow(ctx, "slow"), ErrRunning) {
		t.Fatal("ran twice at once")
	}
	close(release)
	for range 100 {
		if l, _ := r.List(ctx); !l[3].Running && l[3].LastEnded > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("run-now never finished")
}

func TestInWindow(t *testing.T) {
	if !InWindow(23, 22, 4) || !InWindow(1, 22, 4) || InWindow(12, 22, 4) || !InWindow(12, 3, 3) || InWindow(6, 2, 6) {
		t.Fatal("window")
	}
}
