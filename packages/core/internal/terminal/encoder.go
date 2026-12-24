package terminal

import (
	"unicode/utf8"

	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/termcaps"
)

// Features is what the encoder may rely on. The zero value sends plain, uncoloured ASCII-safe output
// to a terminal that promises nothing.
type Features struct {
	Colors termcaps.Depth
	Sync   bool // synchronized output, mode 2026
	REP    bool // CSI n b repeats the last character
	// Seams: block characters don't fill the cell, but its background does. The encoder then never
	// trades a shape for its inverse, because the painter chose sides for a reason.
	Seams bool
	// Draws says which characters show correctly. Only the ones the encoder brings in itself are
	// checked; what a frame asks for is sent. nil allows everything.
	Draws func(rune) bool
}

// cell is a render.Cell the way the terminal will hold it, small enough to compare in one go.
type cell struct {
	ch     rune // with the flags below
	fg, bg ink
}

const (
	flagBold rune = 1 << (24 + iota)
	flagWide      // covers the next cell too
	flagCont      // covered by the one before
	flags         = flagBold | flagWide | flagCont

	charMask rune = 1<<21 - 1
)

// unknown is what a cell holds before anything was drawn. No real cell equals it.
var unknown = cell{ch: 0x7FFFFFFF}

// Text is a line drawn over the picture.
type Text struct {
	Row, Col int
	S        string
}

// Encoder turns frames into the bytes that change the screen from one to the next. It remembers what
// the terminal shows, so every byte it returns has to be sent, in order, or Invalidate called.
type Encoder struct {
	features   Features
	cols, rows int

	screen []cell // what the terminal shows
	want   []cell // what it should show
	stale  bool   // the screen's contents are unknown

	x, y   int // where the terminal's cursor is; y < 0 when unknown
	fg, bg ink // its current colours
	bold   bool

	block int

	tolerance int
	looks     map[rune]*coverage

	hadWide bool // the screen holds wide characters
	changed int
}

// NewEncoder makes an encoder for a terminal of the given size.
func NewEncoder(f Features, cols, rows int) *Encoder {
	e := &Encoder{features: f, looks: map[rune]*coverage{}}
	e.Resize(cols, rows)
	return e
}

// Resize follows the terminal's size. The next frame is drawn from scratch: every terminal has its own
// idea of what a resize does to the text that was there.
func (e *Encoder) Resize(cols, rows int) {
	e.cols, e.rows = max(1, cols), max(1, rows)
	n := e.cols * e.rows
	if cap(e.screen) < n {
		e.screen, e.want = make([]cell, n), make([]cell, n)
	}
	e.screen, e.want = e.screen[:n], e.want[:n]
	e.Invalidate()
}

// Invalidate forgets what the terminal shows, so that the next frame repaints everything.
func (e *Encoder) Invalidate() { e.stale = true }

// SetTolerance lets cells stay that differ from the picture by up to n of 255 in any channel, and
// lets neighbours that close share a colour. The error never grows, because every frame is compared
// with what is really on the screen. 0 is exact.
func (e *Encoder) SetTolerance(n int) { e.tolerance = max(0, n) }

// Changed is how many cells the last frame sent.
func (e *Encoder) Changed() int { return e.changed }

// Encode appends the bytes that make the terminal show frame, centred, with the lines over it. It
// appends nothing when the terminal shows that already.
func (e *Encoder) Encode(dst []byte, frame render.CharacterFrame, over ...Text) []byte {
	hasWide := e.compose(frame, over)
	wide := hasWide || e.hadWide && !e.stale
	e.hadWide = hasWide
	e.changed = 0
	start := len(dst)
	if e.features.Sync {
		dst = append(dst, BeginSynchronizedUpdate...)
	}
	empty := len(dst)
	if e.stale {
		dst = append(dst, clearScreen...)
		e.fg, e.bg, e.bold = 0, 0, false
		e.x, e.y = 0, 0
		clear(e.screen)
		for i := range e.screen {
			e.screen[i] = cell{ch: ' '}
		}
		e.stale = false
	}
	if e.block > 1 && !wide {
		dst = e.blocks(dst, frame) // the rows below find only what is outside of it
	}
	for y := 0; y < e.rows; y++ {
		want, have := e.want[y*e.cols:(y+1)*e.cols], e.screen[y*e.cols:(y+1)*e.cols]
		if wide {
			dst = e.wideRow(dst, y, want, have)
		} else {
			dst = e.row(dst, y, want, have)
		}
	}
	if len(dst) == empty {
		return dst[:start]
	}
	if e.features.Sync {
		dst = append(dst, EndSynchronizedUpdate...)
	}
	return dst
}

