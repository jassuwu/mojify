// Package screen turns a character frame into the pixels a terminal would show.
//
// Shapes come from internal/glyph, which matches Ghostty to the pixel. Letters come from a font, sized so
// one letter's advance is the cell's width and placed on the baseline Ghostty computes. Colours are
// mixed as they are written, without going through linear light, which is what Ghostty on a Mac and
// xterm.js do.
package screen

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	"golang.org/x/image/font/opentype"

	"github.com/jass/mojify/packages/core/internal/glyph"
	"github.com/jass/mojify/packages/core/internal/render"
)

// Screen draws cells of a fixed pixel size. It is safe for concurrent use once set up.
type Screen struct {
	CellW, CellH int
	// Background shows wherever a cell sets no background of its own. Foreground likewise.
	Background, Foreground [3]uint8
	// Line is the thickness of a light box drawing line in pixels.
	Line int
	// Emoji draws a colour picture for a character two cells wide, as w*h packed RGBA with straight
	// alpha, or returns nil to leave it to the fonts. Results are kept, so it is asked once per character.
	Emoji func(r rune, w, h int) []uint8
	// MinContrast is xterm.js's minimumContrastRatio: letters too close to their background are given
	// another colour. 1 or less is off. VS Code and Cursor use 4.5.
	MinContrast float64
	// FontPx is the size letters are drawn at, in pixels, 0 for the size that fills the cell's width. Set
	// it before SetFonts. Terminals round the cell to whole pixels and leave the letters as they are.
	FontPx float64
	// Workers is how many rows are drawn at once, 0 for up to four.
	Workers int

	fonts  *fontSet
	mu     sync.Mutex
	glyphs atomic.Pointer[map[key]*picture]
}

type key struct {
	r          rune
	bold, wide bool
}

// picture is one character ready to be painted: coverage, or colours of its own.
type picture struct {
	w    int     // pixels across: one cell or two
	rows []prow  // one for each pixel row
	rgba []uint8 // colour pictures only
}

type prow struct {
	same bool // looks exactly like the row above it
	runs []run
	a    []uint8 // coverage, needed only when a run is mixed
}

// run is a stretch of a row that is all foreground (1), all background (0) or mixed (2).
type run struct {
	from, to int
	kind     uint8
}

// New makes a screen. f draws the characters that aren't geometry; it may be nil if there are none.
// SetFonts adds a bold weight and fallbacks.
func New(cellW, cellH int, f *opentype.Font) (*Screen, error) {
	s := &Screen{CellW: cellW, CellH: cellH, Background: [3]uint8{12, 12, 12}, Foreground: [3]uint8{230, 230, 230}, Line: glyph.LineWidth(cellH)}
	s.glyphs.Store(&map[key]*picture{})
	if f == nil {
		return s, nil
	}
	return s, s.SetFonts(f, nil)
}

// SetFonts sets the font for letters, its bold weight (nil thickens the regular one) and others to look in
// for characters the first doesn't have.
func (s *Screen) SetFonts(regular, bold *opentype.Font, fallback ...*opentype.Font) error {
	set, err := newFontSet(s.CellW, s.CellH, s.FontPx, regular, bold, fallback)
	if err != nil {
		return err
	}
	s.fonts = set
	s.glyphs.Store(&map[key]*picture{})
	return nil
}

// Size is the pixel size of a frame drawn on this screen.
func (s *Screen) Size(frame render.CharacterFrame) (w, h int) {
	return frame.Width * s.CellW, frame.Height * s.CellH
}

// Coverage is the shape of a character on this screen, CellW*CellH bytes (twice as wide if wide):
// 0 empty, 255 full. ok is false when no font has it and a terminal would show a box.
func (s *Screen) Coverage(r rune, bold, wide bool) (a []uint8, ok bool) {
	w := s.CellW
	if wide {
		w *= 2
	}
	a = make([]uint8, w*s.CellH)
	if !wide && glyph.DrawLines(a, r, w, s.CellH, s.Line) {
		return a, true
	}
	return a, s.fonts.draw(a, r, bold, w, s.CellH)
}

