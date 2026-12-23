package breaker

import (
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func make1(changes *[]Change) (*Breaker, *clock) {
	c := &clock{t: time.Unix(1_700_000_000, 0)}
	b := New(func(ch Change) { *changes = append(*changes, ch) })
	b.now = c.now
	return b, c
}

func TestOpensAfterThreeAndProbesOnce(t *testing.T) {
	var changes []Change
	b, c := make1(&changes)
	for i := range 2 {
		b.Fail(Failure{Message: "boom"})
		if !b.Allow() {
			t.Fatalf("closed after %d failures", i+1)
		}
	}
	b.Fail(Failure{Message: "boom"})
	if b.Allow() || !changes[len(changes)-1].Opened {
		t.Fatal("three failures should open it")
	}
	// Failures of requests already out don't lengthen the wait.
	b.Fail(Failure{Message: "boom"})
	if got := b.Snapshot().Until.Sub(c.t); got != 30*time.Second {
		t.Fatalf("wait = %s", got)
	}
	c.t = c.t.Add(31 * time.Second)
	if !b.Allow() {
		t.Fatal("no trial after the wait")
	}
	if b.Allow() {
		t.Fatal("only one trial at a time")
	}
	b.Fail(Failure{Message: "still"})
	if got := b.Snapshot().Until.Sub(c.t); got != time.Minute {
		t.Fatalf("second wait = %s, want doubled", got)
	}
	for range 10 {
		c.t = b.Snapshot().Until
		b.Allow()
		b.Fail(Failure{Message: "still"})
	}
	if got := b.Snapshot().Until.Sub(c.t); got != 30*time.Minute {
		t.Fatalf("wait = %s, want capped", got)
	}
	c.t = b.Snapshot().Until
	b.Allow()
	b.Success()
	if last := changes[len(changes)-1]; !last.Closed || last.Now.State() != OK || !b.Allow() {
		t.Fatalf("success should close it: %+v", last)
	}
}

func TestAuthRetryAfterAndCancel(t *testing.T) {
	var changes []Change
	b, c := make1(&changes)
	b.Fail(Failure{Auth: true})
	if got := b.Snapshot().Until.Sub(c.t); got != 15*time.Minute || !changes[0].Opened {
		t.Fatalf("auth wait = %s", got)
	}
	for range 10 {
		c.t = b.Snapshot().Until
		b.Allow()
		b.Fail(Failure{Auth: true})
	}
	if got := b.Snapshot().Until.Sub(c.t); got != 6*time.Hour {
		t.Fatalf("auth cap = %s", got)
	}
	b.Reset()
	b.Fail(Failure{RetryAfter: 90 * time.Second})
	if got := b.Snapshot().Until.Sub(c.t); got != 90*time.Second || b.Allow() {
		t.Fatalf("Retry-After not honoured: %s", got)
	}
	b.Fail(Failure{RetryAfter: 100 * time.Hour})
	if got := b.Snapshot().Until.Sub(c.t); got != 24*time.Hour {
		t.Fatalf("Retry-After cap = %s", got)
	}
	// A cancelled trial is no verdict: the next caller may try.
	b.Reset()
	for range 3 {
		b.Fail(Failure{})
	}
	c.t = c.t.Add(time.Hour)
	b.Allow()
	b.Cancel()
	if !b.Allow() {
		t.Fatal("cancel should free the trial")
	}
}
