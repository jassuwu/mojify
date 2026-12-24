package screen

import (
	"math/rand"
	"strings"
	"testing"

	"golang.org/x/image/font/opentype"

	"github.com/jass/mojify/packages/core/internal/exporter/fonts"
	"github.com/jass/mojify/packages/core/internal/glyph"
	"github.com/jass/mojify/packages/core/internal/render"
)

var (
	red  = [3]uint8{200, 0, 0}
	blue = [3]uint8{0, 0, 100}
)

func cell(r rune, fg, bg [3]uint8) render.Cell {
	return render.Cell{Ch: r, HasColor: true, R: fg[0], G: fg[1], B: fg[2], HasBG: true, BR: bg[0], BG: bg[1], BB: bg[2]}
}

func bundled(t testing.TB) *opentype.Font {
	f, err := opentype.Parse(fonts.DefaultTTF())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// picture spells pixels: # red, . blue, _ the screen's background, + the screen's foreground, ? anything else.
func spell(s *Screen, pix []uint8, w int) string {
	names := map[[3]uint8]byte{red: '#', blue: '.', s.Background: '_', s.Foreground: '+'}
	var b strings.Builder
	for i := 0; i < len(pix); i += 3 {
		if i > 0 && i/3%w == 0 {
			b.WriteByte('\n')
		}
		c, ok := names[[3]uint8{pix[i], pix[i+1], pix[i+2]}]
		if !ok {
			c = '?'
		}
		b.WriteByte(c)
	}
	return b.String()
}

func TestDrawGolden(t *testing.T) {
	cases := []struct {
		name  string
		w, h  int
		cells []render.Cell
		want  string
	}{
		{"an octant and its mirror", 4, 4, []render.Cell{cell(glyph.Octant(0b01100001), red, blue), cell(glyph.Octant(0b10010010), red, blue)}, `
##....##
........
..####..
##....##`[1:]},
		{"no colours of its own", 2, 4, []render.Cell{{Ch: '▄'}, {}}, `
____
____
++__
++__`[1:]},
		{"odd width overlaps in the middle", 5, 4, []render.Cell{cell('▌', red, blue), cell('▐', red, blue)}, `
###....###
###....###
###....###
###....###`[1:]},
		{"a letter from the font", 8, 8, []render.Cell{cell('T', red, blue)}, `
######..
#.##.#..
..##....
..##....
..##....
..##....
.####...
........`[1:]},
		{"a covered cell shows its neighbour", 2, 2, []render.Cell{{Ch: '█', Wide: true, HasColor: true, R: 200}, {Cont: true, HasBG: true, BR: 9}}, `
####
####`[1:]},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var f *opentype.Font
			if c.w == 8 {
				f = bundled(t)
			}
			s, err := New(c.w, c.h, f)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(c.name, "covered") {
				s.Emoji = func(r rune, w, h int) []uint8 {
					p := make([]uint8, w*h*4)
					for i := 0; i < len(p); i += 4 {
						p[i], p[i+3] = 200, 255
					}
					return p
				}
			}
			frame := render.CharacterFrame{Width: len(c.cells), Height: 1, Cells: c.cells}
			if got := spell(s, s.Draw(nil, frame), c.w*len(c.cells)); got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

// Drawing in parallel, from kept pictures, must give what the plain rule gives: mix by coverage.
func TestDrawIsCoverageMixed(t *testing.T) {
	for _, size := range [][2]int{{7, 15}, {10, 20}, {17, 33}} {
		s, err := New(size[0], size[1], bundled(t))
		if err != nil {
			t.Fatal(err)
		}
		frame := scene(40, 11)
		for range 2 { // the second time everything is kept
			pix := s.Draw(nil, frame)
			w, _ := s.Size(frame)
			for i, c := range frame.Cells {
				a, _ := s.Coverage(c.Ch, false, false)
				for p, v := range a {
					x, y := i%frame.Width*s.CellW+p%s.CellW, i/frame.Width*s.CellH+p/s.CellW
					o := (y*w + x) * 3
					want := [3]uint8{mix(c.R, c.BR, int(v)), mix(c.G, c.BG, int(v)), mix(c.B, c.BB, int(v))}
					if got := [3]uint8(pix[o : o+3]); got != want {
						t.Fatalf("%v cell %d %q pixel %d: %v, want %v", size, i, c.Ch, p, got, want)
					}
				}
			}
		}
	}
}

func scene(w, h int) render.CharacterFrame {
	rng := rand.New(rand.NewSource(1))
	chars := []rune("aZ@#░▒▓⠿⡇╱╭")
	for i := 0; i < 256; i++ {
		chars = append(chars, glyph.Octant(uint8(i)), glyph.Wedges()[i%44])
	}
	cells := make([]render.Cell, w*h)
	for i := range cells {
		c := func() [3]uint8 { return [3]uint8{uint8(rng.Intn(256)), uint8(rng.Intn(256)), uint8(rng.Intn(256))} }
		cells[i] = cell(chars[rng.Intn(len(chars))], c(), c())
	}
	return render.CharacterFrame{Width: w, Height: h, Cells: cells}
}

func TestContrastFloor(t *testing.T) {
	s, _ := New(2, 2, nil)
	s.MinContrast = 4.5
	dim := cell(glyph.Sextant(5), [3]uint8{60, 60, 60}, [3]uint8{50, 50, 50})
	fg, _ := s.colours(&dim)
	if fg == [3]uint8{60, 60, 60} || contrast(luminance(fg), luminance([3]uint8{50, 50, 50})) < 4.5 {
		t.Errorf("a sextant keeps its colour %v", fg)
	}
	dim.Ch = '▚'
	if fg, _ := s.colours(&dim); fg != [3]uint8{60, 60, 60} {
		t.Errorf("a quadrant is recoloured to %v", fg)
	}
}

func BenchmarkDraw200x56(b *testing.B) {
	s, err := New(16, 34, bundled(b))
	if err != nil {
		b.Fatal(err)
	}
	frame := scene(200, 56)
	dst := s.Draw(nil, frame)
	b.ResetTimer()
	for range b.N {
		dst = s.Draw(dst, frame)
	}
}
