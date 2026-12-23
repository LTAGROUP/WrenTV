// Package proc runs ffmpeg so that it behaves as a part of the server: it is
// killed together with anything it started, it never outlives the server
// where the system can promise that, and background runs can't crowd out
// playback.
package proc

import (
	"context"
	"os/exec"
	"runtime"
	"time"

	"github.com/LTAGROUP/wrentv/internal/safe"
)

// Background is the niceness of work nobody is waiting for.
const Background = 10

// Command is exec.CommandContext, with ffmpeg in its own process group so
// that cancelling ctx kills the whole of it.
func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	prepare(cmd)
	cmd.Cancel = func() error { return Kill(cmd) }
	// A grandchild that kept a pipe open must not hang Wait.
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

// Start starts cmd and returns a function that waits for it to end. A
// niceness above zero lowers its priority.
//
// The goroutine that starts the process also waits for it, locked to its
// thread: Linux sends the parent-death signal when the thread that started a
// process ends, not when the server does.
func Start(cmd *exec.Cmd, niceness int) (wait func() error, err error) {
	started := make(chan error, 1)
	result := make(chan error, 1)
	safe.Go("process", func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := cmd.Start(); err != nil {
			started <- err
			return
		}
		if niceness > 0 {
			lower(cmd, niceness)
		}
		started <- nil
		result <- cmd.Wait()
	})
	if err := <-started; err != nil {
		return nil, err
	}
	return func() error { return <-result }, nil
}

// Run starts cmd and waits for it.
func Run(cmd *exec.Cmd, niceness int) error {
	wait, err := Start(cmd, niceness)
	if err != nil {
		return err
	}
	return wait()
}
