//go:build darwin || linux

package pty

import (
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestAProgramGetsATerminal(t *testing.T) {
	cmd := exec.Command("sh", "-c", `stty size; [ -t 0 ] && [ -t 1 ] && echo tty; read line; echo "got $line"; trap 'stty size; exit' WINCH; echo ready; while :; do sleep 0.05; done`)
	f, err := Start(cmd, Size{Cols: 93, Rows: 31, Width: 930, Height: 620})
	if err != nil {
		t.Skip(err)
	}
	defer f.Close()
	guard := time.AfterFunc(20*time.Second, func() { _ = cmd.Process.Kill() })
	defer guard.Stop()
	if _, err := io.WriteString(f, "hello\n"); err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	buf := make([]byte, 1024)
	resized := false
	for {
		n, err := f.Read(buf)
		all.Write(buf[:n])
		if !resized && strings.Contains(all.String(), "ready") {
			resized = true
			if err := Resize(f, Size{Cols: 50, Rows: 20}); err != nil {
				t.Fatal(err)
			}
		}
		if err != nil {
			break
		}
	}
	_ = cmd.Wait()
	for _, want := range []string{"31 93", "tty", "got hello", "20 50"} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("no %q in %q", want, all.String())
		}
	}
}
