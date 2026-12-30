package api

import (
	"context"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(what)
}

// Playbacks come back after a restart before their players ask, and the
// console waits for it.
func TestPlaybacksArePickedUpBeforeAnyoneAsks(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Heat", "")
	r := o.play(o.viewer, it)
	o.restart()
	o.s.ExpectPickUp()
	if !o.s.PickingUp() {
		t.Fatal("background work isn't held")
	}
	page := make(chan int, 1)
	h, token := o.h, o.tokens[o.admin.ID]
	go func() {
		req := httptest.NewRequest("GET", "/api/admin/activity", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		page <- len(o.s.Streams.List())
	}()
	select {
	case <-page:
		t.Fatal("the console didn't wait")
	case <-time.After(100 * time.Millisecond):
	}
	o.s.PickUp(context.Background())
	if n := <-page; n != 1 {
		t.Fatalf("the console answered with %d streams back", n)
	}
	eventually(t, "background work is still held", func() bool { return !o.s.PickingUp() })
	rec := httptest.NewRecorder()
	if o.h.ServeHTTP(rec, httptest.NewRequest("GET", r.URL, nil)); rec.Code != 200 {
		t.Fatalf("stream: %d", rec.Code)
	}
}

// One left long before the restart waits until its player asks.
func TestOldPlaybacksAreNotPickedUp(t *testing.T) {
	o := newPlayHarness(t)
	r := o.play(o.viewer, o.movie("Heat", ""))
	o.restart()
	if _, err := o.d.ExecContext(context.Background(), `UPDATE saved_sessions SET last_seen_at=last_seen_at-600`); err != nil {
		t.Fatal(err)
	}
	o.s.PickUp(context.Background())
	o.s.AwaitPickUp(context.Background(), 5*time.Second)
	if n := len(o.s.Streams.List()); n != 0 {
		t.Fatalf("%d picked up", n)
	}
	rec := httptest.NewRecorder()
	if o.h.ServeHTTP(rec, httptest.NewRequest("GET", r.URL, nil)); rec.Code != 200 {
		t.Fatalf("stream: %d", rec.Code)
	}
}

// A source that's slow to come back doesn't end the stream: 410 would.
func TestAPlayerWaitsForASourceThatIsNotBackYet(t *testing.T) {
	o := newPlayHarness(t)
	it := o.movie("Heat", "")
	r := o.play(o.viewer, it)
	files, err := o.d.FilesForItem(context.Background(), it.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := files[0].Path
	if err := os.Rename(path, path+".away"); err != nil {
		t.Fatal(err)
	}
	o.restart()
	get := func() int {
		rec := httptest.NewRecorder()
		o.h.ServeHTTP(rec, httptest.NewRequest("GET", r.URL, nil))
		return rec.Code
	}
	if c := get(); c != 503 {
		t.Fatalf("first: %d", c)
	}
	// For good, it's told to play again.
	l, sid := o.s.pb().saved, r.SessionID
	l.mu.Lock()
	f := l.failed[sid]
	f.first = time.Now().Add(-restoreGrace)
	l.failed[sid] = f
	l.mu.Unlock()
	if c := get(); c != 410 {
		t.Fatalf("after the wait: %d", c)
	}
	l.mu.Lock()
	delete(l.failed, sid)
	l.mu.Unlock()
	if c := get(); c != 503 {
		t.Fatalf("again: %d", c)
	}
	if err := os.Rename(path+".away", path); err != nil {
		t.Fatal(err)
	}
	time.Sleep(restoreAgain)
	if c := get(); c != 200 {
		t.Fatalf("once it's back: %d", c)
	}
}
