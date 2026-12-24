package media

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseStatus(t *testing.T) {
	for _, tt := range []struct {
		line string
		want float64
		ok   bool
	}{
		{"   3.42 M-A:  0.000 fd=   0 aq=   20KB vq=    0KB sq=    0B ", 3.42, true},
		{"  -0.04 M-A: -0.000 fd=   0 aq=   19KB vq=    0KB sq=    0B ", -0.04, true},
		{"    nan M-A:    nan fd=   0 aq=   20KB vq=    0KB sq=    0B ", 0, false},
		{"    nan    :  0.000 fd=   0 aq=    0KB vq=    0KB sq=    0B ", 0, false},
		{"   1.00 M-V:  0.000 fd=   0 aq=    0KB vq=    0KB sq=    0B ", 0, false},
		{"\x1b[2K", 0, false},
		{"", 0, false},
	} {
		if got, ok := parseStatus([]byte(tt.line)); got != tt.want || ok != tt.ok {
			t.Errorf("%q = %v %v, want %v %v", tt.line, got, ok, tt.want, tt.ok)
		}
	}
}

func TestSoundDecodeStartsExactlyThere(t *testing.T) {
	args := strings.Join(soundDecodeArgs("a film.mp4", 12.5), " ")
	if !strings.Contains(args, "-ss 12.500000 -i a film.mp4") || !strings.Contains(args, "first_pts=0") {
		t.Error(args)
	}
	if args := strings.Join(soundDecodeArgs("a.mp4", 0), " "); strings.Contains(args, "-ss") {
		t.Error(args)
	}
}

// fakeTools puts scripts in front of the real ffmpeg and ffplay.
func fakeTools(t *testing.T, scripts map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":/bin:/usr/bin")
}

func TestSoundReportsWhereItIs(t *testing.T) {
	fakeTools(t, map[string]string{
		"ffmpeg": "exec cat /dev/null",
		"ffplay": `printf '    nan M-A:    nan fd=0 aq=0KB\r   0.00 M-A: 0.000 fd=0 aq=9KB\r' >&2; sleep .05; printf '   0.05 M-A: 0.000 fd=0 aq=9KB\r' >&2`,
	})
	s, err := OpenSound(context.Background(), "film.mp4", 60)
	if err != nil {
		t.Fatal(err)
	}
	s.Play()
	var got []float64
	for p := range s.Positions() {
		got = append(got, p.Seconds)
	}
	if len(got) != 2 || got[0] != 60 || got[1] != 60.05 {
		t.Errorf("positions %v", got)
	}
	if err := s.Err(); err != nil {
		t.Error(err)
	}
}

func TestSoundWaitsForPlay(t *testing.T) {
	fakeTools(t, map[string]string{
		"ffmpeg": "echo sound",
		"ffplay": `read x; [ "$x" = sound ] && printf '   0.00 M-A: 0.000 fd=0 aq=9KB\r' >&2; cat >/dev/null`,
	})
	s, err := OpenSound(context.Background(), "film.mp4", 3)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-s.Positions():
		t.Errorf("already at %v", p)
	case <-time.After(150 * time.Millisecond):
	}
	s.Play()
	s.Play()
	select {
	case p := <-s.Positions():
		if p.Seconds != 3 {
			t.Errorf("begins at %v", p.Seconds)
		}
	case <-time.After(10 * time.Second):
		t.Error("never begins")
	}
	<-s.Done()
}

func TestSoundStopsBeforeItBegan(t *testing.T) {
	fakeTools(t, map[string]string{"ffmpeg": "exec cat /dev/zero", "ffplay": "exec cat >/dev/null"})
	s, err := OpenSound(context.Background(), "film.mp4", 0)
	if err != nil {
		t.Fatal(err)
	}
	s.Stop()
	select {
	case <-s.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("hangs")
	}
}

func TestSoundThatFails(t *testing.T) {
	fakeTools(t, map[string]string{"ffmpeg": "exec cat /dev/zero", "ffplay": "echo 'no audio device' >&2; exit 1"})
	s, err := OpenSound(context.Background(), "film.mp4", 0)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("hangs")
	}
	if err := s.Err(); err == nil || !strings.Contains(err.Error(), "no audio device") {
		t.Errorf("err = %v", err)
	}
}

func TestSoundWithoutFFplay(t *testing.T) {
	fakeTools(t, map[string]string{"ffmpeg": "exit 0"})
	t.Setenv("PATH", t.TempDir())
	if _, err := OpenSound(context.Background(), "film.mp4", 0); err == nil || !strings.Contains(err.Error(), "ffplay isn't installed") {
		t.Errorf("err = %v", err)
	}
}
