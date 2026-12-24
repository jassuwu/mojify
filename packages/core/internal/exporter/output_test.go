package exporter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// names are all the files in a folder.
func names(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var list []string
	for _, e := range entries {
		list = append(list, e.Name())
	}
	return strings.Join(list, " ")
}

// Nothing that goes wrong on the way costs the file that was there, whatever is being made.
func TestAFailedExportLeavesTheOldFile(t *testing.T) {
	in := film(t)
	real, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	// An ffmpeg that can read, but runs out of disk half way when it writes.
	tools := t.TempDir()
	write(t, filepath.Join(tools, "ffmpeg"), `#!/bin/sh
case " $* " in *" pipe:0 "*) ;; *) exec '`+real+`' "$@" ;; esac
for to; do :; done
echo half > "$to"
head -c 100000 > /dev/null
echo "Error writing trailer of $to: No space left on device" >&2
exit 1
`, 0o755)
	path := os.Getenv("PATH")
	for _, ext := range OutputExtensions() {
		if ext == ".txt" || ext == ".ansi" { // these are written here
			continue
		}
		dir := t.TempDir()
		out := filepath.Join(dir, "x"+ext)
		write(t, out, "mine", 0o644)
		options := Options{Overwrite: true, Width: 160}

		t.Setenv("PATH", tools+":"+path)
		err := Export(context.Background(), in, out, io.Discard, options)
		t.Setenv("PATH", path)
		if want := "can't write " + out + ". ffmpeg says: Error writing trailer of " + out + ": No space left on device"; err == nil || err.Error() != want {
			t.Errorf("a full disk for %s: %v", ext, err)
		}
		if read(t, out) != "mine" || names(t, dir) != "x"+ext {
			t.Errorf("a full disk for %s left %s", ext, names(t, dir))
		}

		format, _ := ResolveOutputFormat(out)
		if !format.TimeBased {
			continue
		}
		ctx, stop := context.WithCancel(context.Background())
		options.Workers = 1
		err = Export(ctx, in, out, writerFunc(func(p []byte) { stop() }), options) // at the first tenth
		if !errors.Is(err, context.Canceled) {
			t.Errorf("stopping %s: %v", ext, err)
		}
		if read(t, out) != "mine" || names(t, dir) != "x"+ext {
			t.Errorf("stopping %s left %s", ext, names(t, dir))
		}
	}
}

type writerFunc func([]byte)

func (f writerFunc) Write(p []byte) (int, error) { f(p); return len(p), nil }

func TestAnExportTakesThePlaceOfTheOldFile(t *testing.T) {
	in, dir := film(t), t.TempDir()
	options := Options{Overwrite: true, Width: 160}
	export := func(name string) {
		t.Helper()
		if err := Export(context.Background(), in, filepath.Join(dir, name), io.Discard, options); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"x.png", "x.ansi", "x.gif"} {
		write(t, filepath.Join(dir, name), "old", 0o600)
		export(name)
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Size() < 100 || info.Mode().Perm() != 0o600 {
			t.Errorf("%s is now %v, %v", name, info, err)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	// A link stays a link, also one that leads nowhere yet.
	if err := os.Mkdir(filepath.Join(dir, "far"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "far", "there.png"), "old", 0o644)
	for _, name := range []string{"there.png", "new.png"} {
		link := filepath.Join(dir, "link-"+name)
		if err := os.Symlink(filepath.Join("far", name), link); err != nil {
			t.Fatal(err)
		}
		export("link-" + name)
		if to, err := os.Readlink(link); err != nil || to != "far/"+name {
			t.Errorf("the link to %s is gone: %q, %v", name, to, err)
		}
		if info, err := os.Stat(filepath.Join(dir, "far", name)); err != nil || info.Size() < 100 {
			t.Errorf("%s is %v, %v", name, info, err)
		}
	}
	if got := names(t, dir) + " " + names(t, filepath.Join(dir, "far")); got != "far link-new.png link-there.png x.ansi x.gif x.png new.png there.png" {
		t.Errorf("there is now %s", got)
	}
}

func TestExportNeedsPermission(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("everything is allowed")
	}
	in, dir := film(t), t.TempDir()
	options := Options{Overwrite: true, Width: 160}
	out := filepath.Join(dir, "x.png")
	write(t, out, "mine", 0o444)
	err := Export(context.Background(), in, out, io.Discard, options)
	if err == nil || err.Error() != "no permission to write "+out || read(t, out) != "mine" {
		t.Errorf("a file that may only be read: %v", err)
	}

	if err := os.Chmod(out, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	if err := Export(context.Background(), in, out, io.Discard, options); err != nil || len(read(t, out)) < 100 {
		t.Errorf("a file that may be written in a folder that may not: %v", err)
	}
	for _, name := range []string{"new.png", "new.gif", "new.txt"} {
		out := filepath.Join(dir, name)
		if err := Export(context.Background(), in, out, io.Discard, options); err == nil || err.Error() != "no permission to write "+out {
			t.Errorf("%s in a folder that may not be written: %v", name, err)
		}
	}
	if got := names(t, dir); got != "x.png" {
		t.Errorf("there is now %s", got)
	}
}

// An export that was killed can't clear up. The next one with that name does it.
func TestExportClearsAwayWhatAKilledOneLeft(t *testing.T) {
	in, dir := film(t), t.TempDir()
	gone := exec.Command("ffmpeg", "-version")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	if !isDead(gone.Process.Pid) {
		t.Skip("can't tell here")
	}
	pid, own := gone.Process.Pid, os.Getpid()
	for _, name := range []string{
		partName("x.png", pid, 1), partName("x.png", pid, 2),
		partName("x.png", os.Getppid(), 1), partName("x.png", own, 1), partName("y.png", pid, 1),
	} {
		write(t, filepath.Join(dir, name), "half", 0o644)
	}
	write(t, filepath.Join(dir, ".x.mojify-notes.png"), "mine", 0o644)
	if err := Export(context.Background(), in, filepath.Join(dir, "x.png"), io.Discard, Options{Width: 160}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"x.png", ".x.mojify-notes.png", partName("x.png", os.Getppid(), 1), partName("x.png", own, 1), partName("y.png", pid, 1)} {
		if stat(filepath.Join(dir, name)) == nil {
			t.Errorf("%s is gone", name)
		}
	}
	if got := len(strings.Fields(names(t, dir))); got != 5 {
		t.Errorf("there is now %s", names(t, dir))
	}
}

// Names that mean something to ffmpeg mean nothing here.
func TestExportToStrangeNames(t *testing.T) {
	in := film(t)
	before, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(before)
	want := 0
	for _, name := range []string{"%03d.png", "a:b.gif", "-x.jpg", strings.Repeat("ü", 125) + ".gif"} {
		if runtime.GOOS == "windows" {
			break
		}
		want++
		if err := Export(context.Background(), in, name, io.Discard, Options{Width: 160}); err != nil {
			t.Errorf("%s: %v", name, err)
		} else if info, err := os.Lstat(name); err != nil || info.Size() < 100 {
			t.Errorf("%s: %v %v", name, info, err)
		}
	}
	if got := len(strings.Fields(names(t, "."))); got != want {
		t.Errorf("there is now %s", names(t, "."))
	}
}

func TestSomebodyWasFaster(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.png")
	out, err := newOutput(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "theirs", 0o644)
	if err := out.keep(); err == nil || err.Error() != fmt.Sprintf("%s is there already. --overwrite replaces it", path) {
		t.Error(err)
	}
	out.drop()
	if read(t, path) != "theirs" || names(t, dir) != "x.png" {
		t.Errorf("there is now %s", names(t, dir))
	}
}
