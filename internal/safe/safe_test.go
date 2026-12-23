package safe

import (
	"context"
	"testing"
	"time"
)

func TestLoopRestartsAfterPanic(t *testing.T) {
	old := minDelay
	minDelay = time.Millisecond
	defer func() { minDelay = old }()
	told := 0
	OnPanic(func(string, error, string) { told++ })
	defer OnPanic(func(string, error, string) {})
	runs := 0
	Keep(context.Background(), "test", func(context.Context) {
		if runs++; runs < 3 {
			panic("boom")
		}
	})
	if runs != 3 || told != 2 {
		t.Fatalf("runs=%d told=%d, want 3 and 2", runs, told)
	}
}

func TestCallReturnsPanic(t *testing.T) {
	if err := Call("test", func() error { panic("x") }); err == nil {
		t.Fatal("want an error")
	}
}
