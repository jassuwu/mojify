package exporter

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jass/mojify/packages/core/internal/media"
)

// film makes two seconds of film of 640 by 360 at 30 frames a second.
func film(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	path := filepath.Join(t.TempDir(), "film.mp4")
	out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=30:d=2", "-pix_fmt", "yuv420p", path).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return path
}

// An export says what it made and nothing else, and that is what is in the file.
func TestExportSaysWhatItMade(t *testing.T) {
	in, dir := film(t), t.TempDir()
	for name, want := range map[string]string{
		"x.gif":  `^x\.gif: 10%\n(x\.gif, 960x544: \d+%\n)*PATH, 960x544, 2 s, \d+ KB\n$`,
		"x.png":  `^PATH, 960x544, \d+ KB\n$`,
		"x.ansi": `^PATH, 80 columns, 23 rows, \d+ KB\n$`,
	} {
		out := filepath.Join(dir, name)
		var said bytes.Buffer
		if err := Export(context.Background(), in, out, &said, Options{}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want = strings.Replace(want, "PATH", regexp.QuoteMeta(out), 1)
		want = strings.Replace(want, `x\.gif: 10%`, `x\.gif, 960x544: 10%`, 1)
		if !regexp.MustCompile(want).MatchString(said.String()) {
			t.Errorf("%s says %q", name, said.String())
		}
	}
	info, err := media.Probe(filepath.Join(dir, "x.gif"))
	if err != nil || info.Width != 960 || info.Height != 544 || info.DurationSeconds < 1.9 || info.DurationSeconds > 2.1 {
		t.Errorf("the gif is %+v, %v", info, err)
	}
	if info.FrameCount != 30 { // 15 a second
		t.Errorf("the gif has %d frames", info.FrameCount)
	}
}

func TestExportThatCantBe(t *testing.T) {
	in, dir := film(t), t.TempDir()
	there := filepath.Join(dir, "there.mp4")
	if err := os.WriteFile(there, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range []struct {
		name, out string
		ctx       context.Context
		options   Options
		want      string
	}{
		{"it is there", there, context.Background(), Options{}, "is there already. --overwrite replaces it"},
		{"no folder", filepath.Join(dir, "nowhere", "x.gif"), context.Background(), Options{}, "there is no folder "},
		{"onto itself", in, context.Background(), Options{Overwrite: true}, "is the film itself"},
		{"stopped", filepath.Join(dir, "x.mp4"), ctx, Options{}, "canceled"},
		{"after the end", filepath.Join(dir, "x.mp4"), context.Background(), Options{HasAt: true, AtSeconds: 1.999, FPS: 30}, "there is no picture at 0:02"},
		{"a strange bitrate", filepath.Join(dir, "x.webm"), context.Background(), Options{Bitrate: "lots"}, "can't write "},
	} {
		var said bytes.Buffer
		err := Export(c.ctx, in, c.out, &said, c.options)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		} else if strings.Contains(err.Error(), "\n") {
			t.Errorf("%s takes more than a line: %q", c.name, err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "x.*")); len(left) > 0 {
		t.Errorf("half a file is left: %v", left)
	}
	if b, _ := os.ReadFile(there); string(b) != "mine" {
		t.Error("the file that was there is gone")
	}
	if info, err := media.Probe(in); err != nil || info.FrameCount != 60 {
		t.Errorf("the film isn't what it was: %+v %v", info, err)
	}
}

// Sound that ends before the picture, or after it, doesn't change how long the picture is.
func TestExportKeepsAllOfThePicture(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	for _, seconds := range []string{"0.5", "3", "30"} {
		in := filepath.Join(dir, "sound"+seconds+".mp4")
		made, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=24:d=2",
			"-f", "lavfi", "-i", "sine=d="+seconds, "-pix_fmt", "yuv420p", in).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, made)
		}
		for _, name := range []string{"x.mp4", "x.mov", "x.webm"} {
			out := filepath.Join(dir, seconds+name)
			var said bytes.Buffer
			options := Options{Width: 160, HasDuration: true, DurationSeconds: 2}
			if seconds == "0.5" {
				options.DurationSeconds = 60 // more than there is
			}
			if err := Export(context.Background(), in, out, &said, options); err != nil {
				t.Errorf("%s with %s s of sound: %v", name, seconds, err)
				continue
			}
			frames, err := exec.Command("ffprobe", "-v", "error", "-count_packets", "-select_streams", "v:0",
				"-show_entries", "stream=nb_read_packets", "-of", "csv=p=0", out).Output()
			if err != nil || strings.TrimSpace(string(frames)) != "48" {
				t.Errorf("%s with %s s of sound has %s frames, want 48 (%v)", name, seconds, frames, err)
			}
			if info, err := media.Probe(out); err != nil || !info.HasAudio || info.DurationSeconds > 2.2 {
				t.Errorf("%s with %s s of sound is %+v, %v", name, seconds, info, err)
			}
		}
	}
}

// What there is of a broken film is kept, but nobody should think it is all of it.
func TestExportOfAFilmThatBreaksOff(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "whole.mp4")
	// Every picture is a key frame of its own and the index comes first, so half the bytes are half the film.
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=10:d=8",
		"-g", "1", "-pix_fmt", "yuv420p", "-movflags", "+faststart", in).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	film := read(t, in)
	half := filepath.Join(dir, "half.mp4")
	write(t, half, film[:len(film)*5/8], 0o644)
	for _, c := range []struct {
		name        string
		options     Options
		least, most float64 // seconds that come out
		stops       string
	}{
		{"all.gif", Options{}, 4, 6, `^the picture stops at 0:0[45]\. ffmpeg says: .+$`},
		{"end.mp4", Options{HasAt: true, AtSeconds: 3}, 1, 3, `^the picture stops at 0:0[45]\. ffmpeg says: .+$`},
		{"longer.gif", Options{HasAt: true, AtSeconds: 3, HasDuration: true, DurationSeconds: 4}, 1, 3, `^the picture stops at 0:0[45]\. ffmpeg says: .+$`},
		{"before.gif", Options{HasDuration: true, DurationSeconds: 2}, 1.9, 2.1, ""},
	} {
		c.options.Width = 160
		out := filepath.Join(dir, c.name)
		var said bytes.Buffer
		err := Export(context.Background(), half, out, &said, c.options)
		if (err == nil) != (c.stops == "") || err != nil && !regexp.MustCompile(c.stops).MatchString(err.Error()) {
			t.Errorf("%s: %v", c.name, err)
		}
		if info, err := media.Probe(out); err != nil || info.DurationSeconds < c.least || info.DurationSeconds > c.most {
			t.Errorf("%s is %v s long, %v", c.name, info.DurationSeconds, err)
		}
		if !strings.Contains(said.String(), out+", 16") {
			t.Errorf("%s says %q", c.name, said.String())
		}
	}
}
