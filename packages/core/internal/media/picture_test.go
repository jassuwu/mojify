package media

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPictureArgs(t *testing.T) {
	info := Info{Width: 1920, Height: 1080, Rate: Rate{24000, 1001}}
	for _, tt := range []struct {
		name       string
		o          PictureOptions
		has, hasnt string
	}{
		{"from the start", PictureOptions{Path: "a.mp4", Info: info, Width: 400, Height: 224},
			"-i a.mp4 -map 0:0 -an -sn -dn -vf fps=24000/1001:start_time=0,scale=400:224:flags=area+accurate_rnd+full_chroma_int -f rawvideo -pix_fmt rgb24 -", "-ss"},
		{"later", PictureOptions{Path: "a.mp4", Info: info, At: 61.5, Width: 400, Height: 224}, "-ss 61.500000 -i a.mp4", "crop"},
		{"a part", PictureOptions{Path: "a.mp4", Info: info, Area: Area{0.25, 0.5, 0.5, 0.5}, Width: 400, Height: 224},
			"crop=w=iw*0.500000:h=ih*0.500000:x=iw*0.250000:y=ih*0.500000:exact=1,scale=400:224:flags=area+accurate_rnd+full_chroma_int", "bicubic"},
		{"a tiny part", PictureOptions{Path: "a.mp4", Info: info, Area: Area{0, 0, 0.125, 0.125}, Width: 400, Height: 224}, "flags=bicubic+accurate_rnd", "area"},
		{"in a hurry", PictureOptions{Path: "a.mp4", Info: info, Hurry: 1, Width: 4, Height: 4}, "-skip_frame noref", "nokey"},
	} {
		got := strings.Join(PictureArgs(tt.o), " ")
		if !strings.Contains(got, tt.has) || strings.Contains(got, tt.hasnt) {
			t.Errorf("%s: %s", tt.name, got)
		}
	}
}

func TestPlayRate(t *testing.T) {
	for _, tt := range []struct{ avg, base, want Rate }{
		{Rate{24000, 1001}, Rate{24000, 1001}, Rate{24000, 1001}},
		{Rate{2397, 100}, Rate{24, 1}, Rate{24, 1}},          // an average a little off
		{Rate{840, 23}, Rate{60, 1}, Rate{60, 1}},            // uneven: fast enough for its fastest part
		{Rate{18000, 751}, Rate{90000, 1}, Rate{30, 1}},      // nobody knows the base
		{Rate{60000, 1001}, Rate{600, 1}, Rate{60000, 1001}}, // QuickTime's clock is not a rate
		{Rate{120, 1}, Rate{120, 1}, Rate{120, 2}},           // every other frame
		{Rate{144, 1}, Rate{144, 1}, Rate{60, 1}},            //
		{Rate{}, Rate{}, Rate{25, 1}},                        //
		{Rate{25, 1}, Rate{}, Rate{25, 1}},                   //
		{Rate{60000, 1001}, Rate{60000, 1001}, Rate{60000, 1001}},
	} {
		if got := playRate(tt.avg, tt.base); got != tt.want {
			t.Errorf("playRate(%v, %v) = %v, want %v", tt.avg, tt.base, got, tt.want)
		}
	}
}

func TestToneMap(t *testing.T) {
	// 203 nits, plain white, is code 0.5807 in PQ and 0.75 in HLG. 1000 nits is 0.7518 and 1.
	for _, tt := range []struct {
		curve    string
		in       float64
		from, to int
	}{
		{"pq", 0, 0, 0}, {"pq", 0.5807, 225, 245}, {"pq", 0.7518, 253, 255}, {"pq", 1, 255, 255},
		{"pq", 0.4384, 125, 145}, // 50 nits: middle tones keep their light
		{"hlg", 0, 0, 0}, {"hlg", 0.75, 225, 245}, {"hlg", 1, 253, 255},
	} {
		v := uint16(tt.in * 65535)
		src := []byte{byte(v), byte(v >> 8), byte(v), byte(v >> 8), byte(v), byte(v >> 8)}
		var dst [3]byte
		newToneMap(tt.curve).apply(dst[:], src)
		if g := int(dst[1]); g < tt.from || g > tt.to {
			t.Errorf("%s %v = %v, want %d to %d", tt.curve, tt.in, dst, tt.from, tt.to)
		}
		if max(dst[0], dst[1], dst[2])-min(dst[0], dst[1], dst[2]) > 2 {
			t.Errorf("%s grey %v came out as %v", tt.curve, tt.in, dst)
		}
	}
}

// film makes a short test film with ffmpeg.
func film(t *testing.T, name string, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	path := filepath.Join(t.TempDir(), name)
	out, err := exec.Command("ffmpeg", append(append([]string{"-v", "error", "-threads", "1"}, args...), path)...).CombinedOutput()
	if err != nil {
		t.Skipf("ffmpeg can't make %s here: %v %s", name, err, out)
	}
	return path
}

