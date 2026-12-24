package terminal

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/jass/mojify/packages/core/internal/glyph"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/termcaps"
	"github.com/jass/mojify/packages/core/internal/vt"
)

var full = Features{Colors: termcaps.TrueColor, Sync: true, REP: true}

func screenOf(cols, rows int, cells ...render.Cell) render.CharacterFrame {
	return render.CharacterFrame{Width: cols, Height: rows, Cells: cells}
}

func shape(ch rune, fg, bg uint32) render.Cell {
	return render.Cell{Ch: ch, HasColor: true, R: uint8(fg >> 16), G: uint8(fg >> 8), B: uint8(fg),
		HasBG: true, BR: uint8(bg >> 16), BG: uint8(bg >> 8), BB: uint8(bg)}
}

// plainForm undoes the freedoms the encoder takes: which half of a shape is the foreground, and which
// character a cell of one colour is made of.
func plainForm(f render.CharacterFrame) render.CharacterFrame {
	out := render.CharacterFrame{Width: f.Width, Height: f.Height, Cells: append([]render.Cell(nil), f.Cells...)}
	for i := range out.Cells {
		c := &out.Cells[i]
		if c.Cont || c.Wide || !c.HasColor {
			continue
		}
		fg, bg := [3]uint8{c.R, c.G, c.B}, [3]uint8{c.BR, c.BG, c.BB}
		if c.Ch == '█' {
			*c = render.Cell{Ch: ' ', HasBG: true, BR: fg[0], BG: fg[1], BB: fg[2]}
			continue
		}
		if !c.HasBG {
			continue
		}
		if fg == bg {
			*c = render.Cell{Ch: ' ', HasBG: true, BR: bg[0], BG: bg[1], BB: bg[2]}
			continue
		}
		if inv := inverse(c.Ch); inv != 0 && inv < c.Ch {
			c.Ch = inv
			c.R, c.G, c.B, c.BR, c.BG, c.BB = c.BR, c.BG, c.BB, c.R, c.G, c.B
		}
	}
	return out
}

// centred is what a cols by rows screen should show for f.
func centred(f render.CharacterFrame, cols, rows int) render.CharacterFrame {
	out := render.CharacterFrame{Width: cols, Height: rows, Cells: make([]render.Cell, cols*rows)}
	left, top := max(0, (cols-f.Width)/2), max(0, (rows-f.Height)/2)
	for y := 0; y < min(rows, f.Height); y++ {
		copy(out.Cells[(y+top)*cols+left:(y+top+1)*cols], f.Cells[y*f.Width:(y+1)*f.Width])
	}
	return out
}

func check(t *testing.T, term *vt.Terminal, want render.CharacterFrame) {
	t.Helper()
	cols, rows := term.Size()
	if d := vt.Diff(plainForm(centred(want, cols, rows)), plainForm(term.Frame())); d != "" {
		t.Fatal(d)
	}
	if err := term.Check(); err != nil {
		t.Fatal(err)
	}
}

// randomCell draws from every kind of cell a painter can make, with few colours so that they repeat.
func randomCell(r *rand.Rand, palette []uint32) render.Cell {
	fg, bg := palette[r.Intn(len(palette))], palette[r.Intn(len(palette))]
	switch r.Intn(12) {
	case 0:
		return render.Cell{Ch: ' '}
	case 1:
		return shape(' ', fg, bg)
	case 2:
		return render.Cell{Ch: 'x', HasColor: true, R: uint8(fg >> 16)}
	case 3:
		c := shape('W', fg, bg)
		c.Bold = true
		return c
	case 4:
		return shape('█', fg, bg)
	case 5:
		return shape(glyph.Sextant(uint8(r.Intn(64))), fg, bg)
	case 6:
		return shape(rune(0x2581+r.Intn(0xF)), fg, bg)
	case 7:
		w := glyph.Wedges()
		return shape(w[r.Intn(len(w))], fg, bg)
	case 8:
		return render.Cell{Ch: '▒', HasBG: true, BR: uint8(bg)}
	}
	return shape(glyph.Octant(uint8(r.Intn(256))), fg, bg)
}

