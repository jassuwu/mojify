//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package cli

import (
	"os"
	"os/signal"
	"syscall"
	"time"
)

// DieOf ends the program the way a signal would have. A shell only stops a loop if what it ran was
// killed by ctrl-c; with an ordinary exit it goes on to the next film. everyone passes the signal on to
// the whole job: a script that is waiting for us has to get a ctrl-c that arrived as a key too.
func DieOf(sig os.Signal, everyone bool) {
	s, ok := sig.(syscall.Signal)
	if !ok {
		os.Exit(1)
	}
	signal.Reset(s)
	if everyone {
		_ = syscall.Kill(0, s)
	} else {
		_ = syscall.Kill(os.Getpid(), s)
	}
	time.Sleep(time.Second) // it is on its way
	os.Exit(128 + int(s))
}