func frames(t *testing.T, o PictureOptions) (out [][]byte) {
	t.Helper()
	p, err := OpenPicture(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for {
		f, err := p.Read(nil)
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
}

const mpeg4 = "mpeg4" // every ffmpeg has it

func TestATurnedFilmStandsUpright(t *testing.T) {
	t.Parallel()
	// Red on the left. Turned a quarter, red is at the top or the bottom, and the film is tall.
	flat := film(t, "flat.mp4", "-f", "lavfi", "-i", "color=blue:s=64x32:r=10:d=0.3,drawbox=w=32:h=32:color=red:t=fill", "-c:v", mpeg4, "-q:v", "2")
	turned := film(t, "turned.mp4", "-display_rotation", "90", "-i", flat, "-c", "copy")
	info, err := Probe(turned)
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 32 || info.Height != 64 {
		t.Fatalf("size %dx%d, want 32x64", info.Width, info.Height)
	}
	f := frames(t, PictureOptions{Path: turned, Info: info, Width: 1, Height: 2})
	if len(f) != 3 {
		t.Fatalf("%d frames, want 3", len(f))
	}
	top, bottom := f[0][:3], f[0][3:]
	if (top[0] > 150) == (bottom[0] > 150) || (top[2] > 150) == (bottom[2] > 150) {
		t.Errorf("top %v, bottom %v", top, bottom)
	}
	// The same through a crop: only the upper half.
	f = frames(t, PictureOptions{Path: turned, Info: info, Area: Area{0, 0, 1, 0.5}, Width: 1, Height: 1})
	if d := int(f[0][0]) - int(top[0]); d > 12 || d < -12 {
		t.Errorf("the upper half is %v, was %v", f[0], top)
	}
}

func TestWidePixels(t *testing.T) {
	t.Parallel()
	info, err := Probe(film(t, "sar.mp4", "-f", "lavfi", "-i", "color=red:s=72x58:r=10:d=0.2", "-vf", "setsar=16/11", "-c:v", mpeg4))
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 105 || info.Height != 58 {
		t.Errorf("size %dx%d, want 105x58", info.Width, info.Height)
	}
}

func TestUnevenFramesComeOutEven(t *testing.T) {
	t.Parallel()
	path := film(t, "vfr.mp4", "-f", "lavfi", "-i", "testsrc2=s=64x32:r=60:d=1", "-vf", "select='if(lt(t,0.5),1,not(mod(n,6)))'", "-fps_mode", "vfr", "-c:v", mpeg4)
	info, err := Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	if r := info.Rate.Float(); r != 60 {
		t.Fatalf("rate %v", r)
	}
	if n := len(frames(t, PictureOptions{Path: path, Info: info, Width: 4, Height: 4})); n < 54 || n > 61 {
		t.Errorf("%d frames, want about 60", n)
	}
	if n := len(frames(t, PictureOptions{Path: path, Info: info, At: 0.25, Width: 4, Height: 4})); n < 39 || n > 46 {
		t.Errorf("%d frames after 0.25 s, want about 45", n)
	}
}

func TestCoverArtIsNotAFilm(t *testing.T) {
	_, err := ParseProbeJSON([]byte(`{"streams":[{"codec_type":"audio"},{"index":1,"codec_type":"video","width":9,"height":9,"avg_frame_rate":"0/0","disposition":{"attached_pic":1}}],"format":{}}`))
	if err == nil || !strings.Contains(err.Error(), "missing video stream") {
		t.Errorf("err = %v", err)
	}
}

func TestPace(t *testing.T) {
	const cs = 0.01
	for _, c := range []struct {
		name    string
		says    Rate // what ffprobe takes for its rate
		lengths []float64
		rate    float64
		seconds float64
	}{
		{"steady", Rate{10, 1}, []float64{10 * cs, 10 * cs, 10 * cs}, 10, 0.3},
		{"steady, fast", Rate{50, 1}, []float64{2 * cs, 2 * cs, 2 * cs, 2 * cs}, 50, 0.08},
		{"steady, not in milliseconds", Rate{30, 1}, []float64{1. / 30, 1. / 30, 1. / 30}, 30, 0.1},
		{"in steps of 50 ms", Rate{10, 1}, []float64{5 * cs, 20 * cs, 10 * cs}, 20, 0.35},
		{"in no steps", Rate{179, 6}, []float64{4 * cs, 50 * cs, 7 * cs, 3 * cs}, 50, 0.64},
		{"slides", Rate{1, 2}, []float64{2, 2, 2}, 16, 6},
	} {
		info := Info{Rate: c.says, Animation: true}
		var starts []float64
		at := 0.0
		for _, l := range c.lengths {
			starts = append(starts, at)
			at += l
		}
		info.pace(starts, c.lengths)
		if math.Abs(info.Rate.Float()-c.rate) > 0.01 || math.Abs(info.DurationSeconds-c.seconds) > 1e-6 || info.FrameCount != len(c.lengths) || info.Still {
			t.Errorf("%s: %+v", c.name, info)
		}
	}
	info := Info{Animation: true}
	if info.pace([]float64{0}, []float64{0.1}); !info.Still || info.Animation {
		t.Errorf("one picture is a photo: %+v", info)
	}
}

// A gif whose pictures stay for 100, 500 and 200 ms has to show them for that long.
func TestUnevenGIF(t *testing.T) {
	path := film(t, "uneven.gif", "-f", "lavfi", "-i", "color=red:s=16x16:r=10:d=0.8", "-vf",
		"drawbox=w=16:h=16:color=lime:t=fill:enable='gte(t,0.1)',drawbox=w=16:h=16:color=blue:t=fill:enable='gte(t,0.6)',mpdecimate", "-fps_mode", "vfr", "-final_delay", "20")
	info, err := Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Animation || info.FrameCount != 3 || math.Abs(info.DurationSeconds-0.8) > 0.001 {
		t.Fatalf("%+v", info)
	}
	for _, from := range []float64{0, 0.3} {
		seen := map[int]float64{}
		for _, f := range frames(t, PictureOptions{Path: path, Info: info, Width: 2, Height: 2, At: from}) {
			strongest := 0
			for c := range f[:3] {
				if f[c] > f[strongest] {
					strongest = c
				}
			}
			seen[strongest] += 1 / info.Rate.Float()
		}
		if want := (map[int]float64{0: max(0, 0.1-from), 1: 0.6 - max(0.1, from), 2: 0.2}); math.Abs(seen[0]-want[0]) > 0.001 || math.Abs(seen[1]-want[1]) > 0.001 || math.Abs(seen[2]-want[2]) > 0.001 {
			t.Errorf("from %v they stay for %v, want %v", from, seen, want)
		}
	}
}

func TestNearAndFar(t *testing.T) {
	path := film(t, "halves.mp4", "-f", "lavfi", "-i", "color=blue:s=64x32:r=10:d=0.3,drawbox=w=32:h=32:color=red:t=fill", "-c:v", mpeg4, "-q:v", "2")
	info, err := Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	got := frames(t, PictureOptions{Path: path, Info: info, Area: Area{0.6, 0, 0.4, 1}, Width: 8, Height: 4, Far: 2})
	if len(got) != 3 || len(got[0]) != 8*6*3 {
		t.Fatalf("%d frames", len(got))
	}
	for i := 0; i < len(got[1]); i += 3 {
		row, col := i/3/8, i/3%8
		red := row >= 4 && col < 4 // near there is only blue, far all of it
		if p := got[1][i : i+3]; red != (p[0] > 150) || red == (p[2] > 150) {
			t.Fatalf("row %d, column %d is %v", row, col, p)
		}
	}
}

func TestPhotoOnABackground(t *testing.T) {
	path := film(t, "clear.png", "-f", "lavfi", "-i", "color=white:s=8x8,format=rgba,geq=r=255:g=0:b=0:a='if(lt(X,4),255,0)'", "-frames:v", "1")
	info, err := Probe(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Still || !info.Clear || info.DurationSeconds != 0 {
		t.Fatalf("%+v", info)
	}
	got := frames(t, PictureOptions{Path: path, Info: info, Width: 2, Height: 1, Behind: [3]uint8{20, 30, 40}})
	if len(got) != 1 {
		t.Fatalf("%d pictures", len(got))
	}
	for i, want := range []int{255, 0, 0, 20, 30, 40} {
		if d := int(got[0][i]) - want; d < -2 || d > 2 {
			t.Errorf("%v", got[0])
			break
		}
	}
}

func TestFilePath(t *testing.T) {
	dir := t.TempDir()
	before, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(before) })
	for _, name := range []string{"a: b.mp4", "-a.mp4", "a.mp4"} {
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]string{
		"a: b.mp4": "./a: b.mp4", "-a.mp4": "./-a.mp4", "a.mp4": "a.mp4",
		"https://example.com/a": "https://example.com/a", dir + "/a: b.mp4": dir + "/a: b.mp4",
	} {
		if got := FilePath(path); got != want {
			t.Errorf("FilePath(%q) = %q, want %q", path, got, want)
		}
	}
}

func BenchmarkToneMap(b *testing.B) {
	src, dst := make([]byte, 400*224*6), make([]byte, 400*224*3)
	for i := range src {
		src[i] = byte(i * 7)
	}
	t := newToneMap("pq")
	for i := 0; i < b.N; i++ {
		t.apply(dst, src)
	}
}
