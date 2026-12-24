package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The two photos in testdata are 1300 by 600 with four colours, red and green over blue and white, and
// were made with sips, which stores them in six tiles of 512. The heic lies on its side in the file.

func TestAPhotoInTilesIsWhole(t *testing.T) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("no ffprobe")
	}
	for name, want := range map[string]struct {
		width, height int
		colours       string
	}{
		"turned.heic": {600, 1300, "blue red white green"},
		"tiles.avif":  {1300, 600, "red green blue white"},
	} {
		path := filepath.Join("testdata", name)
		info, err := Probe(path)
		if errors.Is(err, ErrOldFFmpeg) {
			t.Skip(err)
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if info.Width != want.width || info.Height != want.height || !info.Still || info.DurationSeconds != 0 {
			t.Errorf("%s is %+v", name, info)
		}
		// All of it, for playing and for exporting.
		film, err := OpenPicture(context.Background(), PictureOptions{Path: path, Info: info, Width: 20, Height: 20, Far: 10})
		if err != nil {
			t.Fatal(err)
		}
		frame, err := film.Read(nil)
		film.Close()
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := corners(frame[:20*20*3], 20, 20); got != want.colours {
			t.Errorf("%s shows %s, want %s", name, got, want.colours)
		}
		if got := corners(frame[20*20*3:], 20, 10); got != want.colours {
			t.Errorf("%s shows %s from afar, want %s", name, got, want.colours)
		}
		raw, err := exec.Command("ffmpeg", ExportDecodeArgsWithOptions(ExportDecodeOptions{Path: path, Width: 20, Height: 20, Exact: true, Tiles: info.Tiles})...).Output()
		if err != nil || len(raw) != 20*20*3 {
			t.Errorf("%s: %d bytes, %v", name, len(raw), err)
			continue
		}
		if got := corners(raw, 20, 20); got != want.colours {
			t.Errorf("%s exports %s, want %s", name, got, want.colours)
		}
		// A part of it is a part of the whole and not of a tile.
		film, err = OpenPicture(context.Background(), PictureOptions{Path: path, Info: info, Width: 20, Height: 20, Area: Area{0.5, 0.5, 0.5, 0.5}})
		if err != nil {
			t.Fatal(err)
		}
		frame, err = film.Read(nil)
		film.Close()
		last := want.colours[strings.LastIndex(want.colours, " ")+1:]
		if got := corners(frame, 20, 20); err != nil || got != strings.Join([]string{last, last, last, last}, " ") {
			t.Errorf("the lower right of %s shows %s, want %s (%v)", name, got, last, err)
		}
	}
}

// corners names the colours near the corners of a picture.
func corners(rgb []byte, width, height int) string {
	var names []string
	for _, at := range [][2]int{{2, 2}, {width - 3, 2}, {2, height - 3}, {width - 3, height - 3}} {
		i := (at[1]*width + at[0]) * 3
		if i+2 >= len(rgb) {
			return "nothing"
		}
		name := "?"
		switch r, g, b := rgb[i] > 200, rgb[i+1] > 200, rgb[i+2] > 200; {
		case r && g && b:
			name = "white"
		case r && !g && !b:
			name = "red"
		case g && !r && !b:
			name = "green"
		case b && !r && !g:
			name = "blue"
		}
		names = append(names, name)
	}
	return strings.Join(names, " ")
}