func (s *Screen) picture(k key) *picture {
	p := &picture{w: s.CellW}
	if k.wide {
		p.w *= 2
		if s.Emoji != nil {
			if rgba := s.Emoji(k.r, p.w, s.CellH); len(rgba) >= p.w*s.CellH*4 {
				p.rgba = rgba
				return p
			}
		}
	}
	a, _ := s.Coverage(k.r, k.bold, k.wide)
	p.rows = make([]prow, s.CellH)
	for y := range p.rows {
		row := a[y*p.w : (y+1)*p.w]
		r := &p.rows[y]
		if y > 0 && string(row) == string(a[(y-1)*p.w:y*p.w]) {
			r.same = true
			continue
		}
		r.a = row
		for x := 0; x < p.w; {
			kind, end := kindOf(row[x]), x+1
			for end < p.w && kindOf(row[end]) == kind {
				end++
			}
			r.runs = append(r.runs, run{x, end, kind})
			x = end
		}
	}
	return p
}

func kindOf(a uint8) uint8 {
	switch a {
	case 0:
		return 0
	case 255:
		return 1
	}
	return 2
}

func keyOf(c render.Cell) key {
	if c.Ch == 0 {
		c.Ch = ' '
	}
	return key{c.Ch, c.Bold && c.Ch < 0x2500, c.Wide}
}

// pictures returns a map that holds everything in the frame. The map is never changed once shared.
func (s *Screen) pictures(frame render.CharacterFrame) map[key]*picture {
	have := *s.glyphs.Load()
	var missing []key
	last := key{r: -1}
	for i := range frame.Cells {
		if frame.Cells[i].Cont {
			continue
		}
		if k := keyOf(frame.Cells[i]); k != last {
			if last = k; have[k] == nil {
				missing = append(missing, k)
			}
		}
	}
	if len(missing) == 0 {
		return have
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	have = *s.glyphs.Load()
	next := make(map[key]*picture, len(have)+len(missing))
	for k, p := range have {
		next[k] = p
	}
	for _, k := range missing {
		if next[k] == nil {
			next[k] = s.picture(k)
		}
	}
	s.glyphs.Store(&next)
	return next
}

// Draw paints frame into dst, packed RGB of Size, allocating when dst is too small.
func (s *Screen) Draw(dst []uint8, frame render.CharacterFrame) []uint8 {
	w, h := s.Size(frame)
	if cap(dst) < w*h*3 {
		dst = make([]uint8, w*h*3)
	}
	dst = dst[:w*h*3]
	pics := s.pictures(frame)
	workers := s.Workers
	if workers <= 0 {
		workers = min(4, runtime.GOMAXPROCS(0))
	}
	workers = min(workers, frame.Height)
	if workers <= 1 {
		for row := 0; row < frame.Height; row++ {
			s.drawRow(dst, frame, row, pics)
		}
		return dst
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				row := int(next.Add(1)) - 1
				if row >= frame.Height {
					return
				}
				s.drawRow(dst, frame, row, pics)
			}
		}()
	}
	wg.Wait()
	return dst
}

