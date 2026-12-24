package cli

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"
)

// ErrInterrupted says that somebody pressed ctrl-c while the terminal gave it to us as a key.
var ErrInterrupted = errors.New("interrupted")

// ErrSaid is a failure that has been explained on the screen already.
var ErrSaid = errors.New("something is wrong")

// UntilSignal gives a context that ends when somebody wants the program to, and a way to ask which
// signal it was.
func UntilSignal() (context.Context, func() os.Signal) {
	ctx, cancel := context.WithCancel(context.Background())
	signals := make(chan os.Signal, 1)
	came := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	if !signal.Ignored(syscall.SIGHUP) { // nohup
		signal.Notify(signals, syscall.SIGHUP)
	}
	go func() {
		came <- <-signals
		cancel()
	}()
	return ctx, func() os.Signal {
		if ctx.Err() == nil {
			return nil
		}
		return <-came
	}
}
