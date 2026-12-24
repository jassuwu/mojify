package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jass/mojify/packages/core/internal/vt"
	"github.com/jass/mojify/packages/core/internal/vt/pty"
	"github.com/jass/mojify/packages/core/internal/vt/tape"
)

// record runs a program in a terminal that behaves like who and takes rate kilobytes a second (0: as fast
// as they come), and keeps everything it writes. After limit the program is asked to stop with ctrl-c.
func record(cmd *exec.Cmd, size pty.Size, who *vt.Persona, rate float64, limit time.Duration) (*tape.Tape, string, error) {
	var complaints strings.Builder
	cmd.Stderr = &complaints
	tp := &tape.Tape{Header: tape.Header{Width: size.Cols, Height: size.Rows, Timestamp: time.Now().Unix(), Env: map[string]string{}}}
	for _, e := range who.Env {
		k, v, _ := strings.Cut(e, "=")
		tp.Env[k] = v
	}
	start := time.Now()
	master, err := pty.Start(cmd, size)
	if err != nil {
		return nil, "", err
	}
	defer master.Close()

	var mu sync.Mutex // for the tape
	keep := func(kind byte, data []byte) {
		mu.Lock()
		defer mu.Unlock()
		tp.Chunks = append(tp.Chunks, tape.Chunk{At: time.Since(start), Kind: kind, Data: append([]byte(nil), data...)})
	}

	// Answers come from a terminal of their own, so that working them out doesn't hold up the reading.
	heard := make(chan []byte, 1<<14)
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		term := vt.New(size.Cols, size.Rows)
		term.Persona, term.CellW, term.CellH = who, size.Width/size.Cols, size.Height/size.Rows
		term.Reply = func(b []byte) {
			keep('i', b)
			_, _ = master.Write(b)
		}
		for b := range heard {
			_, _ = term.Write(b)
		}
	}()

	cut := false
	stop := time.AfterFunc(limit, func() {
		cut = true
		keep('i', []byte{3})
		_, _ = master.Write([]byte{3})
	})
	kill := time.AfterFunc(limit+5*time.Second, func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	defer stop.Stop()
	defer kill.Stop()

	buf := make([]byte, 1<<16)
	busy := time.Now()
	for {
		n, err := master.Read(buf)
		if n > 0 {
			if rate > 0 { // the terminal is done with these bytes only after a while, and reads no more until then
				// Sleeping always takes a little too long. Up to 10 ms of that may be caught up.
				if late := time.Now().Add(-10 * time.Millisecond); busy.Before(late) {
					busy = late
				}
				busy = busy.Add(time.Duration(float64(n) / (rate * 1000) * float64(time.Second)))
				time.Sleep(time.Until(busy))
			}
			keep('o', buf[:n])
			heard <- append([]byte(nil), buf[:n]...)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, syscall.EIO) {
				complaints.WriteString(err.Error())
			}
			break
		}
	}
	close(heard)
	<-answered
	err = cmd.Wait()
	if cut {
		fmt.Printf("stopped after %.0f s: it had not finished by itself\n", limit.Seconds())
		err = nil
	}
	return tp, complaints.String(), err
}

// surroundings is the environment for the program: what it needs to find its tools, a home that isn't the
// user's, and what the terminal adds.
func surroundings(home string, who *vt.Persona) []string {
	env := []string{"HOME=" + home}
	for _, k := range []string{"PATH", "TMPDIR", "USER"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return append(env, who.Env...)
}
