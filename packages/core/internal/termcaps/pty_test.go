//go:build darwin || linux

package termcaps

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	xterm "golang.org/x/term"
)

// serve lets a fakeTerm play the terminal on the master side of a pty.
func serve(t *testing.T, term *fakeTerm, delay time.Duration, keys string) (slave *os.File, name string) {
	t.Helper()
	master, slave, err := openPTY()
	if err != nil {
		t.Skip("no pty here:", err)
	}
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 100, Row: 30, Xpixel: 1000, Ypixel: 600}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { slave.Close(); master.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			if err != nil {
				return
			}
			if answer := term.feed(buf[:n]); answer != "" {
				time.Sleep(delay)
				_, _ = master.WriteString(keys + answer)
				keys = ""
			}
		}
	}()
	return slave, slave.Name()
}

func TestProbeOnRealTTY(t *testing.T) {
	tty, _ := serve(t, modern("ghostty 1.4.0"), 5*time.Millisecond, "q")
	before, err := xterm.GetState(int(tty.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	c, keys := Probe(tty, tty, env("TERM", "xterm-ghostty"), 5*time.Second)
	took := time.Since(start)
	if c.Cells() != "octants" || c.Colors != TrueColor || !c.Sync || !c.REP || c.CellW != 9 || c.CellH != 18 {
		t.Errorf("%+v", c)
	}
	if string(keys) != "q" {
		t.Errorf("keys = %q", keys)
	}
	if took > 2*time.Second {
		t.Errorf("took %s: it waited for the timeout, not for the last answer", took)
	}
	after, err := xterm.GetState(int(tty.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(before) != fmt.Sprint(after) {
		t.Error("left the tty in a different mode")
	}
}

func TestProbeOnSilentTTY(t *testing.T) {
	tty, _ := serve(t, &fakeTerm{mute: true}, 0, "")
	start := time.Now()
	c, _ := Probe(tty, tty, env("COLORTERM", "truecolor"), 0)
	took := time.Since(start)
	if c.Cells() != "quadrants" || c.CellW != 10 || c.CellH != 20 {
		t.Errorf("%+v", c)
	}
	if took < localTimeout || took > 4*localTimeout {
		t.Errorf("gave up after %s, want about %s", took, localTimeout)
	}
}

func TestProbeOverSlowSSH(t *testing.T) {
	tty, _ := serve(t, modern("kitty(0.51.1)"), 400*time.Millisecond, "")
	c, _ := Probe(tty, tty, env("SSH_CONNECTION", "a 1 b 2"), 0)
	if c.Name != "kitty" || c.Cells() != "octants" || !c.Remote {
		t.Errorf("%+v", c)
	}
}

// TestInRealTmux runs the probe in a pane of a real tmux server on a private
// socket, first with nobody attached, then with a fake ghostty attached.
func TestInRealTmux(t *testing.T) {
	bin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("no tmux")
	}
	socket := fmt.Sprintf("mojify-caps-%d", os.Getpid())
	clean := append(os.Environ(), "TMUX=", "TMUX_PANE=", "LANG=en_US.UTF-8", "LC_ALL=")
	tmux := func(args ...string) *exec.Cmd {
		cmd := exec.Command(bin, append([]string{"-L", socket, "-f", "/dev/null"}, args...)...)
		cmd.Env = clean
		return cmd
	}
	defer func() {
		// tmux leaves the socket file behind when its server goes.
		path, err := tmux("display-message", "-p", "#{socket_path}").Output()
		_ = tmux("kill-server").Run()
		if err == nil {
			_ = os.Remove(strings.TrimSpace(string(path)))
		}
	}()

	dir := t.TempDir()
	if out, err := tmux("new-session", "-d", "-x", "100", "-y", "30", "sleep 60").CombinedOutput(); err != nil {
		t.Skipf("tmux won't start: %v %s", err, out)
	}
	probe := func(name string) (c Caps) {
		t.Helper()
		file := filepath.Join(dir, name)
		cmd := fmt.Sprintf("MOJIFY_CAPS_OUT='%s' MOJIFY_CELLS= MOJIFY_COLORS= NO_COLOR= '%s'", file, os.Args[0])
		if out, err := tmux("new-window", cmd).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		for i := 0; i < 100; i++ {
			if data, err := os.ReadFile(file); err == nil && json.Unmarshal(data, &c) == nil {
				t.Logf("%s: %q %s, %s, %s\n%s", name, c.Name, c.Version, c.Sets, c.Colors, strings.Join(c.Why, "\n"))
				return c
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("no answer from inside tmux")
		return c
	}

	c := probe("detached")
	if c.Multiplexer != "tmux" || c.Cells() != "quadrants" || c.Colors != Colors256 {
		t.Errorf("detached: %+v", c)
	}

	ghostty := modern("ghostty 1.4.0")
	_, name := serve(t, ghostty, 0, "")
	attach := tmux("attach")
	// tmux wants a real controlling terminal, so it opens the pty itself.
	tty, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	attach.Stdin, attach.Stdout, attach.Stderr = tty, tty, tty
	attach.Env = append(clean, "TERM=xterm-256color")
	attach.SysProcAttr = &unix.SysProcAttr{Setsid: true, Setctty: true}
	if err := attach.Start(); err != nil {
		t.Skip("tmux attach:", err)
	}
	defer func() { _ = attach.Process.Kill(); _ = attach.Wait() }()
	for i := 0; i < 60; i++ {
		out, _ := tmux("list-clients", "-F", "#{client_termtype}").Output()
		if strings.Contains(string(out), "ghostty") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Only a newer tmux knows by itself that ghostty has all colours.
	colors := Colors256
	if out, _ := tmux("list-clients", "-F", "#{client_termfeatures}").Output(); strings.Contains(string(out), "RGB") {
		colors = TrueColor
	}
	c = probe("attached")
	if c.Name != "ghostty" || c.Version != "1.4.0" || c.Cells() != "octants" || c.Colors != colors || c.Multiplexer != "tmux" {
		t.Errorf("attached: %+v", c)
	}
}

func TestMain(m *testing.M) {
	// Inside tmux the test binary is the program under test.
	if file := os.Getenv("MOJIFY_CAPS_OUT"); file != "" {
		c, _ := Probe(os.Stdin, os.Stdout, os.Getenv, 0)
		data, _ := json.Marshal(c)
		if err := os.WriteFile(file+".tmp", data, 0o600); err == nil {
			_ = os.Rename(file+".tmp", file)
		}
		return
	}
	os.Exit(m.Run())
}
