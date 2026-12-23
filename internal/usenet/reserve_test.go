package usenet

import (
	"context"
	"testing"
	"time"
)

// One connection is left for what a player is waiting on.
func TestConnectionKeptForUrgent(t *testing.T) {
	s := &server{Server: Server{Host: "h", MaxConns: 3}, freed: make(chan struct{})}
	s.busy = 2
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := s.acquire(ctx); err == nil {
		t.Fatal("background work took the last connection")
	}
	if err := s.acquire(Urgent(context.Background())); err != nil {
		t.Fatalf("an urgent request had none: %v", err)
	}
}