// compose lays the frame and the lines over it on an empty screen, and reports whether it holds any
// wide character.
func (e *Encoder) compose(frame render.CharacterFrame, over []Text) (wide bool) {
	for i := range e.want {
		e.want[i] = cell{ch: ' '}
	}
	left, top := (e.cols-frame.Width)/2, (e.rows-frame.Height)/2
	left, top = max(0, left), max(0, top)
	w, h := min(frame.Width, e.cols), min(frame.Height, e.rows)
	for y := 0; y < h && (y+1)*frame.Width <= len(frame.Cells); y++ {
		src := frame.Cells[y*frame.Width:][:w]
		dst := e.want[(top+y)*e.cols+left:][:w]
		for x := range src {
			c := e.pack(&src[x])
			if c.ch&(flagWide|flagCont) != 0 {
				wide = true
			}
			dst[x] = c
		}
	}
	for _, t := range over {
		if t.Row < 0 || t.Row >= e.rows {
			continue
		}
		x := t.Col
		for _, r := range t.S {
			if x >= 0 && x < e.cols {
				e.want[t.Row*e.cols+x] = cell{ch: r, fg: mix(e.features.Colors, 230, 230, 230), bg: mix(e.features.Colors, 24, 24, 24)}
			}
			x++
		}
	}
	if wide {
		// The edge of the screen or a line of text may have cut a pair in half.
		for i := range e.want {
			c := &e.want[i]
			last := i%e.cols == e.cols-1
			switch {
			case c.ch&flagWide != 0 && (last || e.want[i+1].ch&flagCont == 0):
				*c = cell{ch: ' ', bg: c.bg}
			case c.ch&flagCont != 0 && (i%e.cols == 0 || e.want[i-1].ch&flagWide == 0):
				*c = cell{ch: ' '}
			case c.ch&flagCont != 0:
				*c = cell{ch: flagCont}
			}
		}
	}
	return wide
}

// pack brings a cell into the one form it is compared and sent in. A cell that shows a single colour
// is a space on that colour, whatever character it was made with.
func (e *Encoder) pack(c *render.Cell) cell {
	if c.Cont {
		return cell{ch: flagCont}
	}
	out := cell{ch: c.Ch}
	if c.HasColor {
		if out.fg = mix(e.features.Colors, c.R, c.G, c.B); c.Indexed && out.fg != 0 {
			out.fg = inkIndexed | ink(c.FI)
		}
	}
	if c.HasBG {
		if out.bg = mix(e.features.Colors, c.BR, c.BG, c.BB); c.Indexed && out.bg != 0 {
			out.bg = inkIndexed | ink(c.BI)
		}
	}
	switch {
	case c.Wide:
		out.ch |= flagWide
	case c.Ch < ' ', c.Ch == ' ', c.Ch == 0xA0, c.Ch == 0x2800, c.Ch >= 0x7F && c.Ch < 0xA0:
		return cell{ch: ' ', bg: out.bg}
	case c.Ch == '█' && out.fg != 0:
		return cell{ch: ' ', bg: out.fg}
	case out.fg == out.bg && out.fg != 0:
		return cell{ch: ' ', bg: out.bg}
	}
	if c.Bold {
		out.ch |= flagBold
	}
	return out
}

// same reports whether the terminal already shows w where it shows h, give or take the tolerance.
func (e *Encoder) same(w, h cell) bool {
	if w == h {
		return true
	}
	tol := e.tolerance
	if w.ch == h.ch && !far(w.fg, h.fg, tol) && !far(w.bg, h.bg, tol) {
		return true
	}
	if w.ch&flags == 0 && w.fg != 0 && w.bg != 0 && !far(w.fg, h.bg, tol) && !far(w.bg, h.fg, tol) && inverse(w.ch) == h.ch && h.ch != 0 {
		return true
	}
	return tol > 0 && e.alike(w, h)
}

// alike compares two different characters square by square.
func (e *Encoder) alike(w, h cell) bool {
	if (w.ch|h.ch)&flags != 0 || w.bg&inkKind != inkRGB || h.bg&inkKind != inkRGB {
		return false
	}
	a, b := e.look(w.ch), e.look(h.ch)
	if a == nil || b == nil || w.fg == 0 && w.ch != ' ' || h.fg == 0 && h.ch != ' ' {
		return false
	}
	for s := range a {
		for shift := 0; shift < 24; shift += 8 {
			p := int(w.bg>>shift&255)*(255-int(a[s])) + int(w.fg>>shift&255)*int(a[s])
			q := int(h.bg>>shift&255)*(255-int(b[s])) + int(h.fg>>shift&255)*int(b[s])
			if d := p - q; d > e.tolerance*255 || d < -e.tolerance*255 {
				return false
			}
		}
	}
	return true
}

