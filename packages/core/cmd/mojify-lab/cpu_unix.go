//go:build unix

package main

import (
	"syscall"
	"time"
)

// cpuTime is the processor time this process has used, which unlike the clock doesn't care how busy
// the machine is.
func cpuTime() time.Duration {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return 0
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}
