package main

import (
	"fmt"
	"image"
	_ "image/png"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/jass/mojify/packages/core/internal/glyph"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/terminal"
	"github.com/jass/mojify/packages/core/internal/vt"
)

// The card shows every character a painter may use, each in a cell of its own with an empty one after it,
// and then colours. It is 120 by 24 cells, so that it fits a window on a laptop. The last row of the card,
// and of every other thing `card` writes, holds two magenta blocks, first and last column, by which a
// picture of the whole window can be lined up.
const cardW, cardH = 120, 24

type family struct {
	name  string
	runes []rune
}

func families() []family {
	span := func(from, to rune) (out []rune) {
		for r := from; r <= to; r++ {
			out = append(out, r)
		}
		return out
	}
	table := func(n int, f func(uint8) rune) (out []rune) {
		for i := range n {
			if r := f(uint8(i)); r > ' ' && !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
		return out
	}
	fams := []family{
		{"halves", []rune("█▀▄▌▐")},
		{"eighths", append(append(span(0x2581, 0x258F), '▔', '▕'), span(0x1FB82, 0x1FB8B)...)},
		{"shades", []rune("░▒▓")},
		{"quadrants", table(256, glyph.Quadrant)},
		{"sextants", table(256, glyph.Sextant)},
		{"octants", table(256, glyph.Octant)},
		{"wedges", append(glyph.Wedges(), span(0x1FB68, 0x1FB6F)...)},
		{"braille", span(0x2801, 0x28FF)},
		{"lines", span(0x2500, 0x257F)},
		{"letters", span('!', '~')},
	}
	// Each character belongs to the first family that has it.
	had := map[rune]bool{}
	for i := range fams {
		fams[i].runes = slices.DeleteFunc(fams[i].runes, func(r rune) bool {
			was := had[r]
			had[r] = true
			return was
		})
	}
	return fams
}

// spot is a cell of the card and what it is there for.
type spot struct {
	x, y int
	name string
	r    rune
}

// testCard is the card as bytes for a terminal, and what is where.
func testCard() (string, []spot) {
	var b strings.Builder
	var spots []spot
	x, y := 0, 0
	line := func() {
		if x > 0 {
			x, y = 0, y+1
		}
	}
	put := func(name, pen string, r rune) {
		if x >= cardW {
			line()
		}
		fmt.Fprintf(&b, "\x1b[%d;%dH\x1b[0;%sm%c", y+1, x+1, pen, r)
		spots = append(spots, spot{x, y, name, r})
		x += 2
	}
	b.WriteString("\x1b[?25l\x1b[0;48;2;0;0;0m\x1b[2J")
	const pen = "38;2;255;255;255;48;2;0;0;0"
	for _, f := range families() {
		if f.name == "octants" || f.name == "braille" || f.name == "letters" {
			line()
		}
		for _, r := range f.runes {
			put(f.name, pen, r)
		}
	}
	line()
	for r := '!'; r <= '~'; r++ {
		put("bold", "1;"+pen, r)
	}
	line()
	for i := range 60 {
		put("colours", fmt.Sprintf("38;2;%d;%d;%d;48;2;%d;%d;%d", i*4, 255-i*4, (i*37)%256, (i*53)%256, i, 200-i*3), '▄')
	}
	for i := 16; i < 256; i += 4 {
		put("256 colours", fmt.Sprintf("48;5;%d;38;5;%d", i, i+2), '▌')
	}
	for i := range 16 {
		put("16 colours", fmt.Sprintf("48;5;%d", i), ' ')
	}
	line()
	for i := range 60 {
		put("faint letters", fmt.Sprintf("38;2;%d;%d;%d;48;2;%d;%d;%d", 40+i, 60+i, 80+i, 30+i*2, 40+i*2, 50+i*2), 'e')
	}
	for i := range 60 {
		put("faint blocks", fmt.Sprintf("38;2;%d;%d;%d;48;2;%d;%d;%d", 40+i, 60+i, 80+i, 30+i*2, 40+i*2, 50+i*2), []rune("▄▚🬗🬼⡇")[i%5])
	}
	b.WriteString(marks(cardW, cardH))
	return b.String(), spots
}

func marks(cols, rows int) string {
	mark := func(x int) string { return fmt.Sprintf("\x1b[%d;%dH\x1b[0;48;2;255;0;255m \x1b[0m", rows, x) }
	return mark(1) + mark(cols)
}

// lineUp finds the marks in a picture of a window, and from them the place and size of the cells.
func lineUp(shot image.Image, cols, rows int) (at image.Point, cellW, cellH int, err error) {
	b := shot.Bounds()
	magenta := func(x, y int) bool { // whatever the display's colour profile made of it
		r, g, bl, _ := shot.At(x, y).RGBA()
		return r > 0xB000 && bl > 0xB000 && g < 0x7000
	}
	for y := b.Max.Y - 1; y >= b.Min.Y; y-- {
		left, right := -1, -1
		for x := b.Min.X; x < b.Max.X; x++ {
			if magenta(x, y) {
				if left < 0 {
					left = x
				}
				right = x
			}
		}
		if right-left < cols {
			continue
		}
		wide, high := 0, 0
		for magenta(left+wide, y) {
			wide++
		}
		for y-high >= b.Min.Y && magenta(left, y-high) && magenta(right, y-high) {
			high++
		}
		if wide*cols != right-left+1 || y+1-rows*high < b.Min.Y {
			return at, 0, 0, fmt.Errorf("the magenta blocks are %d pixels wide and %d apart, which is not %d columns: is the window wide enough?", wide, right-left+1, cols)
		}
		return image.Pt(left, y+1-rows*high), wide, high, nil
	}
	return at, 0, 0, fmt.Errorf("no magenta blocks in the picture: it doesn't show the card")
}

// card writes the bytes of the card, or of a moment of a film as a painter shows it, for `cat` in a real
// terminal, and says how many cells they cover. A second file, if given, gets our picture of the same.
func card(o options, files []string) error {
	var png string
	if n := len(files) - 1; n > 0 && strings.HasSuffix(files[n], ".png") {
		png, files = files[n], files[:n]
	}
	out := files[len(files)-1]
	data, _ := testCard()
	cols, rows := cardW, cardH
	if len(files) > 1 {
		j := &job{clip: files[0], cols: o.cols[0], at: o.moments[0], n: 1}
		if err := j.run(o, o.painters[:1]); err != nil {
			return err
		}
		if len(j.took) == 0 {
			return fmt.Errorf("%s ends before %g s", files[0], o.moments[0])
		}
		cols, rows = j.st.grid.Cols, j.st.grid.Rows+1
		data = "\x1b[?25l\x1b[0m\x1b[2J\x1b[H" + terminal.SerializeFrame(j.took[0].shown[0].cells) + marks(cols, rows)
	}
	fmt.Printf("%dx%d\n", cols, rows)
	if png != "" {
		pix, w, h, _, err := onOurs(o, []byte(data), cols, rows)
		if err != nil {
			return err
		}
		if err := writePNG(png, pix, w, h); err != nil {
			return err
		}
	}
	return os.WriteFile(out, []byte(data), 0o644)
}

// onOurs shows bytes on a terminal of ours with a black background.
func onOurs(o options, data []byte, cols, rows int) (pix []uint8, w, h int, frame render.CharacterFrame, err error) {
	term := vt.New(cols, rows)
	_, _ = term.Write(data)
	if err := term.Check(); err != nil {
		return nil, 0, 0, frame, err
	}
	frame = term.Frame()
	scr, err := newScreen(o)
	if err != nil {
		return nil, 0, 0, frame, err
	}
	scr.Background = [3]uint8{}
	w, h = scr.Size(frame)
	return scr.Draw(nil, frame), w, h, frame, nil
}

// against compares a picture of a real terminal, on which the bytes were shown, with ours.
func against(o options, files []string) error {
	data, err := os.ReadFile(files[0])
	if err != nil {
		return err
	}
	f, err := os.Open(files[1])
	if err != nil {
		return err
	}
	defer f.Close()
	shot, _, err := image.Decode(f)
	if err != nil {
		return err
	}
	corner, cw, ch, err := lineUp(shot, o.sizeW, o.sizeH)
	if err != nil {
		return err
	}
	o.cellW, o.cellH = cw, ch
	fmt.Printf("cells of %dx%d pixels, the first at %d,%d\n", cw, ch, corner.X, corner.Y)
	ours, w, h, frame, err := onOurs(o, data, o.sizeW, o.sizeH)
	if err != nil {
		return err
	}
	theirs := make([]uint8, w*h*3)
	for y := range h {
		for x := range w {
			r, g, bl, _ := shot.At(corner.X+x, corner.Y+y).RGBA()
			i := (y*w + x) * 3
			theirs[i], theirs[i+1], theirs[i+2] = uint8(r>>8), uint8(g>>8), uint8(bl>>8)
		}
	}
	card, spots := testCard()
	if card != string(data) {
		spots = nil
		for i, c := range frame.Cells {
			spots = append(spots, spot{i % frame.Width, i / frame.Width, kindOf(c), c.Ch})
		}
	}
	type tally struct {
		same, close, off int
		mean             float64
		light            float64
		worst            []string
		worstBy          []int
	}
	sums := map[string]*tally{}
	var order []string
	for _, s := range spots {
		t := sums[s.name]
		if t == nil {
			t = &tally{}
			sums[s.name] = t
			order = append(order, s.name)
		}
		most, sum, light := 0, 0, 0
		for y := s.y * o.cellH; y < (s.y+1)*o.cellH; y++ {
			for i := (y*w + s.x*o.cellW) * 3; i < (y*w+(s.x+1)*o.cellW)*3; i++ {
				d := int(ours[i]) - int(theirs[i])
				most, sum, light = max(most, d, -d), sum+max(d, -d), light+d
			}
		}
		n := float64(o.cellW * o.cellH * 3)
		t.mean += float64(sum) / n
		t.light += float64(light) / n
		switch {
		case most == 0:
			t.same++
		case most <= 4:
			t.close++
		default:
			t.off++
			at, _ := slices.BinarySearchFunc(t.worstBy, sum, func(a, b int) int { return b - a })
			if at < 12 {
				t.worst = slices.Insert(t.worst, at, string(s.r))
				t.worstBy = slices.Insert(t.worstBy, at, sum)
			}
		}
	}
	fmt.Printf("%-14s %6s %6s %6s   %9s %9s\n", "", "same", "±4", "more", "off by", "lighter")
	for _, name := range order {
		t := sums[name]
		n := float64(t.same + t.close + t.off)
		worst := strings.Join(t.worst[:min(12, len(t.worst))], "")
		fmt.Printf("%-14s %6d %6d %6d   %8.2f%% %+8.2f%%   %s\n", name, t.same, t.close, t.off, t.mean/n/2.55, t.light/n/2.55, worst)
	}
	// Letters may sit a pixel elsewhere. How alike are they when that is allowed for?
	for _, name := range []string{"letters", "bold"} {
		best, dx, dy := math.Inf(1), 0, 0
		for sy := -3; sy <= 3; sy++ {
			for sx := -3; sx <= 3; sx++ {
				sum, n := 0, 0
				for _, s := range spots {
					if s.name != name {
						continue
					}
					for y := max(s.y*o.cellH, -sy); y < min((s.y+1)*o.cellH, h-sy); y++ {
						for x := max(s.x*o.cellW, -sx); x < min((s.x+1)*o.cellW, w-sx); x++ {
							d := int(ours[(y*w+x)*3]) - int(theirs[((y+sy)*w+x+sx)*3])
							sum += max(d, -d)
							n++
						}
					}
				}
				if v := float64(sum) / float64(max(1, n)) / 2.55; n > 0 && v < best {
					best, dx, dy = v, sx, sy
				}
			}
		}
		if !math.IsInf(best, 1) {
			fmt.Printf("%-14s off by %.2f%% when moved by %d,%d\n", name, best, dx, dy)
		}
	}
	if len(files) < 3 {
		return nil
	}
	// Theirs, ours and the difference, one above the other.
	c := newCanvas(w, 3*(h+bar))
	for i, name := range []string{"the terminal", "ours", "difference"} {
		pix := theirs
		if i == 1 {
			pix = ours
		} else if i == 2 {
			pix = make([]uint8, len(ours))
			for k := range pix {
				pix[k] = uint8(math.Abs(float64(ours[k]) - float64(theirs[k])))
			}
		}
		c.paste(0, i*(h+bar)+bar, pix, w, h)
		if err := c.write(gap, i*(h+bar)+4, w, name, bright); err != nil {
			return err
		}
	}
	return writePNG(files[2], c.pix, c.w, c.h)
}

func kindOf(c render.Cell) string {
	if c.Ch == 0 || c.Ch == ' ' {
		return "empty"
	}
	for _, f := range families() {
		if slices.Contains(f.runes, c.Ch) {
			return f.name
		}
	}
	return "others"
}
