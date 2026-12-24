//go:build darwin || linux

// Package pty runs a program in a terminal that is us.
package pty

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

// Size is a terminal's size in cells, and in pixels for programs that ask.
type Size struct{ Cols, Rows, Width, Height int }

func (s Size) win() *unix.Winsize {
	return &unix.Winsize{Col: uint16(s.Cols), Row: uint16(s.Rows), Xpixel: uint16(s.Width), Ypixel: uint16(s.Height)}
}

// Start runs cmd with a terminal of its own as standard input and output, and as standard error unless
// that is already set. Read what it writes from the returned file, and write what is typed to it. When the
// program ends, reading gives io.EOF or, on linux, EIO.
func Start(cmd *exec.Cmd, size Size) (*os.File, error) {
	master, slave, err := open()
	if err != nil {
		return nil, err
	}
	defer slave.Close()
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, size.win()); err != nil {
		master.Close()
		return nil, err
	}
	cmd.Stdin, cmd.Stdout = slave, slave
	if cmd.Stderr == nil {
		cmd.Stderr = slave
	}
	// A session of its own, whose terminal is the program's standard input.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		master.Close()
		return nil, err
	}
	return master, nil
}

// Resize changes the terminal's size. The program is told with SIGWINCH.
func Resize(master *os.File, size Size) error {
	return unix.IoctlSetWinsize(int(master.Fd()), unix.TIOCSWINSZ, size.win())
}
