// recover reads the characters back out of the site's own clips, for the site to play them as text.
//
// The clips are what is left of those films: mojify's exports, scaled down to 900 pixels and packed as
// h264. A character says how bright its cell was, and is drawn in the cell's colour, so the two have to
// agree, and that is enough to tell them apart although they are five and a half pixels wide.
//
// Tried on films whose characters are known, packed the same way, it gets 95.9% of the red eye right and
// 99.95% of the food. What it misses in the eye is nearly all edges too dark to see: of the characters
// with a brightness of 40 or more, of 255, 99.6% are right.
//
// apps/site/scripts/prepare-assets.sh runs it. The folder starts with _ to stay out of go build ./...
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/jass/mojify/packages/core/internal/exporter"
	"github.com/jass/mojify/packages/core/internal/exporter/fonts"
	"github.com/jass/mojify/packages/core/internal/render"
)

const bg = 8.0

var cols, rows, W, H int

var (
	defaultRamp = []rune(" .;coPO?#@")
	edges       = []rune("|/-\\")
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

// scaled draws frames through the exporter and the same scaler the clips went through.
func scaled(cells []render.CharacterFrame) []byte {
	face, err := fonts.DefaultFace()
	check(err)
	r := exporter.NewRasterizer(face)
	r.Background.R, r.Background.G, r.Background.B = 0, 0, 0
	layout := exporter.Layout{OutputWidth: cols * 8, OutputHeight: rows * 8, CellWidth: 8, CellHeight: 8, Grid: render.Grid{Cols: cols, Rows: rows}}
	cmd := exec.Command("ffmpeg", "-v", "error", "-threads", "2", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", fmt.Sprintf("%dx%d", cols*8, rows*8), "-r", "60", "-i", "-",
		"-vf", fmt.Sprintf("scale=%d:%d:flags=lanczos,format=gray", W, H), "-f", "rawvideo", "-")
	in, err := cmd.StdinPipe()
	check(err)
	cmd.Stderr = os.Stderr
	go func() {
		for _, f := range cells {
			rgb, err := r.Rasterize(f, layout)
			check(err)
			_, err = in.Write(rgb)
			check(err)
		}
		in.Close()
	}()
	out, err := cmd.Output()
	check(err)
	return out
}

const pad = 2

type window struct{ x0, y0, x1, y1 int }

func win(cx, cy int) window {
	w := window{cx*W/cols - pad, cy*H/rows - pad, ((cx+1)*W+cols-1)/cols + pad, ((cy+1)*H+rows-1)/rows + pad}
	w.x0, w.y0, w.x1, w.y1 = max(0, w.x0), max(0, w.y0), min(W, w.x1), min(H, w.y1)
	return w
}

// sheets draws every character in every cell, a third of the columns and rows at a time so that no two touch.
func sheets(chars []rune) [][][]float32 { // [phase][char][pixel]
	var in []render.CharacterFrame
	for p := 0; p < 9; p++ {
		for _, ch := range chars {
			f := render.CharacterFrame{Width: cols, Height: rows, Cells: make([]render.Cell, cols*rows)}
			for i := range f.Cells {
				f.Cells[i].Ch = ' '
				if (i%cols)%3 == p%3 && (i/cols)%3 == p/3 {
					f.Cells[i].Ch = ch
				}
			}
			in = append(in, f)
		}
	}
	raw := scaled(in)
	out := make([][][]float32, 9)
	for p := range out {
		out[p] = make([][]float32, len(chars))
		for c := range chars {
			at := (p*len(chars) + c) * W * H
			px := make([]float32, W*H)
			for i := range px {
				px[i] = float32(raw[at+i]) / 255
			}
			out[p][c] = px
		}
	}
	return out
}

func half(px []float32) []float32 { // what a colour plane at half the size sees of it
	out := make([]float32, W/2*H/2)
	for y := 0; y < H/2; y++ {
		for x := 0; x < W/2; x++ {
			i := y*2*W + x*2
			out[y*W/2+x] = (px[i] + px[i+1] + px[i+W] + px[i+W+1]) / 4
		}
	}
	return out
}

type clip struct {
	r   io.Reader
	raw []byte
	y   []float32
	uv  [2][]float32
}

func open(path string) *clip {
	cmd := exec.Command("ffmpeg", "-v", "error", "-threads", "1", "-i", path, "-fps_mode", "passthrough", "-f", "rawvideo", "-pix_fmt", "yuv420p", "-")
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	check(err)
	check(cmd.Start())
	c := &clip{r: bufio.NewReaderSize(out, 1<<20), raw: make([]byte, W*H*3/2), y: make([]float32, W*H)}
	c.uv[0], c.uv[1] = make([]float32, W*H/4), make([]float32, W*H/4)
	return c
}

func (c *clip) next() bool {
	_, err := io.ReadFull(c.r, c.raw)
	if err == io.EOF {
		return false
	}
	check(err)
	for i := range c.y {
		c.y[i] = (float32(c.raw[i])-16)*255/219 - bg
	}
	for k := 0; k < 2; k++ {
		for i := range c.uv[k] {
			c.uv[k][i] = (float32(c.raw[W*H+k*W*H/4+i]) - 128) * 255 / 224
		}
	}
	return true
}

// cell is what was found in one place: a character of the ramp or an edge, and the colour it is drawn in.
type cell struct {
	g uint8
	c [3]float32 // y, u, v
}

const (
	slack    = 5 // the clips were gifs once, with 256 colours
	faintest = 9 // an edge that is less bright than this over the background isn't one
)

// read finds the character of every cell, and its colour, going over the picture until nothing changes. A
// character of the ramp only fits if it is as bright as the cells mojify uses it for.
func read(c *clip, sh, small [][][]float32) []cell {
	left := append([]float32{}, c.y...)
	uv := [2][]float32{append([]float32{}, c.uv[0]...), append([]float32{}, c.uv[1]...)}
	got := make([]cell, cols*rows)
	put := func(i int, by float32) {
		if got[i].g == 0 {
			return
		}
		cx, cy := i%cols, i/cols
		p := cx%3 + cy%3*3
		w := win(cx, cy)
		t, th, v := sh[p][got[i].g], small[p][got[i].g], got[i].c
		for yy := w.y0; yy < w.y1; yy++ {
			for xx := w.x0; xx < w.x1; xx++ {
				left[yy*W+xx] += by * (v[0] - bg) * t[yy*W+xx]
			}
		}
		for yy := w.y0 / 2; yy < w.y1/2; yy++ {
			for xx := w.x0 / 2; xx < w.x1/2; xx++ {
				k := yy*W/2 + xx
				uv[0][k] += by * v[1] * th[k]
				uv[1][k] += by * v[2] * th[k]
			}
		}
	}
	for pass := 0; pass < 12; pass++ {
		changed := 0
		for i := range got {
			cx, cy := i%cols, i/cols
			p := cx%3 + cy%3*3
			w := win(cx, cy)
			put(i, 1)
			var none float32
			for yy := w.y0; yy < w.y1; yy++ {
				for xx := w.x0; xx < w.x1; xx++ {
					none += left[yy*W+xx] * left[yy*W+xx]
				}
			}
			best, bestE := cell{}, none
			for g := 1; g < len(sh[0]); g++ {
				t := sh[p][g]
				var num, den float32
				for yy := w.y0; yy < w.y1; yy++ {
					for xx := w.x0; xx < w.x1; xx++ {
						num += left[yy*W+xx] * t[yy*W+xx]
						den += t[yy*W+xx] * t[yy*W+xx]
					}
				}
				amp := float64(num / den)
				lo, hi := float64(faintest), 255-bg
				if g < 10 {
					lo, hi = lumaOf((float64(g)-0.5)/9)-bg-slack, lumaOf((float64(g)+0.5)/9)-bg+slack
				}
				if g >= 10 && amp < lo {
					continue
				}
				amp = min(hi, max(lo, amp))
				// |left - amp t|² without going over the window again
				e := none - 2*float32(amp)*num + float32(amp*amp)*den
				if g >= 10 {
					e += 150 // what a pixel or two of noise explains just as well
				}
				if e < bestE {
					best, bestE = cell{g: uint8(g), c: [3]float32{float32(amp + bg)}}, e
				}
			}
			if best.g != 0 {
				th := small[p][best.g]
				var u, v, d float32
				for yy := w.y0 / 2; yy < w.y1/2; yy++ {
					for xx := w.x0 / 2; xx < w.x1/2; xx++ {
						k := yy*W/2 + xx
						u += uv[0][k] * th[k]
						v += uv[1][k] * th[k]
						d += th[k] * th[k]
					}
				}
				best.c[1], best.c[2] = u/(d+0.02), v/(d+0.02)
			}
			if best.g != got[i].g {
				changed++
			}
			got[i] = best
			put(i, -1)
		}
		if changed == 0 && pass > 3 {
			break
		}
	}
	return got
}

func atoi(s string) int {
	n, err := strconv.Atoi(s)
	check(err)
	return n
}

func main() {
	if len(os.Args) != 7 {
		fmt.Fprintln(os.Stderr, "recover clip.mp4 COLSxROWS WIDTHxHEIGHT pictures fps out.film")
		os.Exit(2)
	}
	grid, size := strings.Split(os.Args[2], "x"), strings.Split(os.Args[3], "x")
	cols, rows, W, H = atoi(grid[0]), atoi(grid[1]), atoi(size[0]), atoi(size[1])
	pictures, fps := atoi(os.Args[4]), atoi(os.Args[5])
	sh := sheets(append(append([]rune{}, defaultRamp...), edges...))
	small := make([][][]float32, len(sh))
	for p := range sh {
		small[p] = make([][]float32, len(sh[p]))
		for c := range sh[p] {
			small[p][c] = half(sh[p][c])
		}
	}
	results := make([][]cell, pictures)
	sem := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for f, cc := range load(os.Args[1], pictures) {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			results[f] = read(cc, sh, small)
		}()
	}
	wg.Wait()
	check(os.WriteFile(os.Args[6], pack(results, fps), 0o644))
}

