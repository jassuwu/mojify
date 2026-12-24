package vt

import (
	"bytes"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/jass/mojify/packages/core/internal/glyph"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/terminal"
)

// text shows a screen as lines: wide characters take their two columns, empty cells are dots.
func text(t *Terminal) string {
	f := t.Frame()
	var b strings.Builder
	for y := 0; y < f.Height; y++ {
		if y > 0 {
			b.WriteByte('/')
		}
		for _, c := range f.Cells[y*f.Width : (y+1)*f.Width] {
			switch {
			case c.Cont:
			case c.Ch == 0:
				b.WriteByte('.')
			default:
				b.WriteRune(c.Ch)
			}
		}
	}
	return b.String()
}

func TestSequencesMoveAndErase(t *testing.T) {
	cases := []struct {
		name, in, want string
		x, y           int
	}{
		{"text", "ab", "ab.../...../.....", 2, 0},
		{"new line", "ab\r\nc", "ab.../c..../.....", 1, 1},
		{"line feed keeps the column", "ab\nc", "ab.../..c../.....", 3, 1},
		{"wrap waits", "abcde", "abcde/...../.....", 4, 0},
		{"wrap", "abcdef", "abcde/f..../.....", 1, 1},
		{"return cancels the wrap", "abcde\rX", "Xbcde/...../.....", 1, 0},
		{"new line after a full line", "abcde\r\nf", "abcde/f..../.....", 1, 1},
		{"moving cancels the wrap", "abcde\x1b[Cf", "abcdf/...../.....", 4, 0},
		{"no wrap", "\x1b[?7labcdefg", "abcdg/...../.....", 4, 0},
		{"scroll", "a\r\nb\r\nc\r\nd", "b..../c..../d....", 1, 2},
		{"wrap at the end scrolls", "\x1b[3;5Hab", "...../....a/b....", 1, 2},
		{"position", "\x1b[2;3Hx", "...../..x../.....", 3, 1},
		{"position, row only", "\x1b[2Hx", "...../x..../.....", 1, 1},
		{"position, column only", "\x1b[;3Hx", "..x../...../.....", 3, 0},
		{"position with f", "\x1b[2;3fx", "...../..x../.....", 3, 1},
		{"forward", "a\x1b[2Cb", "a..b./...../.....", 4, 0},
		{"back", "abc\x1b[2DX", "aXc../...../.....", 2, 0},
		{"column", "abc\x1b[GX\x1b[4GY", "XbcY./...../.....", 4, 0},
		{"row", "a\x1b[3dX", "a..../...../.X...", 2, 2},
		{"down and up", "a\x1b[2Bb\x1b[Ac", "a..../..c../.b...", 3, 1},
		{"next line", "a\x1b[Eb", "a..../b..../.....", 1, 1},
		{"tab", "a\tb", "a...b/...../.....", 4, 0},
		{"erase to the end", "abcde\r\nfg\x1b[1;3H\x1b[J", "ab.../...../.....", 2, 0},
		{"erase to the start", "abcde\r\nfgh\x1b[2;2H\x1b[1J", "...../..h../.....", 1, 1},
		{"erase everything", "abc\x1b[2J", "...../...../.....", 3, 0},
		{"erase to the end of the line", "abcd\x1b[2G\x1b[K", "a..../...../.....", 1, 0},
		{"erase to the start of the line", "abcd\x1b[2G\x1b[1K", "..cd./...../.....", 1, 0},
		{"erase the line", "abcd\x1b[2G\x1b[2K", "...../...../.....", 1, 0},
		{"erase characters", "abcde\x1b[2G\x1b[2X", "a..de/...../.....", 1, 0},
		{"erase characters stops at the edge", "abcde\r\nf\x1b[1;4H\x1b[9X", "abc../f..../.....", 3, 0},
		{"repeat", "a\x1b[2b", "aaa../...../.....", 3, 0},
		{"repeat wraps", "abc\x1b[3b", "abccc/c..../.....", 1, 1},
		{"repeat a block", "▀\x1b[3b", "▀▀▀▀./...../.....", 4, 0},
		{"delete characters", "abcde\x1b[2G\x1b[2P", "ade../...../.....", 1, 0},
		{"insert characters", "abcde\x1b[2G\x1b[2@", "a..bc/...../.....", 1, 0},
		{"delete lines", "a\r\nb\r\nc\x1b[1;1H\x1b[M", "b..../c..../.....", 0, 0},
		{"insert lines", "a\r\nb\r\nc\x1b[2;1H\x1b[L", "a..../...../b....", 0, 1},
		{"scroll region", "a\r\nb\r\nc\x1b[1;2r\x1b[2;1H\n", "b..../...../c....", 0, 1},
		{"save and restore", "a\x1b7\x1b[3;3Hb\x1b8c", "ac.../...../..b..", 2, 0},
		{"alternate screen", "a\x1b[?1049h\x1b[Hb\x1b[?1049lc", "ac.../...../.....", 2, 0},
		{"wide", "猫a", "猫a../...../.....", 3, 0},
		{"wide at the edge", "abcd猫", "abcd./猫.../.....", 2, 1},
		{"narrow over the left half", "猫\x1b[Ga", "a..../...../.....", 1, 0},
		{"narrow over the right half", "猫\x1b[2Ga", ".a.../...../.....", 2, 0},
		{"wide over two halves", "猫猫\x1b[2G犬", ".犬../...../.....", 3, 0},
		{"wide over wide", "猫\x1b[G犬", "犬.../...../.....", 2, 0},
		{"title and links are silent", "\x1b]0;mojify\x07a\x1b]8;;http://x\x1b\\b", "ab.../...../.....", 2, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, split := range []bool{false, true} {
				vt := New(5, 3)
				if split { // a sequence may arrive in pieces
					for i := range len(c.in) {
						_, _ = vt.WriteString(c.in[i : i+1])
					}
				} else {
					_, _ = vt.WriteString(c.in)
				}
				x, y, _, _ := vt.Cursor()
				if got := text(vt); got != c.want || x != c.x || y != c.y {
					t.Errorf("split %v: %q\n got %s at %d,%d\nwant %s at %d,%d", split, c.in, got, x, y, c.want, c.x, c.y)
				}
				if err := vt.Check(Risky); err != nil {
					t.Error(err)
				}
			}
		})
	}
}

