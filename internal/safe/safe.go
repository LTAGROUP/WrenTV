// Package safe runs background work so that a panic in one task is logged
// and reported instead of ending the whole server.
package safe

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync/atomic"
	"time"
)

var onPanic atomic.Pointer[func(task string, err error, stack string)]

// OnPanic sets who is told about a recovered panic, besides the log.
func OnPanic(fn func(task string, err error, stack string)) { onPanic.Store(&fn) }

// Recover is deferred at the top of a goroutine.
func Recover(task string) {
	if r := recover(); r != nil {
		report(task, r)
	}
}

func report(task string, r any) error {
	err := fmt.Errorf("panic: %v", r)
	stack := string(debug.Stack())
	slog.Error("a background task crashed", "task", task, "err", err, "stack", stack)
	if fn := onPanic.Load(); fn != nil {
		func() {
			defer func() { _ = recover() }()
			(*fn)(task, err, stack)
		}()
	}
	return err
}

// Go runs fn in a goroutine that survives a panic.
func Go(task string, fn func()) {
	go func() {
		defer Recover(task)
		fn()
	}()
}

// Call runs fn and returns its panic, if any, as an error.
func Call(task string, fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = report(task, r)
		}
	}()
	return fn()
}

// How long a crashed loop waits before it starts again.
var minDelay, maxDelay = time.Second, 5 * time.Minute

// Loop runs fn, which is meant to last until ctx ends, in a goroutine. It
// starts again after a panic, waiting longer each time; one that returns
// normally is finished.
func Loop(ctx context.Context, task string, fn func(context.Context)) {
	go Keep(ctx, task, fn)
}

// Keep is Loop without the goroutine: it blocks until fn returns normally
// or ctx ends.
func Keep(ctx context.Context, task string, fn func(context.Context)) {
	delay := minDelay
	for ctx.Err() == nil {
		began := time.Now()
		if Call(task, func() error { fn(ctx); return nil }) == nil {
			return
		}
		if time.Since(began) > maxDelay {
			delay = minDelay // it ran well for a while: not a crash loop
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(delay*2, maxDelay)
	}
}
