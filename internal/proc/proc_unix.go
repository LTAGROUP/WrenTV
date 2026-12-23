//go:build unix

package proc

import (
	"os"
	"os/exec"
	"syscall"
)

// CanSuspend says whether a process can be paused and carried on.
const CanSuspend = true

func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	parentDeath(cmd.SysProcAttr)
}

func signal(cmd *exec.Cmd, sig syscall.Signal) error {
	if cmd.Process == nil {
		return os.ErrProcessDone
	}
	err := syscall.Kill(-cmd.Process.Pid, sig)
	if err == syscall.ESRCH {
		return os.ErrProcessDone
	}
	return err
}

// Kill ends the process and everything it started, paused or not.
func Kill(cmd *exec.Cmd) error { return signal(cmd, syscall.SIGKILL) }

// Suspend pauses it.
func Suspend(cmd *exec.Cmd) error { return signal(cmd, syscall.SIGSTOP) }

// Resume carries on a paused process.
func Resume(cmd *exec.Cmd) error { return signal(cmd, syscall.SIGCONT) }

func lower(cmd *exec.Cmd, niceness int) {
	// The group, not the process: Linux keeps niceness per thread.
	_ = syscall.Setpriority(syscall.PRIO_PGRP, cmd.Process.Pid, niceness)
}
