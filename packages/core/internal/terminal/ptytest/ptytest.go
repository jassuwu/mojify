//go:build darwin || linux

// Package ptytest runs a program in a pseudo-terminal of its own, with an emulator on the other end
// that reads as fast, or as slowly, as it is told to.
package ptytest

import (
	"os"
	"os/exec"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jass/mojify/packages/core/internal/vt"
)

// Terminal is one pseudo-terminal and the screen behind it.
type Terminal struct {
	Master, Slave *os.File

	mu    sync.Mutex // guards everything below
	vt    *vt.Terminal
	total int64
	rate  int  // bytes a second, 0 for as fast as it goes
	hold  bool // reads nothing at all, like a terminal after ctrl-s

	// OnRead sees all output as it is read.
	OnRead func(p []byte, at time.Time)
}

// New opens a terminal of the given size. persona names one of vt.Personas and decides what it answers.
func New(cols, rows int, persona string) (*Terminal, error) {
	p, err := vt.PersonaByName(persona)
	if err != nil {
		return nil, err
	}
	master, slave, err := open()
	if err != nil {
		return nil, err
	}
	t := &Terminal{Master: master, Slave: slave, vt: vt.New(cols, rows)}
	t.vt.Persona = p
	replies := make(chan []byte, 1024)
	t.vt.Reply = func(b []byte) { replies <- append([]byte(nil), b...) }
	go func() {
		for b := range replies {
			_, _ = master.Write(b)
		}
	}()
	return t, t.Resize(cols, rows)
}

// Resize changes the window, which tells the program with SIGWINCH.
func (t *Terminal) Resize(cols, rows int) error {
	t.mu.Lock()
	t.vt.Resize(cols, rows)
	t.mu.Unlock()
	return unix.IoctlSetWinsize(int(t.Slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: uint16(cols), Row: uint16(rows)})
}

// Env is the environment the persona gives its programs.
func (t *Terminal) Env() []string { return t.vt.Persona.Env }

// Start runs cmd with this as its controlling terminal.
func (t *Terminal) Start(cmd *exec.Cmd) error {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = t.Slave, t.Slave, t.Slave
	cmd.SysProcAttr = &unix.SysProcAttr{Setsid: true, Setctty: true}
	return cmd.Start()
}

// Speed limits how many bytes a second are read from now on. 0 removes the limit, -1 stops reading.
func (t *Terminal) Speed(rate int) {
	t.mu.Lock()
	t.rate, t.hold = max(0, rate), rate < 0
	t.mu.Unlock()
}

// Type sends keys.
func (t *Terminal) Type(s string) { _, _ = t.Master.WriteString(s) }

// Total is how many bytes have been read.
func (t *Terminal) Total() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.total
}

// Look calls f with the emulator, which stands still meanwhile.
func (t *Terminal) Look(f func(*vt.Terminal)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f(t.vt)
}

// Serve reads and answers until the terminal is closed. Run it in a goroutine.
func (t *Terminal) Serve() {
	buf := make([]byte, 64<<10)
	next := time.Now()
	for {
		t.mu.Lock()
		rate, hold := t.rate, t.hold
		t.mu.Unlock()
		if hold {
			time.Sleep(2 * time.Millisecond)
			next = time.Now()
			continue
		}
		p := buf
		if rate > 0 { // small bites, evenly spaced
			p = buf[:min(len(buf), max(256, rate/200))]
		}
		n, err := t.Master.Read(p)
		if n > 0 {
			now := time.Now()
			t.mu.Lock()
			t.total += int64(n)
			_, _ = t.vt.Write(p[:n])
			if t.OnRead != nil {
				t.OnRead(p[:n], now)
			}
			t.mu.Unlock()
			if rate > 0 {
				if next.Before(now.Add(-50 * time.Millisecond)) {
					next = now
				}
				next = next.Add(time.Duration(n) * time.Second / time.Duration(rate))
				time.Sleep(time.Until(next))
			}
		}
		if err != nil {
			return
		}
	}
}

// Close ends it.
func (t *Terminal) Close() { t.Slave.Close(); t.Master.Close() }
