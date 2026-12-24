//go:build !(darwin || linux || freebsd || netbsd || openbsd || dragonfly)

package termcaps

import (
	"errors"
	"os"
	"time"
)

type tty struct{}

func openTTY(in, out *os.File) (*tty, error) {
	return nil, errors.New("not supported on this system")
}

func (t *tty) Close() error                                  { return nil }
func (t *tty) Write(p []byte) (int, error)                   { return 0, errTimeout }
func (t *tty) ReadBefore(p []byte, _ time.Time) (int, error) { return 0, errTimeout }
func (t *tty) WindowPixels() (cols, rows, w, h int)          { return 0, 0, 0, 0 }
