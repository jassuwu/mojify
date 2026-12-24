//go:build !(darwin || linux || freebsd || netbsd || openbsd || dragonfly)

package terminal

import (
	"errors"
	"os"
)

// TTY needs a unix terminal. Elsewhere there are no controls, and frames go straight to stdout.
type TTY struct{}

func OpenTTY(in, out *os.File) (*TTY, error) { return nil, errors.New("no terminal control here") }

func (t *TTY) Close()                      {}
func (t *TTY) Events() <-chan Event        { return nil }
func (t *TTY) Size() (cols, rows int)      { return 80, 24 }
func (t *TTY) Start(early []byte) error    { return nil }
func (t *TTY) Watch(pid int)               {}
func (t *TTY) Stop()                       {}
func (t *TTY) Suspend() error              { return nil }
func (t *TTY) Abort()                      {}
func (t *TTY) Write(p []byte) (int, error) { return len(p), nil }
