//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package termcaps

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/unix"
	xterm "golang.org/x/term"
)

type tty struct {
	in, out *os.File
	fd      int
	state   *xterm.State
}

func openTTY(in, out *os.File) (*tty, error) {
	if in == nil || out == nil || !xterm.IsTerminal(int(in.Fd())) || !xterm.IsTerminal(int(out.Fd())) {
		return nil, errors.New("not a tty")
	}
	fd := int(in.Fd())
	if fd >= unix.FD_SETSIZE {
		return nil, errors.New("too many open files")
	}
	state, err := xterm.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	return &tty{in: in, out: out, fd: fd, state: state}, nil
}

func (t *tty) Close() error { return xterm.Restore(t.fd, t.state) }

func (t *tty) Write(p []byte) (int, error) { return t.out.Write(p) }

// ReadBefore waits with select, because poll and kqueue don't work on every tty
// on macOS. Nothing keeps reading after it returns, so no later key is lost.
func (t *tty) ReadBefore(p []byte, deadline time.Time) (int, error) {
	for {
		left := time.Until(deadline)
		if left <= 0 {
			return 0, errTimeout
		}
		var set unix.FdSet
		set.Set(t.fd)
		tv := unix.NsecToTimeval(left.Nanoseconds())
		n, err := unix.Select(t.fd+1, &set, nil, nil, &tv)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if n == 0 {
			return 0, errTimeout
		}
		return t.in.Read(p)
	}
}

func (t *tty) WindowPixels() (cols, rows, w, h int) {
	ws, err := unix.IoctlGetWinsize(int(t.out.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0, 0, 0
	}
	return int(ws.Col), int(ws.Row), int(ws.Xpixel), int(ws.Ypixel)
}