// An ffprobe from before version 7 doesn't know what a stream group is. A photo in one piece can still be
// shown, of one in tiles there would only be a corner.
func TestPhotoWithAnOldFFprobe(t *testing.T) {
	dir := t.TempDir()
	photo := filepath.Join(dir, "x.heic")
	if err := os.WriteFile(photo, []byte("\x00\x00\x00\x18ftypheic more"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, says string
		want       error
	}{
		{"in one piece", `cat <<'X'
{"streams":[{"index":0,"codec_type":"video","width":400,"height":300,"nb_frames":"1","disposition":{"default":1}}],"format":{"tags":{"major_brand":"heic"}}}
X`, nil},
		{"in tiles", `cat <<'X'
{"streams":[{"index":0,"codec_type":"video","width":512,"height":512,"nb_frames":"1","disposition":{"dependent":1}},{"index":1,"codec_type":"video","width":512,"height":512,"nb_frames":"1","disposition":{"dependent":1}}],"format":{"tags":{"major_brand":"heic"}}}
X`, ErrOldFFmpeg},
		{"that it can't read at all", `echo "moov atom not found" >&2; exit 1`, ErrOldFFmpeg},
	} {
		tools := t.TempDir()
		script := `#!/bin/sh
case "$*" in *stream_groups*) echo "Failed to set value 'x' for option 'show_stream_groups': Option not found" >&2; exit 1 ;; esac
` + c.says + "\n"
		if err := os.WriteFile(filepath.Join(tools, "ffprobe"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("PATH", tools+":"+os.Getenv("PATH"))
			info, err := Probe(photo)
			if !errors.Is(err, c.want) || err == nil && (info.Width != 400 || !info.Still) {
				t.Errorf("%+v, %v", info, err)
			}
		})
	}
}

// Phones put a small copy into the file, and a map of the brightest parts. Neither is the photo.
func TestTheBiggestPictureIsThePhoto(t *testing.T) {
	stream := func(index, width, height int, more string) string {
		b, _ := json.Marshal(map[string]any{"index": index, "codec_type": "video", "width": width, "height": height, "nb_frames": "1"})
		return strings.TrimSuffix(string(b), "}") + `,"disposition":{` + more + `}}`
	}
	info, err := ParseProbeJSON([]byte(`{"streams":[` +
		stream(0, 320, 240, "") + "," + stream(1, 512, 512, `"dependent":1`) + "," + stream(2, 512, 512, `"dependent":1`) + "," +
		stream(3, 512, 512, `"dependent":1`) + `],"stream_groups":[
		{"type":"Tile Grid","components":[{"width":400,"height":300,"subcomponents":[{"stream_index":3}]}]},
		{"type":"Tile Grid","disposition":{"default":1},"components":[{"width":1000,"height":500,"horizontal_offset":4,"vertical_offset":6,
			"subcomponents":[{"stream_index":1},{"stream_index":2,"tile_horizontal_offset":512}]}]}
		],"format":{"tags":{"major_brand":"heic"}}}`))
	if want := "[0:1][0:2]xstack=inputs=2:layout=0_0|512_0,crop=1000:500:4:6"; err != nil || info.Width != 1000 || info.Height != 500 || info.Tiles != want {
		t.Errorf("%+v, %v", info, err)
	}
}

// Turning a picture upright here is the same as letting ffmpeg do it, in all eight ways a photo can lie.
func TestUpright(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	plain, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=64x32", "-frames:v", "1", "-f", "mjpeg", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "x.jpg")
	for way := 1; way <= 8; way++ {
		exif := append([]byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"), byte(way), 0, 0, 0, 0, 0, 0)
		photo := append([]byte{0xff, 0xd8, 0xff, 0xe1}, binary.BigEndian.AppendUint16(nil, uint16(len(exif)+2))...)
		photo = append(append(photo, exif...), plain[2:]...)
		if err := os.WriteFile(path, photo, 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := ffprobe(context.Background(), path, "-show_frames")
		if err != nil {
			t.Fatal(err)
		}
		var probe probeJSON
		if err := json.Unmarshal(out, &probe); err != nil || len(probe.Frames) == 0 {
			t.Fatal(err)
		}
		filter := "null"
		for _, d := range probe.Frames[0].SideData {
			filter += upright(d.Matrix)
		}
		if (filter == "null") != (way == 1) {
			t.Errorf("way %d is turned with %q", way, filter)
		}
		theirs, err1 := exec.Command("ffmpeg", "-v", "error", "-i", path, "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
		ours, err2 := exec.Command("ffmpeg", "-v", "error", "-noautorotate", "-i", path, "-vf", filter, "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
		if err1 != nil || err2 != nil || len(ours) == 0 || !bytes.Equal(ours, theirs) {
			t.Errorf("way %d: %q makes another picture than ffmpeg (%v, %v)", way, filter, err1, err2)
		}
	}
}