func TestStyles(t *testing.T) {
	rgb := func(fg, bg [3]uint8) render.Cell {
		return render.Cell{Ch: 'x', HasColor: true, R: fg[0], G: fg[1], B: fg[2], HasBG: true, BR: bg[0], BG: bg[1], BB: bg[2]}
	}
	cases := []struct {
		in   string
		want render.Cell
	}{
		{"\x1b[38;2;1;2;3;48;2;4;5;6m", rgb([3]uint8{1, 2, 3}, [3]uint8{4, 5, 6})},
		{"\x1b[38:2:1:2:3;48:2::4:5:6m", rgb([3]uint8{1, 2, 3}, [3]uint8{4, 5, 6})},
		{"\x1b[38;5;196;48;5;232m", rgb([3]uint8{255, 0, 0}, [3]uint8{8, 8, 8})},
		{"\x1b[38:5:21;48:5:16m", rgb([3]uint8{0, 0, 255}, [3]uint8{0, 0, 0})},
		{"\x1b[31;44m", rgb([3]uint8{205, 0, 0}, [3]uint8{0, 0, 238})},
		{"\x1b[97;100m", rgb([3]uint8{255, 255, 255}, [3]uint8{127, 127, 127})},
		{"\x1b[38;2;1;2;3;48;2;4;5;6;7m", rgb([3]uint8{4, 5, 6}, [3]uint8{1, 2, 3})},
		{"\x1b[7m", rgb([3]uint8{12, 12, 12}, [3]uint8{230, 230, 230})},
		{"\x1b[7;27;1m", render.Cell{Ch: 'x', Bold: true}},
		{"\x1b[1;22;31;39;41;49m", render.Cell{Ch: 'x'}},
		{"\x1b[1;31m\x1b[m", render.Cell{Ch: 'x'}},
		{"\x1b[1;31m\x1b[0;1m", render.Cell{Ch: 'x', Bold: true}},
	}
	for _, c := range cases {
		vt := New(3, 1)
		_, _ = vt.WriteString(c.in + "x")
		if got := vt.Frame().Cells[0]; got != c.want {
			t.Errorf("%q: %+v, want %+v", c.in, got, c.want)
		}
		if err := vt.Check(); err != nil {
			t.Errorf("%q: %v", c.in, err)
		}
	}
	vt := New(3, 1)
	_, _ = vt.WriteString("\x1b[41;1mab\x1b[1;1H\x1b[K")
	if got := vt.Frame().Cells[2]; got != (render.Cell{HasBG: true, BR: 205}) {
		t.Errorf("erasing keeps the background and nothing else, got %+v", got)
	}
}

