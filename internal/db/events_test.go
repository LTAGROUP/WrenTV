package db

import (
	"context"
	"testing"
)

// A recovery is only worth telling when something had gone wrong.
func TestRecoveryWithoutAProblemIsDropped(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	add := func(e ServerEvent) {
		t.Helper()
		e.At, e.Area, e.Key = Now(), "storage", "data"
		if err := d.AddEvents(ctx, []ServerEvent{e}); err != nil {
			t.Fatal(err)
		}
	}
	count := func() (n int) {
		if err := d.QueryRow(`SELECT COUNT(*) FROM server_events`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	ok := ServerEvent{Level: "info", Kind: "disk.ok", Resolves: "disk.low", IfOpen: true, Message: "Room again."}
	add(ok)
	if n := count(); n != 0 {
		t.Fatalf("stored %d events for a disk that was never full", n)
	}
	add(ServerEvent{Level: "warn", Kind: "disk.low", Message: "Nearly full."})
	add(ok)
	var status string
	if err := d.QueryRow(`SELECT status FROM problems WHERE kind='disk.low'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 2 || status != "resolved" {
		t.Fatalf("%d events, problem %s", n, status)
	}
}