func (s *Screen) drawRow(dst []uint8, frame render.CharacterFrame, row int, pics map[key]*picture) {
	stride := frame.Width * s.CellW * 3
	top := row * s.CellH * stride
	fgs, bgs := make([]uint8, s.CellW*6), make([]uint8, s.CellW*6) // a stretch of each colour to copy from
	var lastFG, lastBG [3]uint8
	fill(fgs, lastFG)
	fill(bgs, lastBG)
	var pic *picture
	last := key{r: -1}
	for col := 0; col < frame.Width; col++ {
		cell := &frame.Cells[row*frame.Width+col]
		if cell.Cont {
			if col > 0 && frame.Cells[row*frame.Width+col-1].Wide {
				continue // drawn with the cell before it
			}
			cell = &render.Cell{} // half of nothing: a mistake, shown as a gap
		}
		fg, bg := s.colours(cell)
		if fg != lastFG {
			fill(fgs, fg)
			lastFG = fg
		}
		if bg != lastBG {
			fill(bgs, bg)
			lastBG = bg
		}
		if k := keyOf(*cell); k != last {
			pic, last = pics[k], k
		}
		w := min(pic.w, (frame.Width-col)*s.CellW)
		at := top + col*s.CellW*3
		if pic.rgba != nil {
			for y := 0; y < s.CellH; y++ {
				o := at + y*stride
				for x := 0; x < w; x++ {
					p := pic.rgba[(y*pic.w+x)*4:]
					a := int(p[3])
					for c := 0; c < 3; c++ {
						dst[o+x*3+c] = mix(p[c], bg[c], a)
					}
				}
			}
			continue
		}
		for y := range pic.rows {
			r := &pic.rows[y]
			o := at + y*stride
			if r.same {
				copy(dst[o:o+w*3], dst[o-stride:o-stride+w*3])
				continue
			}
			for _, run := range r.runs {
				from, to := run.from, min(run.to, w)
				if from >= to {
					break
				}
				switch run.kind {
				case 0:
					copy(dst[o+from*3:o+to*3], bgs)
				case 1:
					copy(dst[o+from*3:o+to*3], fgs)
				default:
					for x := from; x < to; x++ {
						a := int(r.a[x])
						d := dst[o+x*3 : o+x*3+3 : o+x*3+3]
						d[0], d[1], d[2] = mix(fg[0], bg[0], a), mix(fg[1], bg[1], a), mix(fg[2], bg[2], a)
					}
				}
			}
		}
	}
}

func fill(row []uint8, c [3]uint8) {
	for i := 0; i+2 < len(row); i += 3 {
		row[i], row[i+1], row[i+2] = c[0], c[1], c[2]
	}
}

func mix(fg, bg uint8, a int) uint8 { return uint8((int(fg)*a + int(bg)*(255-a) + 127) / 255) }

func (s *Screen) colours(c *render.Cell) (fg, bg [3]uint8) {
	fg, bg = s.Foreground, s.Background
	if c.HasColor {
		fg = [3]uint8{c.R, c.G, c.B}
	}
	if c.HasBG {
		bg = [3]uint8{c.BR, c.BG, c.BB}
	}
	if s.MinContrast > 1 && !contrastExempt(c.Ch) {
		fg = ensureContrast(bg, fg, s.MinContrast)
	}
	return fg, bg
}

// contrastExempt lists what xterm.js never recolours: box lines, blocks and powerline symbols. Everything
// newer is treated as text, sextants and octants included.
func contrastExempt(r rune) bool {
	return r >= 0x2500 && r <= 0x259F || r >= 0xE0A4 && r <= 0xE0D6
}

// ensureContrast follows xterm.js (src/common/Color.ts): darken or lighten in steps of a tenth until the
// WCAG ratio is met, trying the other direction when the first runs out, and keep the better one.
func ensureContrast(bg, fg [3]uint8, ratio float64) [3]uint8 {
	bl, fl := luminance(bg), luminance(fg)
	if contrast(bl, fl) >= ratio {
		return fg
	}
	first, second := lighten, darken
	if fl < bl {
		first, second = darken, lighten
	}
	a := first(bg, fg, ratio)
	ra := contrast(bl, luminance(a))
	if ra < ratio {
		b := second(bg, fg, ratio)
		if ra > contrast(bl, luminance(b)) {
			return a
		}
		return b
	}
	return a
}

func darken(bg, c [3]uint8, ratio float64) [3]uint8 {
	for contrast(luminance(c), luminance(bg)) < ratio && (c[0] > 0 || c[1] > 0 || c[2] > 0) {
		for k := range c {
			c[k] -= uint8(math.Ceil(float64(c[k]) * 0.1))
		}
	}
	return c
}

func lighten(bg, c [3]uint8, ratio float64) [3]uint8 {
	for contrast(luminance(c), luminance(bg)) < ratio && (c[0] < 255 || c[1] < 255 || c[2] < 255) {
		for k := range c {
			c[k] = uint8(min(255, int(c[k])+int(math.Ceil(float64(255-c[k])*0.1))))
		}
	}
	return c
}

func contrast(a, b float64) float64 { return (max(a, b) + 0.05) / (min(a, b) + 0.05) }

func luminance(c [3]uint8) float64 {
	f := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c[0]) + 0.7152*f(c[1]) + 0.0722*f(c[2])
}
