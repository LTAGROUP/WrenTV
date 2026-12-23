//go:build unix && !linux

package proc

import "syscall"

// Only Linux can tie a child's life to its parent's.
func parentDeath(*syscall.SysProcAttr) {}