// load gives the film's own pictures. A clip that shows some of them two or three times, because it was a
// gif with 60 frames a second, has them averaged, which takes out some of what the packing did.
func load(path string, pictures int) []*clip {
	c := open(path)
	var all []*clip
	for c.next() {
		cc := &clip{y: append([]float32{}, c.y...)}
		cc.uv[0], cc.uv[1] = append([]float32{}, c.uv[0]...), append([]float32{}, c.uv[1]...)
		all = append(all, cc)
	}
	if len(all) == pictures {
		return all
	}
	change := make([]float64, len(all)+1)
	for i := 1; i < len(all); i++ {
		for k, v := range all[i].y {
			d := float64(v - all[i-1].y[k])
			change[i] += d * d
		}
	}
	starts := make([]int, pictures+1)
	for p := 1; p < pictures; p++ {
		at := float64(p*len(all)) / float64(pictures)
		lo, hi := int(math.Floor(at)), int(math.Ceil(at))
		starts[p] = lo
		if change[hi] > change[lo] {
			starts[p] = hi
		}
	}
	starts[pictures] = len(all)
	var out []*clip
	for p := 0; p < pictures; p++ {
		sum := all[starts[p]]
		n := float32(starts[p+1] - starts[p])
		for _, planes := range [][3]int{{0}, {1}, {2}} {
			at := func(c *clip) []float32 {
				if planes[0] == 0 {
					return c.y
				}
				return c.uv[planes[0]-1]
			}
			to := at(sum)
			for f := starts[p] + 1; f < starts[p+1]; f++ {
				for k, v := range at(all[f]) {
					to[k] += v
				}
			}
			for k := range to {
				to[k] /= n
			}
		}
		out = append(out, sum)
	}
	return out
}

