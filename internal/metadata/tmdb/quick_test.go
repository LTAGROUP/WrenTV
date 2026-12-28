package tmdb

import (
	"context"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func TestWaitQuickUsesBothLines(t *testing.T) {
	c := &Client{limiter: rate.NewLimiter(1, 3), quick: rate.NewLimiter(1, 2)}
	start := time.Now()
	for range 5 {
		if err := c.waitQuick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d > 300*time.Millisecond {
		t.Errorf("five turns were free but took %v", d)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if c.waitQuick(ctx) == nil {
		t.Error("a sixth turn didn't wait")
	}
}
