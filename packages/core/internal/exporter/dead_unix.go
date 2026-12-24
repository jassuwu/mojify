//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package exporter

import (
	"errors"
	"syscall"
)

// isDead reports whether there is no such process any more.
func isDead(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