// TestWhatIsSentIsWhatShows plays random films to a strict terminal: after every frame it has to show
// exactly that frame, whatever was there before.
func TestWhatIsSentIsWhatShows(t *testing.T) {
	palette := []uint32{0, 0xFFFFFF, 0x102030, 0x99AA07, 0x99AA08, 0xFF0000}
	for _, f := range []Features{
		full,
		{Colors: termcaps.TrueColor},
		{Colors: termcaps.TrueColor, Sync: true, REP: true, Seams: true},
		{Colors: termcaps.TrueColor, REP: true, Draws: func(r rune) bool { return r < 0x2600 }},
	} {
		for _, wides := range []bool{false, true} {
			t.Run(fmt.Sprintf("rep=%v seams=%v wide=%v", f.REP, f.Seams, wides), func(t *testing.T) {
				r := rand.New(rand.NewSource(7))
				cols, rows := 37, 9
				term, enc := vt.New(cols, rows), NewEncoder(f, cols, rows)
				w, h := 31, 9
				frame := render.CharacterFrame{Width: w, Height: h, Cells: make([]render.Cell, w*h)}
				for n := 0; n < 300; n++ {
					// Now and then everything changes, otherwise a few runs.
					runs := 1 + r.Intn(12)
					if n%29 == 0 {
						runs = 400
					}
					for ; runs > 0; runs-- {
						at, c := r.Intn(w*h), randomCell(r, palette)
						for k := 1 + r.Intn(9); k > 0 && at < w*h; k, at = k-1, at+1 {
							frame.Cells[at] = c
						}
					}
					if wides {
						for k := 0; k < 6; k++ {
							at := r.Intn(w*h - 1)
							if at%w < w-1 {
								frame.Cells[at] = render.Cell{Ch: []rune("🎬🌊🔥")[r.Intn(3)], Wide: true}
								frame.Cells[at+1] = render.Cell{Cont: true}
							}
						}
						repairWides(&frame)
					}
					if n%50 == 49 {
						cols, rows = 20+r.Intn(30), 5+r.Intn(8)
						term.Resize(cols, rows)
						enc.Resize(cols, rows)
					}
					sent := frame
					sent.Cells = append([]render.Cell(nil), frame.Cells...)
					if cols < w { // what's cut off may leave half an emoji
						sent = cropped(sent, cols)
					}
					_, _ = term.Write(enc.Encode(nil, sent))
					check(t, term, sent)
					if again := enc.Encode(nil, sent); len(again) != 0 {
						t.Fatalf("the same frame twice sends %q", again)
					}
				}
			})
		}
	}
}

func cropped(f render.CharacterFrame, cols int) render.CharacterFrame {
	out := render.CharacterFrame{Width: cols, Height: f.Height}
	for y := 0; y < f.Height; y++ {
		out.Cells = append(out.Cells, f.Cells[y*f.Width:y*f.Width+cols]...)
	}
	repairWides(&out)
	return out
}

// repairWides turns halves without a partner into spaces.
func repairWides(f *render.CharacterFrame) {
	for i := range f.Cells {
		c := &f.Cells[i]
		last := i%f.Width == f.Width-1
		if c.Wide && (last || !f.Cells[i+1].Cont) || c.Cont && (i%f.Width == 0 || !f.Cells[i-1].Wide) {
			*c = render.Cell{Ch: ' '}
		}
	}
}