func TestProblemsAreReported(t *testing.T) {
	cases := []struct {
		in   string
		kind Kind
	}{
		{"\x1b[38;2;1;2m", Malformed},
		{"\x1b[38;2;1;2;300m", Malformed},
		{"\x1b[38;5m", Malformed},
		{"\x1b[48;7;1m", Malformed},
		{"\x1b[38;2;;2;3m", Malformed},
		{"\x1b[1\x1b[2;2H", Malformed},
		{"\x1b[1;2;3H", Malformed},
		{"\x1b[?2026", Malformed}, // cut off by the end
		{"\x1b[?2026h", Malformed},
		{"a\xff", Malformed},
		{"\xe2\x96a", Malformed},
		{"\x01", Malformed},
		{"\x1b[?9999h", Unknown},
		{"\x1b[5y", Unknown},
		{"\x1b[73m", Unknown},
		{"\x1bPq#0\x1b\\", Unknown},
		{"\x1b_Gf=24;AAAA\x1b\\", Unknown},
		{"\x1b[4mx", Lost},
		{"e\u0301", Lost},
		{"\x1b[9;9H", Risky},
		{"\x1b[7C", Risky},
		{"\x1b[31mx\x1b[0m\x1b[2b", Risky},
		{"\x1b[2b", Risky},
		{"猫\x1b[Ga", Risky},
		{"\x1b[?2026h\x1b[?2026h\x1b[?2026l", Risky},
	}
	for _, c := range cases {
		vt := New(5, 3)
		_, _ = vt.WriteString(c.in)
		vt.Finish()
		p := vt.Problems()
		if len(p) != 1 || p[0].Kind != c.kind {
			t.Errorf("%q: %v, want one %s problem", c.in, p, c.kind)
		}
	}
}

func TestFramesEndWithTheUpdate(t *testing.T) {
	vt := New(3, 1)
	var got []string
	vt.OnFrame = func(f render.CharacterFrame) { got = append(got, string(f.Cells[0].Ch)) }
	_, _ = vt.WriteString("\x1b[?2026ha\x1b[?2026l\x1b[H\x1b[?2026hb")
	if len(got) != 1 || !vt.Synchronized() {
		t.Fatalf("frames %q, synchronized %v", got, vt.Synchronized())
	}
	_, _ = vt.WriteString("\x1b[?2026l\x1b[?2026l")
	if fmt.Sprint(got) != "[a b]" || vt.Frames() != 2 {
		t.Fatalf("frames %q", got)
	}
	if err := vt.Check(); err != nil {
		t.Fatal(err)
	}
}

func TestPersonasAnswer(t *testing.T) {
	question := "\x1b[?1049h\r\x1b[>q\x1b[>c\x1b[38;2;17;34;51m\x1bP$qm\x1b\\\x1b[0m\x1b[?2026$p\x1b[16t\x1b[14t\x1b[8m\r▀\x1b[6n\r▀\x1b[3b\x1b[6n\x1b[0m\x1b[?1049l\x1b[c"
	want := map[string]string{
		"ghostty":   "\x1bP>|ghostty 1.4.0\x1b\\\x1b[>1;10;0c\x1bP1$r0;38:2::17:34:51m\x1b\\\x1b[?2026;2$y\x1b[6;34;17t\x1b[4;816;1360t\x1b[1;2R\x1b[1;5R\x1b[?62;22;52c",
		"xterm.js":  "\x1b[>0;276;0c\x1bP1$r0m\x1b\\\x1b[?2026;2$y\x1b[6;34;17t\x1b[4;816;1360t\x1b[1;2R\x1b[1;5R\x1b[?1;2c",
		"apple":     "\x1b[>1;95;0c\x1b[1;2R\x1b[1;5R\x1b[?1;2c",
		"apple-old": "\x1b[>1;95;0c\x1b[1;2R\x1b[1;5R\x1b[?1;2c",
		"ssh":       "\x1b[>0;0;0c\x1b[1;2R\x1b[1;5R\x1b[?1;2c",
		"mute":      "",
	}
	for _, p := range Personas() {
		vt := New(80, 24)
		vt.Persona, vt.CellW, vt.CellH = p, 17, 34
		var out bytes.Buffer
		vt.Reply = func(b []byte) { out.Write(b) }
		_, _ = vt.WriteString(question)
		if out.String() != want[p.Name] {
			t.Errorf("%s answers %q\nwant %q", p.Name, out.String(), want[p.Name])
		}
		if err := vt.Check(); err != nil {
			t.Errorf("%s: %v", p.Name, err)
		}
	}
}