func (e *Encoder) look(r rune) *coverage {
	if c, ok := e.looks[r]; ok {
		return c
	}
	var p *coverage
	if c, ok := coverageOf(r); ok {
		p = &c
	}
	e.looks[r] = p
	return p
}

func (e *Encoder) row(dst []byte, y int, want, have []cell) []byte {
	for x := 0; x < len(want); {
		if e.same(want[x], have[x]) {
			x++
			continue
		}
		dst = e.move(dst, x, y, have)
		// The run may pass over cells that are right already: repeating is cheaper than jumping.
		n, last := 1, 1
		for x+n < len(want) && want[x+n] == want[x] && (e.features.REP || n-last < 4) {
			n++
			if !e.same(want[x+n-1], have[x+n-1]) {
				last = n
			}
		}
		next := cell{}
		if x+last < len(want) {
			next = want[x+last]
		}
		dst = e.put(dst, want[x], last, next, have[x:x+last])
		x += last
	}
	return dst
}

// wideRow is row for the case where writing one cell can break its neighbour: overwriting half of a
// wide character erases the other half too. That needs no looking around, because the covered half is a
// cell of its own kind: when a pair comes or goes, both of its cells differ. It only means that nothing
// may be written twice to save a jump, and that a pair is written as one.
func (e *Encoder) wideRow(dst []byte, y int, want, have []cell) []byte {
	for x := range want {
		if want[x].ch&flagCont != 0 || e.same(want[x], have[x]) {
			continue
		}
		dst = e.move(dst, x, y, nil)
		n := 1
		if want[x].ch&flagWide != 0 {
			n = 2
		}
		dst = e.put(dst, want[x], 1, cell{}, have[x:x+n])
	}
	return dst
}

// move brings the cursor to a cell the cheapest way there is. have is the row as the terminal shows
// it, for writing a few unchanged cells again when that is shorter than jumping over them.
func (e *Encoder) move(dst []byte, x, y int, have []cell) []byte {
	if e.y == y && e.x == x {
		return dst
	}
	gap := x - e.x
	switch {
	case e.y == y && gap > 0 && e.x < e.cols:
		jump := 3
		if gap > 1 {
			jump += digits(gap)
		}
		if have != nil && e.rewriteLen(have[e.x:x], jump) <= jump {
			for _, c := range have[e.x:x] {
				if c.ch == ' ' && c.bg != e.bg {
					c.ch = '█'
				} else if c.ch != ' ' && c.fg != e.fg {
					c.ch = inverse(c.ch)
				}
				dst = utf8.AppendRune(dst, c.ch)
			}
			break
		}
		dst = append(dst, "\x1b["...)
		if gap > 1 {
			dst = appendInt(dst, gap)
		}
		dst = append(dst, 'C')
	case e.y >= 0 && y == e.y+1 && x < 10 && (x == 0 || 6+digits(x) < 4+digits(y+1)+digits(x+1)+2):
		dst = append(dst, "\r\n"...)
		if x > 0 {
			dst = append(dst, "\x1b["...)
			if x > 1 {
				dst = appendInt(dst, x)
			}
			dst = append(dst, 'C')
		}
	default:
		dst = append(dst, "\x1b["...)
		if y > 0 || x > 0 {
			dst = appendInt(dst, y+1)
		}
		if x > 0 {
			dst = append(dst, ';')
			dst = appendInt(dst, x+1)
		}
		dst = append(dst, 'H')
	}
	e.x, e.y = x, y
	return dst
}

// rewriteLen is what writing these cells again costs with the colours the terminal has set now, or
// more than limit when it can't be done with those.
func (e *Encoder) rewriteLen(cells []cell, limit int) int {
	n := 0
	for _, c := range cells {
		switch {
		case c.ch&flags != 0 || e.bold:
			return limit + 1
		case c.ch == ' ':
			if c.bg == e.bg {
				n++
				break
			}
			if c.bg == 0 || c.bg != e.fg || !e.canSwap('█') {
				return limit + 1
			}
			n += 3
		case c.fg == e.fg && c.bg == e.bg:
			n += utf8.RuneLen(c.ch)
		case c.fg == e.bg && c.bg == e.fg && c.fg != 0 && c.bg != 0:
			r := inverse(c.ch)
			if r == 0 || !e.canSwap(r) {
				return limit + 1
			}
			n += utf8.RuneLen(r)
		default:
			return limit + 1
		}
		if n > limit {
			return n
		}
	}
	return n
}

func (e *Encoder) canSwap(r rune) bool {
	return !e.features.Seams && (e.features.Draws == nil || e.features.Draws(r))
}

