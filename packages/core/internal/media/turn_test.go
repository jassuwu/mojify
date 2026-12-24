package media

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Which way up a photo goes is read from the file as ffprobe reads it, where ffprobe says it.
func TestTheTurnOfAPhotoInTiles(t *testing.T) {
	file, err := os.ReadFile(filepath.Join("testdata", "turned.heic"))
	if err != nil {
		t.Fatal(err)
	}
	// The photo has two properties that can be made into others of the same size: how bright it gets, and
	// its turn. Now the first is the turn and the second a mirror.
	bright, turn := bytes.Index(file, []byte("clli")), bytes.Index(file, []byte("irot"))
	path := filepath.Join(t.TempDir(), "x.heic")
	for _, c := range []struct {
		turns, mirror byte // 2 for no mirror
		want          string
	}{
		{0, 2, ""}, {1, 2, ",transpose=cclock"}, {2, 2, ",hflip,vflip"}, {3, 2, ",transpose=clock"},
		{0, 0, ",vflip"}, {0, 1, ",hflip"}, {1, 0, ",transpose=cclock_flip"}, {1, 1, ",transpose=clock_flip"},
		{2, 0, ",hflip"}, {2, 1, ",vflip"}, {3, 0, ",transpose=clock_flip"}, {3, 1, ",transpose=cclock_flip"},
	} {
		photo := bytes.Clone(file)
		copy(photo[bright:], []byte{'i', 'r', 'o', 't', c.turns})
		if c.mirror == 2 {
			copy(photo[turn:], "free")
		} else {
			copy(photo[turn:], []byte{'i', 'm', 'i', 'r', c.mirror})
		}
		if err := os.WriteFile(path, photo, 0o644); err != nil {
			t.Fatal(err)
		}
		ours, _ := itemTurn(readMeta(path), 7)
		if got := upright(ours.Matrix); got != c.want {
			t.Errorf("%d turns and mirror %d: %q, want %q", c.turns, c.mirror, got, c.want)
		}
		if _, err := exec.LookPath("ffprobe"); err != nil {
			continue
		}
		out, err := ffprobe(context.Background(), path, "-show_stream_groups")
		if err != nil {
			continue // an old one
		}
		var probe probeJSON
		if err := json.Unmarshal(out, &probe); err != nil || len(probe.Groups) != 1 {
			t.Fatalf("%v: %s", err, out)
		}
		for _, theirs := range probe.Groups[0].SideData {
			if theirs.Matrix != "" && (upright(theirs.Matrix) != c.want || c.mirror == 2 && theirs.Rotation != ours.Rotation && c.turns != 2) {
				t.Errorf("%d turns and mirror %d: ffprobe says %q and %v, we say %q and %v", c.turns, c.mirror,
					upright(theirs.Matrix), theirs.Rotation, c.want, ours.Rotation)
			}
		}
	}
}

// A file that is cut off or made up says nothing, and nothing falls over.
func TestTheTurnOfABrokenPhoto(t *testing.T) {
	path := filepath.Join("testdata", "turned.heic")
	meta := readMeta(path)
	if _, ok := itemTurn(meta, 7); !ok {
		t.Fatal("the photo isn't turned")
	}
	for n := range meta {
		itemTurn(meta[:n], 7)
		for _, b := range []byte{0, 1, 0x7f, 0xff} {
			broken := bytes.Clone(meta)
			broken[n] = b
			itemTurn(broken, 7)
		}
	}
	if _, ok := itemTurn(readMeta(filepath.Join("testdata", "tiles.avif")), 1); ok {
		t.Error("the avif isn't turned, and is said to be")
	}
	if readMeta(filepath.Join(t.TempDir(), "nothing.heic")) != nil {
		t.Error("something was read from nothing")
	}
}