// randomFrame changes some cells of prev, wide characters included, in a way that leaves whole pairs.
func randomFrame(rng *rand.Rand, prev render.CharacterFrame, share float64) render.CharacterFrame {
	f := render.CharacterFrame{Width: prev.Width, Height: prev.Height, Cells: append([]render.Cell(nil), prev.Cells...)}
	colour := func() uint8 { return uint8(rng.Intn(3) * 100) }
	for y := 0; y < f.Height; y++ {
		row := f.Cells[y*f.Width : (y+1)*f.Width]
		clear := func(x int) { // before writing x, let go of the pair it belongs to
			if row[x].Cont {
				row[x-1] = render.Cell{Ch: ' '}
			}
			if row[x].Wide {
				row[x+1] = render.Cell{Ch: ' '}
			}
		}
		for x := range row {
			if rng.Float64() > share {
				continue
			}
			c := render.Cell{Ch: glyph.Octant(uint8(rng.Intn(256)))}
			if rng.Intn(4) == 0 {
				c.Ch = rune(rng.Intn(95) + 32)
				c.Bold = rng.Intn(2) == 0
			}
			if rng.Intn(8) > 0 {
				c.HasColor, c.R, c.G, c.B = true, colour(), colour(), colour()
			}
			if rng.Intn(3) > 0 {
				c.HasBG, c.BR, c.BG, c.BB = true, colour(), colour(), colour()
			}
			clear(x)
			if rng.Intn(10) == 0 && x+1 < f.Width {
				clear(x + 1)
				c.Ch, c.Wide = []rune("猫犬🎬🔥")[rng.Intn(4)], true
				row[x+1] = render.Cell{Cont: true}
			}
			row[x] = c
		}
	}
	return f
}

// Any bytes at all: no panic, the cursor stays on the screen, and wide characters stay in pairs.
func FuzzWrite(f *testing.F) {
	f.Add([]byte("\x1b[?1049h\x1b[38;2;1;2;3m猫\x1b[2G\x1b[4X\x1b[3b\x1b[2;3r\x1b[5S\x1b[L\x1b[2@\x1b[9P"))
	f.Add([]byte("\x1b]0;x\x1b\\\x1bP$qm\x1b\\\xe7\x8c"))
	f.Fuzz(func(t *testing.T, data []byte) { check(t, data) })
}

func TestRandomStreamsKeepTheScreenWhole(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	pieces := []string{"\x1b[", "\x1b", ";", ":", "1", "2", "9", "38", "48", "5", "m", "H", "J", "K", "X", "b", "@", "P", "L", "M", "S", "T", "r", "?2026h", "?2026l", "?1049h", "?7l", "猫", "犬", "a", "▀", "\r", "\n", "\t", "\b", "\xff", "\x1b]", "\x07", "\x1bP", "\x1b\\", "\x1b8", "\x1b7", "\x1bM"}
	for range 3000 {
		var b []byte
		for range rng.Intn(60) {
			b = append(b, pieces[rng.Intn(len(pieces))]...)
		}
		check(t, b)
	}
}

func check(t *testing.T, data []byte) {
	vt := New(7, 4)
	vt.Persona = Personas()[0]
	vt.Reply = func([]byte) {}
	_, _ = vt.Write(data)
	vt.Finish()
	if x, y, _, _ := vt.Cursor(); x < 0 || y < 0 || x >= 7 || y >= 4 {
		t.Fatalf("%q: cursor at %d,%d", data, x, y)
	}
	f := vt.Frame()
	for i, c := range f.Cells {
		if c.Wide && (i%7 == 6 || !f.Cells[i+1].Cont) || c.Cont && (i%7 == 0 || !f.Cells[i-1].Wide) {
			t.Fatalf("%q: half a wide character at %d: %+v", data, i, f.Cells)
		}
	}
}

func BenchmarkWrite(b *testing.B) {
	rng := rand.New(rand.NewSource(1))
	f := randomFrame(rng, render.CharacterFrame{Width: 200, Height: 56, Cells: make([]render.Cell, 200*56)}, 1)
	out := []byte(terminal.SerializeFrame(f))
	vt := New(200, 56)
	b.SetBytes(int64(len(out)))
	for range b.N {
		_, _ = vt.Write(out)
	}
}
