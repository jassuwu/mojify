package terminal

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// writeEnd opens the terminal a second time, non-blocking, so that a write can always be given up. The
// flag can't be set on out itself: the shell shares it.
func writeEnd(out *os.File) (fd int, own bool) {
	fd, err := unix.Open(fmt.Sprintf("/proc/self/fd/%d", out.Fd()), unix.O_WRONLY|unix.O_NONBLOCK|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil || fd >= unix.FD_SETSIZE {
		return int(out.Fd()), false
	}
	return fd, true
}

// flush throws away what is queued towards the terminal, or from it.
func flush(fd int, output bool) error {
	which := unix.TCIFLUSH
	if output {
		which = unix.TCOFLUSH
	}
	return unix.IoctlSetInt(fd, unix.TCFLSH, which)
}

// sttyWords is the terminal's mode in the form `stty` takes back.
func sttyWords(fd int) (string, error) {
	old, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return "", err
	}
	words := []string{fmt.Sprintf("%x:%x:%x:%x", old.Iflag, old.Oflag, old.Cflag, old.Lflag)}
	// stty goes by the C library, which has room for 32, and refuses any other number.
	var cc [32]uint8
	copy(cc[:], old.Cc[:])
	for _, c := range cc {
		words = append(words, fmt.Sprintf("%x", c))
	}
	return strings.Join(words, ":"), nil
}

// cooked reports whether the terminal collects whole lines.
func cooked(fd int) bool {
	t, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	return err == nil && t.Lflag&unix.ICANON != 0
}
