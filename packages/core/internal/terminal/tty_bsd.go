//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package terminal

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// writeEnd is the descriptor to write to. A macOS pty holds one kilobyte, and waiting for room by hand
// after each costs four times what a blocking write does, so writes block here. Emptying the queue
// frees one that is stuck.
func writeEnd(out *os.File) (fd int, own bool) { return int(out.Fd()), false }

// flush throws away what is queued towards the terminal, or from it.
func flush(fd int, output bool) error {
	which := 1 // FREAD
	if output {
		which = 2 // FWRITE
	}
	return unix.IoctlSetPointerInt(fd, unix.TIOCFLUSH, which)
}

// sttyWords is the terminal's mode in the form `stty` takes back.
func sttyWords(fd int) (string, error) {
	old, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("gfmt1:cflag=%x:iflag=%x:lflag=%x:oflag=%x:", old.Cflag, old.Iflag, old.Lflag, old.Oflag), nil
}

// cooked reports whether the terminal collects whole lines.
func cooked(fd int) bool {
	t, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	return err == nil && t.Lflag&unix.ICANON != 0
}
