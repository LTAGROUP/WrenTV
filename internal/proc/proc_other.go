//go:build !unix

package proc

import (
	"errors"
	"os"
	"os/exec"
)

// CanSuspend says whether a process can be paused and carried on.
const CanSuspend = false

var errNoSuspend = errors.New("pausing a process isn't possible here")

func prepare(*exec.Cmd) {}

// Kill ends the process.
func Kill(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return os.ErrProcessDone
	}
	return cmd.Process.Kill()
}

// Suspend pauses it.
func Suspend(*exec.Cmd) error { return errNoSuspend }

// Resume carries on a paused process.
func Resume(*exec.Cmd) error { return errNoSuspend }

func lower(*exec.Cmd, int) {}
