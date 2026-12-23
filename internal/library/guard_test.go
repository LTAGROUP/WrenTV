package library

import (
	"context"
	"testing"
	"time"

	"github.com/LTAGROUP/wrentv/internal/db"
)

// A lookup that crashes must not take the server down or leave the others
// waiting.
func TestParallelSurvivesPanic(t *testing.T) {
	s := &Scanner{matchWorkers: 1}
	done := 0
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		s.parallel(context.Background(), []*db.Item{{Title: "a"}, {Title: "b"}, {Title: "c"}}, func(it *db.Item) {
			if it.Title != "c" {
				panic("boom")
			}
			done++
		})
	}()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("waiters hung")
	}
	if done != 1 {
		t.Fatal("the rest didn't run")
	}
}
