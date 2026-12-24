//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package cli

import (
	"os"
	"os/signal"
	"syscall"
)

// playSignals turns signals into things the player understands.
type playSignals struct {
	resized, continued chan os.Signal
	ending             chan os.Signal
}

func watchSignals(end func()) *playSignals {
	s := &playSignals{
		resized:   make(chan os.Signal, 1),
		continued: make(chan os.Signal, 1),
		ending:    make(chan os.Signal, 1),
	}
	signal.Notify(s.ending, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT, syscall.SIGQUIT)
	signal.Notify(s.resized, syscall.SIGWINCH)
	// SIGTSTP itself is left alone: once Go has listened to it, it can't stop the process any more.
	signal.Notify(s.continued, syscall.SIGCONT)
	go func() {
		if _, ok := <-s.ending; ok {
			end()
		}
	}()
	return s
}

func (s *playSignals) stop() {
	signal.Stop(s.ending)
	signal.Stop(s.resized)
	signal.Stop(s.continued)
	close(s.ending)
}