// put writes c n times and notes in have what the terminal shows now. next is the cell after it.
func (e *Encoder) put(dst []byte, c cell, n int, next cell, have []cell) []byte {
	e.changed += n
	r := c.ch & charMask
	fg, bg := e.near(c.fg, e.fg), e.near(c.bg, e.bg)
	switch {
	case c.ch == ' ':
		fg = e.fg // invisible, so keep what is set
		if bg != e.bg && bg != 0 && !far(c.bg, e.fg, e.tolerance) && !e.bold && e.canSwap('█') {
			set := e.styleLen(e.fg, bg, false)
			if e.runLen(3, n) < set+e.runLen(1, n) {
				r, fg, bg = '█', e.fg, e.bg
			}
		}
	case c.ch&flags == 0 && c.fg != 0 && c.bg != 0 && !e.bold:
		if inv := inverse(r); inv != 0 && e.canSwap(inv) {
			ifg, ibg := e.near(c.bg, e.fg), e.near(c.fg, e.bg)
			direct := e.styleLen(fg, bg, false) + e.runLen(utf8.RuneLen(r), n)
			swapped := e.styleLen(ifg, ibg, false) + e.runLen(utf8.RuneLen(inv), n)
			// On a tie, leave behind the background a flat neighbour needs. And a character this
			// terminal lacks is always better off as its inverse.
			if swapped < direct || swapped == direct && next.ch == ' ' && next.bg == ibg || !e.canSwap(r) {
				r, fg, bg = inv, ifg, ibg
			}
		}
	}
	dst = e.style(dst, fg, bg, c.ch&flagBold != 0)

	size := utf8.RuneLen(r)
	dst = utf8.AppendRune(dst, r)
	if n > 1 {
		if e.features.REP && size+3+digits(n-1) < size*n {
			dst = append(dst, "\x1b["...)
			dst = appendInt(dst, n-1)
			dst = append(dst, 'b')
		} else {
			for i := 1; i < n; i++ {
				dst = utf8.AppendRune(dst, r)
			}
		}
	}
	shown := cell{ch: r | c.ch&flags, fg: fg, bg: bg}
	switch {
	case r == ' ':
		shown = cell{ch: ' ', bg: bg}
	case r == '█' && c.ch == ' ':
		shown = cell{ch: ' ', bg: fg}
	}
	if c.ch&flagWide != 0 {
		have[0], have[1] = shown, cell{ch: flagCont}
		e.x += 2
		return dst
	}
	for i := range have {
		have[i] = shown
	}
	e.x += n
	return dst
}

// near returns the colour already set when it is close enough to the wanted one.
func (e *Encoder) near(want, set ink) ink {
	if far(want, set, e.tolerance) {
		return want
	}
	return set
}

// runLen is the size of a character of the given size written n times.
func (e *Encoder) runLen(size, n int) int {
	if e.features.REP {
		return min(size*n, size+3+digits(max(1, n-1)))
	}
	return size * n
}

func (e *Encoder) styleLen(fg, bg ink, bold bool) int {
	n := 0
	if fg != e.fg {
		n += 1 + inkLen(fg)
	}
	if bg != e.bg {
		n += 1 + inkLen(bg)
	}
	if bold != e.bold {
		n += 3
	}
	if n > 0 {
		n += 2
	}
	if !bold && !e.bold && brightInk(e.fg) && !brightInk(fg) {
		n += 3
	}
	return n
}

// style sets the colours that aren't set yet, all in one sequence.
func (e *Encoder) style(dst []byte, fg, bg ink, bold bool) []byte {
	if fg == e.fg && bg == e.bg && bold == e.bold {
		return dst
	}
	if fg == 0 && bg == 0 && !bold {
		e.fg, e.bg, e.bold = 0, 0, false
		return append(dst, "\x1b[m"...)
	}
	dst = append(dst, "\x1b["...)
	open := len(dst)
	if bold != e.bold {
		if bold {
			dst = append(dst, '1')
		} else {
			dst = append(dst, "22"...)
		}
	} else if !bold && brightInk(e.fg) && !brightInk(fg) {
		dst = append(dst, "22"...) // the Linux console makes 90 to 97 out of 30 to 37 and bold, and stays bold
	}
	if fg != e.fg {
		if len(dst) > open {
			dst = append(dst, ';')
		}
		dst = appendInk(dst, fg, false)
	}
	if bg != e.bg {
		if len(dst) > open {
			dst = append(dst, ';')
		}
		dst = appendInk(dst, bg, true)
	}
	e.fg, e.bg, e.bold = fg, bg, bold
	return append(dst, 'm')
}

func digits(n int) int {
	d := 1
	for n >= 10 {
		n /= 10
		d++
	}
	return d
}

func appendInt(dst []byte, n int) []byte {
	if n < 256 {
		return append(dst, decimals[n]...)
	}
	return append(append(dst, decimals[n/100]...), byte('0'+n/10%10), byte('0'+n%10))
}