func TestColoursThatAreSetAreKept(t *testing.T) {
	a, b, c := uint32(0x111213), uint32(0x212223), uint32(0x313233)
	upper, lower := glyph.Octant(0b1110), glyph.Octant(0xFF^0b1110)
	enc := NewEncoder(Features{Colors: termcaps.TrueColor}, 3, 1)
	got := string(enc.Encode(nil, screenOf(3, 1, shape(upper, a, b), shape(upper, b, a), shape(upper, b, c))))
	want := clearScreen + "\x1b[38;2;17;18;19;48;2;33;34;35m" + string(upper) + string(lower) + "\x1b[38;2;49;50;51m" + string(lower)
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestSmallSavings(t *testing.T) {
	flat := func(c uint32, n int) []render.Cell {
		out := make([]render.Cell, n)
		for i := range out {
			out[i] = shape(' ', 0, c)
		}
		return out
	}
	dots := func(n int) []render.Cell {
		out := make([]render.Cell, n)
		for i := range out {
			out[i] = render.Cell{Ch: '.'}
		}
		return out
	}
	with := func(cells []render.Cell, at int, c render.Cell) []render.Cell {
		out := append([]render.Cell(nil), cells...)
		out[at] = c
		return out
	}
	tests := []struct {
		name          string
		features      Features
		before, after []render.Cell
		want          string
	}{
		{"a flat run is one space, repeated", full, dots(40), flat(0xFF, 40),
			"\x1b[H\x1b[48;2;0;0;255m \x1b[39b"},
		{"without repeat it is spaces", Features{Colors: termcaps.TrueColor}, dots(8), flat(0xFF, 8),
			"\x1b[H\x1b[48;2;0;0;255m" + strings.Repeat(" ", 8)},
		{"two characters aren't worth repeating", full, dots(3), flat(0xFF, 3), "\x1b[H\x1b[48;2;0;0;255m   "},
		{"close changes are joined", Features{}, dots(12), with(with(dots(12), 3, render.Cell{Ch: 'a'}), 6, render.Cell{Ch: 'b'}),
			"\x1b[1;4Ha..b"},
		{"far ones are jumped to", Features{}, dots(12), with(with(dots(12), 0, render.Cell{Ch: 'a'}), 9, render.Cell{Ch: 'b'}),
			"\x1b[Ha\x1b[8Cb"},
		{"256 colours", Features{Colors: termcaps.Colors256}, dots(1), flat(0xFF0000, 1), "\x1b[H\x1b[48;5;196m "},
		{"16 colours", Features{Colors: termcaps.Colors16}, dots(1), flat(0xFF0000, 1), "\x1b[H\x1b[101m "},
		{"none", Features{}, dots(1), []render.Cell{shape('a', 1, 2)}, "\x1b[Ha"},
	}
	for _, tt := range tests {
		enc := NewEncoder(tt.features, len(tt.before), 1)
		enc.Encode(nil, screenOf(len(tt.before), 1, tt.before...))
		got := string(enc.Encode(nil, screenOf(len(tt.after), 1, tt.after...)))
		got = strings.TrimSuffix(strings.TrimPrefix(got, BeginSynchronizedUpdate), EndSynchronizedUpdate)
		if got != tt.want {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
}

func TestTolerance(t *testing.T) {
	enc := NewEncoder(full, 4, 1)
	at := func(v uint32) render.CharacterFrame {
		return screenOf(4, 1, shape('▌', v, 0), shape('▌', v, 0), shape(' ', 0, v), shape('▐', 0, v))
	}
	enc.Encode(nil, at(0x808080))
	enc.SetTolerance(5)
	for _, v := range []uint32{0x818181, 0x838383, 0x858585} {
		if got := enc.Encode(nil, at(v)); len(got) != 0 {
			t.Errorf("%06x sent %q", v, got)
		}
	}
	// The difference is taken from what is on the screen, so it can't creep.
	if got := enc.Encode(nil, at(0x868686)); len(got) == 0 {
		t.Error("a difference of 6 was kept back")
	}
	enc.SetTolerance(0)
	if got := enc.Encode(nil, at(0x878787)); len(got) == 0 {
		t.Error("exact again, but a difference of 1 was kept back")
	}
}

func TestLinesOverThePicture(t *testing.T) {
	dot := render.Cell{Ch: '.'}
	frame := screenOf(6, 2, dot, dot, dot, dot, dot, dot, dot, render.Cell{Ch: '🎬', Wide: true}, render.Cell{Cont: true}, dot, dot, dot)
	term, enc := vt.New(6, 2), NewEncoder(full, 6, 2)
	_, _ = term.Write(enc.Encode(nil, frame, Text{Row: 1, S: "hi"}))
	var got strings.Builder
	for _, c := range term.Frame().Cells {
		if c.Ch == 0 {
			c.Ch = ' '
		}
		got.WriteRune(c.Ch)
	}
	if got.String() != "......hi ..." {
		t.Errorf("%q", got.String())
	}
	_, _ = term.Write(enc.Encode(nil, frame))
	check(t, term, frame)
}

func TestInversesFitTogether(t *testing.T) {
	const w, h = 24, 48 // divides by everything, so no pixel is shared
	pairs := 0
	for r := rune(0x2580); r < 0x1FC00; r++ {
		inv := inverse(r)
		if inv == 0 {
			continue
		}
		pairs++
		if inverse(inv) != r {
			t.Errorf("%U -> %U -> %U", r, inv, inverse(inv))
		}
		a, b := make([]uint8, w*h), make([]uint8, w*h)
		glyph.Draw(a, r, w, h)
		glyph.Draw(b, inv, w, h)
		for i := range a {
			if s := int(a[i]) + int(b[i]); s < 225 || s > 285 {
				t.Errorf("%U and %U don't fill the cell: %d at %d", r, inv, s, i)
				break
			}
		}
	}
	if pairs < 300 {
		t.Errorf("only %d characters have an inverse", pairs)
	}
	t.Log(pairs, "characters have an inverse")
}

func TestPaletteCells(t *testing.T) {
	cell := func(fi, bi uint8) render.Cell {
		return render.Cell{Ch: 'x', HasColor: true, HasBG: true, Indexed: true, FI: fi, BI: bi, R: 9, BR: 8}
	}
	for _, tc := range []struct {
		name   string
		colors termcaps.Depth
		cells  []render.Cell
		want   string
	}{
		{"cube and greys", termcaps.Colors256, []render.Cell{cell(196, 232)}, "\x1b[38;5;196;48;5;232mx"},
		{"in 24 bits too", termcaps.TrueColor, []render.Cell{cell(196, 232)}, "\x1b[38;5;196;48;5;232mx"},
		{"sixteen", termcaps.Colors16, []render.Cell{cell(3, 4)}, "\x1b[33;44mx"},
		{"black is a colour", termcaps.Colors16, []render.Cell{cell(0, 1)}, "\x1b[30;41mx"},
		{"the linux console stays bold after 90 to 97", termcaps.Colors16, []render.Cell{cell(9, 0), cell(1, 0)}, "\x1b[91;40mx\x1b[22;31mx"},
		{"no colours", termcaps.Mono, []render.Cell{cell(9, 2)}, "x"},
	} {
		e := NewEncoder(Features{Colors: tc.colors}, len(tc.cells), 1)
		e.Encode(nil, render.CharacterFrame{})
		if got := string(e.Encode(nil, render.CharacterFrame{Width: len(tc.cells), Height: 1, Cells: tc.cells})); strings.TrimPrefix(got, "\x1b[H") != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestNearest256(t *testing.T) {
	palette := vt.XtermPalette()
	r := rand.New(rand.NewSource(1))
	for i := 16; i < 256; i++ {
		c := palette[i]
		if got := palette[nearest256(c[0], c[1], c[2])]; got != c {
			t.Errorf("palette entry %d %v became %v", i, c, got)
		}
	}
	for n := 0; n < 5000; n++ {
		c := [3]uint8{uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(r.Intn(256))}
		got := palette[nearest256(c[0], c[1], c[2])]
		best := 1 << 30
		for _, p := range palette[16:] {
			best = min(best, distance(c[0], c[1], c[2], int(p[0]), int(p[1]), int(p[2])))
		}
		if d := distance(c[0], c[1], c[2], int(got[0]), int(got[1]), int(got[2])); d > best+best/2+600 {
			t.Errorf("%v became %v at %d, the best is %d", c, got, d, best)
		}
	}
}

func BenchmarkEncode(b *testing.B) {
	r := rand.New(rand.NewSource(3))
	const w, h = 200, 56
	frames := make([]render.CharacterFrame, 8)
	for i := range frames {
		cells := make([]render.Cell, w*h)
		for k := range cells {
			cells[k] = shape(glyph.Octant(uint8(r.Intn(256))), uint32(r.Intn(1<<24)), uint32(r.Intn(1<<24)))
		}
		frames[i] = screenOf(w, h, cells...)
	}
	enc := NewEncoder(full, w, h)
	var buf []byte
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf = enc.Encode(buf[:0], frames[i%len(frames)])
	}
	b.SetBytes(int64(len(buf)))
}
