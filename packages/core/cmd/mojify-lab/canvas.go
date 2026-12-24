package main

import (
	"math"
	"sync"

	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/screen"
)

// canvas is a picture in packed RGB that others are pasted onto.
type canvas struct {
	w, h int
	pix  []uint8
}

const (
	labelW, labelH = 9, 19 // cells of the lettering
	bar            = labelH + 7
)

var paper = [3]uint8{24, 24, 26}

func newCanvas(w, h int) *canvas {
	c := &canvas{w, h, make([]uint8, w*h*3)}
	for i := range c.pix {
		c.pix[i] = paper[i%3]
	}
	return c
}

func (c *canvas) paste(x, y int, pix []uint8, w, h int) {
	for row := range min(h, c.h-y) {
		copy(c.pix[((y+row)*c.w+x)*3:], pix[row*w*3:(row*w+min(w, c.w-x))*3])
	}
}

// lettering is the lab's own terminal, borrowed to write labels.
var lettering = sync.OnceValues(func() (*screen.Screen, error) {
	s, err := newScreen(options{cellW: labelW, cellH: labelH})
	if err == nil {
		s.Background = paper
	}
	return s, err
})

// write puts one line of text at x, y, cut off where the canvas or room (in pixels) ends.
func (c *canvas) write(x, y, room int, text string, colour [3]uint8) error {
	s, err := lettering()
	if err != nil {
		return err
	}
	letters := []rune(text)
	letters = letters[:max(0, min(len(letters), min(room, c.w-x)/labelW))]
	if len(letters) == 0 {
		return nil
	}
	f := render.CharacterFrame{Width: len(letters), Height: 1}
	for _, r := range letters {
		f.Cells = append(f.Cells, render.Cell{Ch: r, HasColor: true, R: colour[0], G: colour[1], B: colour[2]})
	}
	c.paste(x, y, s.Draw(nil, f), len(letters)*labelW, labelH)
	return nil
}

// part is a piece of a picture, in shares of its width and height.
type part struct{ x, y, w, h float64 }

var whole = part{0, 0, 1, 1}

// resize shows a part of a picture at w by h pixels. Smaller, it averages light, as seeing it from farther
// away does. Larger, it shows the pixels as squares, or smoothly for a film, which has no squares.
func resize(pix []uint8, pw, ph int, p part, w, h int, smooth bool) []uint8 {
	out := make([]uint8, w*h*3)
	x0, y0 := p.x*float64(pw), p.y*float64(ph)
	sx, sy := p.w*float64(pw)/float64(w), p.h*float64(ph)/float64(h)
	across, down := weights(w, pw, x0, sx, smooth), weights(h, ph, y0, sy, smooth)
	line := make([]float32, w*3)
	rows := map[int][]float32{} // source rows already squeezed across
	for y, vs := range down {
		clear(line)
		for r := range rows {
			if r < vs.from {
				delete(rows, r)
			}
		}
		for j, v := range vs.share {
			row := rows[vs.from+j]
			if row == nil {
				row = make([]float32, w*3)
				src := pix[(vs.from+j)*pw*3 : (vs.from+j+1)*pw*3]
				for x, us := range across {
					for i, u := range us.share {
						for c := range 3 {
							row[x*3+c] += u * light[src[(us.from+i)*3+c]]
						}
					}
				}
				rows[vs.from+j] = row
			}
			for i := range line {
				line[i] += v * row[i]
			}
		}
		for i, v := range line {
			out[y*w*3+i] = dark(v)
		}
	}
	return out
}

type span struct {
	from  int
	share []float32
}

func weights(n, limit int, start, step float64, smooth bool) []span {
	out := make([]span, n)
	for i := range out {
		a, b := start+float64(i)*step, start+float64(i+1)*step
		if smooth && step < 1 { // a tent one source pixel wide
			mid := (a + b) / 2
			a, b = mid-0.5, mid+0.5
		} else if step < 1 {
			a = math.Floor((a + b) / 2)
			b = a + 1
		}
		a, b = min(max(a, 0), float64(limit)-1e-6), min(max(b, 1e-6), float64(limit))
		from, to := int(a), min(limit, int(math.Ceil(b)))
		s := span{from: from}
		for j := from; j < to; j++ {
			s.share = append(s.share, float32((min(b, float64(j+1))-max(a, float64(j)))/(b-a)))
		}
		out[i] = s
	}
	return out
}

// light is sRGB decoded, dark puts it back.
var light = func() (t [256]float32) {
	for i := range t {
		v := float64(i) / 255
		if v <= 0.04045 {
			v /= 12.92
		} else {
			v = math.Pow((v+0.055)/1.055, 2.4)
		}
		t[i] = float32(v)
	}
	return t
}()

var darkTable = func() (t [4096]uint8) {
	for i := range t {
		v := float64(i) / 4095
		v *= v // finer steps in the dark
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		t[i] = uint8(math.Round(255 * v))
	}
	return t
}()

func dark(v float32) uint8 {
	return darkTable[int(math.Sqrt(float64(min(1, max(0, v))))*4095+0.5)]
}
