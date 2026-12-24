package terminal

import (
	"math/bits"
	"sync"

	"github.com/jass/mojify/packages/core/internal/glyph"
	"github.com/jass/mojify/packages/core/internal/render"
)

// Enlarger draws a small frame large: every cell becomes n by n cells in the same two colours, and
// their characters together make the shape of the one. Twice as large, the pieces of an octant are half
// blocks, so any terminal can do that. Letters and emoji can't be enlarged and are repeated.
type Enlarger struct {
	n     int
	draws func(rune) bool
	parts map[rune][]rune
	cells []render.Cell
}

// NewEnlarger makes one for a terminal that has the characters draws says yes to. nil is all of them.
func NewEnlarger(n int, draws func(rune) bool) *Enlarger {
	return &Enlarger{n: n, draws: draws, parts: map[rune][]rune{}}
}

// Enlarge returns the large frame. It is valid until the next call.
func (l *Enlarger) Enlarge(f render.CharacterFrame) render.CharacterFrame {
	n := l.n
	out := render.CharacterFrame{Width: f.Width * n, Height: f.Height * n}
	if size := out.Width * out.Height; cap(l.cells) < size {
		l.cells = make([]render.Cell, size)
	}
	out.Cells = l.cells[:out.Width*out.Height]
	for y := 0; y < f.Height; y++ {
		for x := 0; x < f.Width; x++ {
			c := f.Cells[y*f.Width+x : (y+1)*f.Width]
			at := y*n*out.Width + x*n
			if c[0].Wide && len(c) > 1 {
				for j := 0; j < n; j++ {
					for i := 0; i < 2*n; i++ {
						out.Cells[at+j*out.Width+i] = c[i%2]
					}
				}
				x++
				continue
			}
			parts := l.split(c[0].Ch)
			for j := 0; j < n; j++ {
				row := out.Cells[at+j*out.Width:][:n]
				for i := range row {
					row[i] = c[0]
					row[i].Ch = parts[j*n+i]
				}
			}
		}
	}
	return out
}

// A piece is compared as a grid of this size: halves, thirds, quarters and eighths all fit on it.
const pieceW, pieceH = 8, 24

type piece [pieceW * pieceH / 8]uint8

// split returns the n by n characters that r is made of.
func (l *Enlarger) split(r rune) []rune {
	if p, ok := l.parts[r]; ok {
		return p
	}
	parts := make([]rune, l.n*l.n)
	for i := range parts {
		parts[i] = r
	}
	l.parts[r] = parts
	w, h := pieceW*l.n, pieceH*l.n
	mask := make([]uint8, w*h)
	if r == ' ' || r == 0 || r >= '░' && r <= '▓' || !glyph.Draw(mask, r, w, h) {
		return parts
	}
	for j := 0; j < l.n; j++ {
		for i := 0; i < l.n; i++ {
			want := pieceOf(func(x, y int) uint8 { return mask[(j*pieceH+y)*w+i*pieceW+x] })
			parts[j*l.n+i] = l.closest(want)
		}
	}
	return parts
}

func pieceOf(at func(x, y int) uint8) (p piece) {
	for i := 0; i < pieceW*pieceH; i++ {
		if at(i%pieceW, i/pieceW) >= 128 {
			p[i/8] |= 1 << (i % 8)
		}
	}
	return p
}

type known struct {
	r rune
	p piece
}

// pieces are the characters to build with, the ones with the shortest encoding first.
var pieces = sync.OnceValue(func() (all []known) {
	add := func(r rune) {
		var mask [pieceW * pieceH]uint8
		if r == ' ' || glyph.Draw(mask[:], r, pieceW, pieceH) {
			all = append(all, known{r, pieceOf(func(x, y int) uint8 { return mask[y*pieceW+x] })})
		}
	}
	add(' ')
	add('█')
	for r := '▀'; r <= '▟'; r++ {
		if r != '█' && (r < '░' || r > '▓') {
			add(r)
		}
	}
	for b := 1; b < 63; b++ {
		add(glyph.Sextant(uint8(b)))
	}
	for r := rune(0x1FB82); r <= 0x1FB8B; r++ {
		add(r)
	}
	for b := 1; b < 255; b++ {
		add(glyph.Octant(uint8(b)))
	}
	return all
})

func (l *Enlarger) closest(want piece) rune {
	best, off := ' ', 1<<30
	for _, k := range pieces() {
		if l.draws != nil && !l.draws(k.r) {
			continue
		}
		n := 0
		for i, b := range k.p {
			n += bits.OnesCount8(b ^ want[i])
		}
		if n < off {
			best, off = k.r, n
		}
		if n == 0 {
			break
		}
	}
	return best
}