// hold is how far a colour has to move before it counts as another colour and not as noise.
const hold = 12

// pack writes the film: gzip over u16 columns, rows, pictures and pictures a second,
// and five lists one after the other, each with its length in front: how many cells to skip to the next
// one that changed, the character it has now, and how far its red, green and blue are from what the same
// cell had before. A picture's end is a skip over the rest of it.
func pack(film [][]cell, fps int) []byte {
	was := make([]cell8, cols*rows)
	var lists [5][]byte
	for _, f := range film {
		skip := 0
		for i, c := range f {
			now := cell8{g: c.g}
			if c.g != 0 {
				now.rgb = [3]uint8{even(c.c[0] + 1.402*c.c[2]), even(c.c[0] - 0.344136*c.c[1] - 0.714136*c.c[2]), even(c.c[0] + 1.772*c.c[1])}
				if was[i].g == c.g && near(was[i].rgb, now.rgb) {
					now = was[i]
				}
			} else {
				now.rgb = was[i].rgb // nothing to see, and this packs best
			}
			if now == was[i] {
				skip++
				continue
			}
			lists[0] = binary.AppendUvarint(lists[0], uint64(skip))
			lists[1] = append(lists[1], now.g)
			for k := range now.rgb {
				lists[2+k] = append(lists[2+k], now.rgb[k]-was[i].rgb[k])
			}
			skip = 0
			was[i] = now
		}
		lists[0] = binary.AppendUvarint(lists[0], uint64(skip))
	}
	var b bytes.Buffer
	z, err := gzip.NewWriterLevel(&b, gzip.BestCompression)
	check(err)
	check(binary.Write(z, binary.LittleEndian, []uint16{uint16(cols), uint16(rows), uint16(len(film)), uint16(fps)}))
	for _, l := range lists {
		check(binary.Write(z, binary.LittleEndian, uint32(len(l))))
		_, err := z.Write(l)
		check(err)
	}
	check(z.Close())
	return b.Bytes()
}

type cell8 struct {
	g   uint8
	rgb [3]uint8
}

// even keeps a colour to steps of 4, which nobody sees and which halves the file.
func even(v float32) uint8 { return uint8(min(252, max(0, math.Round(float64(v)/4)*4))) }

func near(a, b [3]uint8) bool {
	for k := range a {
		if d := int(a[k]) - int(b[k]); d > hold || d < -hold {
			return false
		}
	}
	return true
}

// norm is mojify's curve: how far up the ramp a brightness is.
func norm(l float64) float64 {
	n := l / 255
	if n < 0.5 {
		return 0.5 * math.Pow(n*2, 4)
	}
	return 1 - 0.5*math.Pow((1-n)*2, 4)
}

// lumaOf turns the curve round.
func lumaOf(n float64) float64 {
	n = min(1, max(0, n))
	if n < 0.5 {
		return 255 * math.Pow(n*2, 0.25) / 2
	}
	return 255 * (1 - math.Pow((1-n)*2, 0.25)/2)
}
