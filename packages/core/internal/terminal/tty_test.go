//go:build darwin || linux

package terminal

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	xterm "golang.org/x/term"

	"github.com/jass/mojify/packages/core/internal/terminal/ptytest"
	"github.com/jass/mojify/packages/core/internal/vt"
)

// TestMain doubles as the program under test, for what can only be seen from outside a process.
func TestMain(m *testing.M) {
	how := os.Getenv("MOJIFY_TTY_TEST")
	if how == "" {
		os.Exit(m.Run())
	}
	tty, err := OpenTTY(os.Stdin, os.Stdout)
	if err != nil {
		panic(err)
	}
	if err := tty.Start(nil); err != nil {
		panic(err)
	}
	fmt.Print("playing")
	switch how {
	case "kill":
		time.Sleep(50 * time.Millisecond)
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
	case "segv", "abrt":
		time.Sleep(50 * time.Millisecond)
		_ = syscall.Kill(os.Getpid(), map[string]syscall.Signal{"segv": syscall.SIGSEGV, "abrt": syscall.SIGABRT}[how])
	case "crash":
		go func() { panic("in a goroutine nobody watches") }()
	case "suspend":
		if err := tty.Suspend(); err != nil {
			panic(err)
		}
		fmt.Print("back again")
		time.Sleep(100 * time.Millisecond)
		tty.Stop()
		return
	}
	time.Sleep(time.Minute)
}

func mode(t *testing.T, term *ptytest.Terminal) string {
	t.Helper()
	s, err := xterm.GetState(int(term.Slave.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(*s)
}

func openTest(t *testing.T, persona string) *ptytest.Terminal {
	t.Helper()
	term, err := ptytest.New(80, 24, persona)
	if err != nil {
		t.Skip("no pty here:", err)
	}
	go term.Serve()
	t.Cleanup(term.Close)
	return term
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("never happened: " + what)
}

// normalScreen reports whether the terminal is as a shell wants it.
func normalScreen(term *ptytest.Terminal) (ok bool) {
	term.Look(func(v *vt.Terminal) {
		_, _, visible, alternate := v.Cursor()
		ok = visible && !alternate && !v.Synchronized()
	})
	return ok
}

func TestTTYGivesBackWhatItTook(t *testing.T) {
	term := openTest(t, "ghostty")
	before := mode(t, term)
	tty, err := OpenTTY(term.Slave, term.Slave)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	for round := 0; round < 2; round++ {
		if err := tty.Start([]byte("x")); err != nil {
			t.Fatal(err)
		}
		if mode(t, term) == before {
			t.Error("not in raw mode")
		}
		if _, err := tty.Write([]byte("hello" + AreYouThere)); err != nil {
			t.Fatal(err)
		}
		term.Type("\x1b[C")
		var got []Event
		for len(got) < 3 {
			select {
			case e := <-tty.Events():
				got = append(got, e)
			case <-time.After(10 * time.Second):
				t.Fatalf("only %v arrived", got)
			}
		}
		if got[0].Rune != 'x' || got[1].Key == got[2].Key {
			t.Errorf("events %v", got)
		}
		tty.Stop()
		if after := mode(t, term); after != before {
			t.Errorf("left the terminal in another mode:\n%s\n%s", before, after)
		}
		eventually(t, "the normal screen", func() bool { return normalScreen(term) })
	}
}

func TestStopDoesNotWaitForAStuckTerminal(t *testing.T) {
	term := openTest(t, "ghostty")
	tty, err := OpenTTY(term.Slave, term.Slave)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	if err := tty.Start(nil); err != nil {
		t.Fatal(err)
	}
	term.Speed(-1)
	done := make(chan error)
	go func() {
		_, err := tty.Write(bytes.Repeat([]byte("\x1b[38;2;1;2;3mx"), 100000))
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	tty.Stop()
	took := time.Since(start)
	if err := <-done; err != ErrAborted {
		t.Errorf("the write ended with %v", err)
	}
	if took > 600*time.Millisecond {
		t.Errorf("stopping took %s", took)
	}
	t.Log("stopping took", took)
	term.Speed(0)
	eventually(t, "the normal screen", func() bool { return normalScreen(term) })
}

// inShell runs this test binary as a job of a shell, as it would be in life: the shell owns the
// terminal, survives its jobs, and notices when one stops.
func inShell(t *testing.T, term *ptytest.Terminal, how, script string) *exec.Cmd {
	t.Helper()
	// Interactive, because otherwise it doesn't look after stopped jobs.
	cmd := exec.Command("/bin/sh", "-i", "-c", script, os.Args[0])
	cmd.Env = append(os.Environ(), "MOJIFY_TTY_TEST="+how, "ENV=", "HISTFILE=")
	if err := term.Start(cmd); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd
}

func shows(term *ptytest.Terminal, text string) (ok bool) {
	term.Look(func(v *vt.Terminal) {
		var b strings.Builder
		for _, c := range v.Frame().Cells {
			b.WriteRune(max(c.Ch, ' '))
		}
		ok = strings.Contains(b.String(), text)
	})
	return ok
}

func TestTerminalComesBackAfterAViolentDeath(t *testing.T) {
	for _, how := range []string{"kill", "crash"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			term := openTest(t, "ghostty")
			before := mode(t, term)
			inShell(t, term, how, `"$0" 2>/dev/null; sleep .5; printf 'job over'; exec sleep 20`)
			eventually(t, "a film", func() bool { return mode(t, term) != before })
			eventually(t, "the shell again", func() bool { return normalScreen(term) && shows(term, "job over") })
			eventually(t, "the old mode", func() bool { return mode(t, term) == before })
		})
	}
}

// zsh keeps the mode it finds when a program ends, so after a crash it has to be right by then and not a
// moment later. The message has to be on the screen that stays.
func TestACrashWaitsForTheRepair(t *testing.T) {
	for how, says := range map[string]string{
		"crash": "panic: in a goroutine nobody watches", "segv": "SIGSEGV: segmentation violation", "abrt": "SIGABRT: abort",
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			term := openTest(t, "ghostty")
			// This shell isn't interactive, so it leaves the terminal alone.
			cmd := exec.Command("/bin/sh", "-c", `for i in 1 2 3; do
				a=$(stty -g); "$0" 2>/dev/null; b=$(stty -g)
				[ "$a" = "$b" ] || { stty "$a"; echo "$i was too late"; exec sleep 20; }
			done; printf 'job over'; exec sleep 20`, os.Args[0])
			cmd.Env = append(os.Environ(), "MOJIFY_TTY_TEST="+how, "ENV=")
			if err := term.Start(cmd); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
			eventually(t, "three crashes", func() bool { return shows(term, "job over") || shows(term, "too late") })
			if shows(term, "too late") {
				t.Error("the terminal wasn't itself yet when the program ended")
			}
			if !shows(term, says) {
				t.Errorf("nobody can read %q", says)
			}
		})
	}
}

func TestSuspendAndComeBack(t *testing.T) {
	t.Parallel()
	term := openTest(t, "ghostty")
	before := mode(t, term)
	inShell(t, term, "suspend", `"$0"; printf 'stopped'; sleep 1; fg >/dev/null; printf 'over'; exec sleep 20`)
	eventually(t, "a stop", func() bool { return normalScreen(term) && shows(term, "stopped") })
	if mode(t, term) != before {
		t.Error("stopped in raw mode")
	}
	eventually(t, "the film again", func() bool { return !normalScreen(term) && shows(term, "back again") })
	eventually(t, "the end", func() bool { return normalScreen(term) && shows(term, "over") })
	eventually(t, "the old mode", func() bool { return mode(t, term) == before })
}
