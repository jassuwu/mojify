package terminal

import (
	"math/rand"
	"testing"

	"github.com/jass/mojify/packages/core/internal/glyph"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/vt"
)

// A cell made twice as large out of four has to look like the cell, only larger, and where the cell is
// made of halves, quarters or eighths, half blocks have to be enough for that.
func TestEnlargedCellsAreExact(t *testing.T) {
	halves := func(r rune) bool { return r == ' ' || r == '█' || r == '▀' || r == '▄' }
	var octants, others []rune
	for b := 1; b < 255; b++ {
		octants = append(octants, glyph.Octant(uint8(b)))
	}
	for b := 1; b < 63; b++ {
		others = append(others, glyph.Sextant(uint8(b)))
	}
	others = append(others, '▁', '▂', '▃', '▅', '▆', '▇', '▏', '▎', '▍', '▋', '▊', '▉')
	for _, c := range []struct {
		n     int
		runes []rune
		draws func(rune) bool
	}{{2, octants, halves}, {2, others, nil}, {3, octants, nil}, {4, octants, halves}} {
		l := NewEnlarger(c.n, c.draws)
		for _, r := range c.runes {
			const w, h = 24, 48
			want := make([]uint8, w*c.n*h*c.n)
			glyph.Draw(want, r, w*c.n, h*c.n)
			big := l.Enlarge(screenOf(1, 1, shape(r, 0xffffff, 0)))
			if big.Width != c.n || big.Height != c.n {
				t.Fatalf("%dx%d", big.Width, big.Height)
			}
			off := 0
			for j := 0; j < c.n; j++ {
				for i := 0; i < c.n; i++ {
					got := make([]uint8, w*h)
					if ch := big.Cells[j*c.n+i].Ch; ch != ' ' && !glyph.Draw(got, ch, w, h) {
						t.Fatalf("%q isn't a shape", ch)
					}
					for y := 0; y < h; y++ {
						for x := 0; x < w; x++ {
							if (got[y*w+x] > 127) != (want[(j*h+y)*w*c.n+i*w+x] > 127) {
								off++
							}
						}
					}
				}
			}
			if limit := len(want) / 50; off > limit {
				t.Errorf("%c (%U) times %d: %d of %d pixels are wrong", r, r, c.n, off, len(want))
			}
		}
	}
}

func TestLettersAndEmojiAreRepeated(t *testing.T) {
	wide, cont := render.Cell{Ch: '🔥', Wide: true}, render.Cell{Cont: true}
	got := NewEnlarger(2, nil).Enlarge(screenOf(3, 1, shape('g', 0xffffff, 0), wide, cont))
	if got.Width != 6 || got.Height != 2 {
		t.Fatalf("%dx%d", got.Width, got.Height)
	}
	for y := 0; y < 2; y++ {
		row := got.Cells[y*6:][:6]
		if row[0].Ch != 'g' || row[1].Ch != 'g' || row[2] != wide || row[3] != cont || row[4] != wide || row[5] != cont {
			t.Errorf("row %d: %+v", y, row)
		}
	}
}

// Written block by block or row by row, the screen has to show the same, wherever the frame lies.
func TestBlocksShowTheSame(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	runes := []rune{' ', '▀', '▌', '▞', '█', glyph.Octant(77), glyph.Octant(200), glyph.Sextant(9), 'x'}
	for _, c := range []struct{ n, cols, rows, screenCols, screenRows int }{
		{2, 20, 6, 41, 13}, {2, 20, 6, 40, 12}, {3, 7, 4, 23, 13}, {2, 10, 5, 19, 9}, // the last is cut off
	} {
		small := screenOf(c.cols, c.rows, make([]render.Cell, c.cols*c.rows)...)
		l := NewEnlarger(c.n, nil)
		byBlock, byRow := NewEncoder(full, c.screenCols, c.screenRows), NewEncoder(full, c.screenCols, c.screenRows)
		byBlock.SetBlock(c.n)
		a, b := vt.New(c.screenCols, c.screenRows), vt.New(c.screenCols, c.screenRows)
		bytesA, bytesB := 0, 0
		for n := 0; n < 40; n++ {
			for i := range small.Cells {
				if n == 0 || rng.Intn(3) == 0 {
					small.Cells[i] = shape(runes[rng.Intn(len(runes))], uint32(rng.Intn(1<<24)), uint32(rng.Intn(1<<24)))
				}
			}
			var over []Text
			if n%10 > 5 {
				over = []Text{{Row: c.screenRows - 1, S: " paused "}}
			}
			big := l.Enlarge(small)
			p, q := byBlock.Encode(nil, big, over...), byRow.Encode(nil, big, over...)
			bytesA, bytesB = bytesA+len(p), bytesB+len(q)
			_, _ = a.Write(p)
			_, _ = b.Write(q)
			if d := vt.Diff(plainForm(a.Frame()), plainForm(b.Frame())); d != "" {
				t.Fatalf("%+v, frame %d: %s", c, n, d)
			}
		}
		if err := a.Check(); err != nil {
			t.Error(err)
		}
		if bytesA > bytesB*9/10 {
			t.Errorf("%+v: %d bytes by block, %d by row", c, bytesA, bytesB)
		}
	}
}
