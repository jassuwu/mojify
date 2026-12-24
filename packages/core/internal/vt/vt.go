// Package vt is a small, strict terminal. It reads the bytes a program sends to its terminal and keeps
// the grid of cells they produce, so that what mojify draws can be checked and turned into pixels.
//
// It is made to judge output, not to be lived in. Where a real terminal shrugs and carries on, it also
// carries on, but writes down a Problem: bytes that are never right, sequences it doesn't know, styles
// a render.Cell can't hold, and things that are legal but that terminals do differently.
//
// Behaviour follows Ghostty 1.4 and xterm.js 5, which agree on everything it does silently.
package vt

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jass/mojify/packages/core/internal/render"
)

// Kind says how bad a Problem is.
type Kind uint8

const (
	// Malformed bytes mean nothing in any terminal.
	Malformed Kind = iota
	// Unknown sequences may mean something, but not to this package.
	Unknown
	// Lost styles are real but a render.Cell has no place for them: italics, underlines, blinking.
	Lost
	// Risky output is legal, and terminals differ in what they do with it.
	Risky
)

func (k Kind) String() string { return [...]string{"malformed", "unknown", "lost", "risky"}[k] }

// Problem is something in the output that a correct program would not send.
type Problem struct {
	Kind   Kind
	Offset int64  // of the last byte of the sequence, from the start of the stream
	Frame  int    // frames finished before it
	Seq    string // the offending bytes
	Why    string
}

func (p Problem) String() string {
	return fmt.Sprintf("%s at byte %d (frame %d): %s: %q", p.Kind, p.Offset, p.Frame, p.Why, p.Seq)
}

// maxProblems keeps a stream that is wrong everywhere from filling memory. Dropped counts the rest.
const maxProblems = 1000

type style struct {
	fg, bg       [3]uint8
	hasFG, hasBG bool
	bold         bool
	inverse      bool
	hidden       bool
}

// Terminal is the emulator. Write feeds it. The zero value is not usable, see New.
type Terminal struct {
	// OnFrame is called whenever a synchronized update ends (CSI ? 2026 l), with the screen as it is
	// then. The frame is the callee's to keep.
	OnFrame func(render.CharacterFrame)
	// Reply receives the answers to queries. Persona decides what they are; nil answers nothing.
	Reply   func([]byte)
	Persona *Persona
	// Palette holds the 256 indexed colours.
	Palette [256][3]uint8
	// DefaultFG and DefaultBG are only needed to swap colours: a cell without a colour of its own says so.
	DefaultFG, DefaultBG [3]uint8
	// CellW and CellH are reported to programs that ask.
	CellW, CellH int

	cols, rows int
	main, alt  screenState
	cur        *screenState

	sync, cursor, wrap bool
	last               rune // what REP repeats, 0 when terminals would disagree
	frames             int
	offset             int64
	problems           []Problem
	dropped            int

	state  parseState
	seq    []byte // the sequence being read, for messages
	params []param
	priv   byte
	inter  []byte
	str    []byte // OSC and DCS payload
	utf    [4]byte
	nutf   int
}

type screenState struct {
	cells       []render.Cell
	torn        []bool // half of a wide character that was overwritten and not drawn again
	x, y        int
	pending     bool // the last column was written; the next character wraps
	pen         style
	top, bottom int // scroll region, bottom exclusive
	saved       struct {
		x, y int
		pen  style
	}
}

// New makes a terminal with an empty screen of the given size.
func New(cols, rows int) *Terminal {
	t := &Terminal{
		Palette: XtermPalette(), DefaultFG: [3]uint8{230, 230, 230}, DefaultBG: [3]uint8{12, 12, 12},
		CellW: 10, CellH: 20, cols: max(1, cols), rows: max(1, rows), cursor: true, wrap: true,
	}
	t.main, t.alt = t.newScreen(), t.newScreen()
	t.cur = &t.main
	return t
}

func (t *Terminal) newScreen() screenState {
	return screenState{cells: make([]render.Cell, t.cols*t.rows), torn: make([]bool, t.cols*t.rows), bottom: t.rows}
}

// Size is the grid's size.
func (t *Terminal) Size() (cols, rows int) { return t.cols, t.rows }

// Resize changes the grid, keeping what still fits, as terminals do with the alternate screen.
func (t *Terminal) Resize(cols, rows int) {
	cols, rows = max(1, cols), max(1, rows)
	old := [2]screenState{t.main, t.alt}
	oc, or := t.cols, t.rows
	t.cols, t.rows = cols, rows
	for i, s := range []*screenState{&t.main, &t.alt} {
		n := t.newScreen()
		n.pen, n.saved = old[i].pen, old[i].saved
		n.x, n.y = min(old[i].x, cols-1), min(old[i].y, rows-1)
		for y := 0; y < min(rows, or); y++ {
			copy(n.cells[y*cols:(y+1)*cols], old[i].cells[y*oc:y*oc+min(cols, oc)])
			if c := &n.cells[y*cols+cols-1]; c.Wide {
				*c = render.Cell{}
			}
		}
		*s = n
	}
}

// Frame returns a copy of the screen.
func (t *Terminal) Frame() render.CharacterFrame {
	return render.CharacterFrame{Width: t.cols, Height: t.rows, Cells: append([]render.Cell(nil), t.cur.cells...)}
}

// Frames is the number of synchronized updates finished so far.
func (t *Terminal) Frames() int { return t.frames }

// Offset is how many bytes have been read. Inside OnFrame it is where the frame ended.
func (t *Terminal) Offset() int64 { return t.offset }

// Cursor is where the next character goes, whether the cursor shows, and whether the alternate screen is on.
func (t *Terminal) Cursor() (x, y int, visible, alternate bool) {
	return t.cur.x, t.cur.y, t.cursor, t.cur == &t.alt
}

// Synchronized reports whether a synchronized update is open.
func (t *Terminal) Synchronized() bool { return t.sync }

// Problems lists what was wrong, in order.
func (t *Terminal) Problems() []Problem { return t.problems }

// Dropped is how many problems came after the list was full.
func (t *Terminal) Dropped() int { return t.dropped }

// Finish reports what is still open at the end of a stream: a sequence cut short, an update never closed.
func (t *Terminal) Finish() {
	if t.state != ground || t.nutf > 0 {
		t.seq = append(t.seq, t.utf[:t.nutf]...)
		t.problem(Malformed, "the stream ends in the middle of a sequence")
	}
	if t.sync {
		t.problem(Malformed, "the stream ends inside a synchronized update")
	}
	t.tornCells()
}

// Check gives the problems as one error, leaving out the kinds listed, or nil.
func (t *Terminal) Check(ignore ...Kind) error {
	var lines []string
next:
	for _, p := range t.problems {
		for _, k := range ignore {
			if p.Kind == k {
				continue next
			}
		}
		if lines = append(lines, p.String()); len(lines) == 20 {
			break
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(lines, "\n"))
}

func (t *Terminal) problem(k Kind, format string, args ...any) {
	if len(t.problems) >= maxProblems {
		t.dropped++
		return
	}
	t.problems = append(t.problems, Problem{k, t.offset, t.frames, string(t.seq), fmt.Sprintf(format, args...)})
}

// --- writing cells ---

// blank is an erased cell: it keeps the pen's background, as every terminal with "bce" does.
func (s *screenState) blank() render.Cell {
	if !s.pen.hasBG {
		return render.Cell{}
	}
	return render.Cell{HasBG: true, BR: s.pen.bg[0], BG: s.pen.bg[1], BB: s.pen.bg[2]}
}

func (t *Terminal) cell(r rune) render.Cell {
	p := t.cur.pen
	if p.inverse {
		fg, bg := p.fg, p.bg
		if !p.hasFG {
			fg = t.DefaultFG
		}
		if !p.hasBG {
			bg = t.DefaultBG
		}
		p.fg, p.bg, p.hasFG, p.hasBG = bg, fg, true, true
	}
	if p.hidden {
		r = ' '
	}
	c := render.Cell{Ch: r, HasColor: p.hasFG, HasBG: p.hasBG, Bold: p.bold}
	if p.hasFG {
		c.R, c.G, c.B = p.fg[0], p.fg[1], p.fg[2]
	}
	if p.hasBG {
		c.BR, c.BG, c.BB = p.bg[0], p.bg[1], p.bg[2]
	}
	return c
}

// put writes one cell and blanks the other half of any wide character it cuts through.
func (t *Terminal) put(x, y int, c render.Cell) {
	s := t.cur
	i := y*t.cols + x
	old := s.cells[i]
	if old.Wide && !c.Wide && x+1 < t.cols && s.cells[i+1].Cont {
		s.cells[i+1], s.torn[i+1] = s.blank(), true
	}
	if old.Cont && !c.Cont && x > 0 && s.cells[i-1].Wide {
		s.cells[i-1], s.torn[i-1] = s.blank(), true
	}
	s.cells[i], s.torn[i] = c, false
}

func (t *Terminal) print(r rune) {
	s := t.cur
	w := RuneWidth(r)
	if w == 0 {
		t.problem(Lost, "a combining or invisible character joins the cell before it")
		return
	}
	if w > t.cols {
		t.problem(Risky, "a wide character on a screen one column wide")
		return
	}
	if s.pending {
		s.pending = false
		if t.wrap {
			s.x = 0
			t.lineFeed()
		}
	}
	if s.x+w > t.cols { // a wide character with one column left
		if !t.wrap {
			t.problem(Risky, "a wide character that doesn't fit in the last column")
			return
		}
		t.put(s.x, s.y, s.blank())
		s.x = 0
		t.lineFeed()
	}
	c := t.cell(r)
	c.Wide = w == 2
	t.put(s.x, s.y, c)
	if w == 2 {
		cont := c
		cont.Ch, cont.Wide, cont.Cont = 0, false, true
		t.put(s.x+1, s.y, cont)
		// put sees the wide half to its left and leaves it; the pair stands.
	}
	t.last = r
	if s.x += w; s.x >= t.cols {
		s.x = t.cols - 1
		s.pending = true
	}
}

// tornCells reports halves of wide characters that nobody redrew before the frame was shown.
func (t *Terminal) tornCells() {
	n, first := 0, 0
	for i, torn := range t.cur.torn {
		if torn {
			if n == 0 {
				first = i
			}
			n++
			t.cur.torn[i] = false
		}
	}
	if n > 0 {
		t.problem(Risky, "%d half-overwritten wide characters left on screen, first at row %d column %d: terminals differ in what they show there", n, first/t.cols+1, first%t.cols+1)
	}
}

func (t *Terminal) endFrame() {
	t.tornCells()
	t.frames++
	if t.OnFrame != nil {
		t.OnFrame(t.Frame())
	}
}

// --- moving and scrolling ---

func (t *Terminal) lineFeed() {
	s := t.cur
	s.pending = false
	switch {
	case s.y == s.bottom-1:
		t.scroll(s.top, s.bottom, 1)
	case s.y < t.rows-1:
		s.y++
	}
}

// scroll moves the rows from top to bottom up by n, or down when n is negative.
func (t *Terminal) scroll(top, bottom, n int) {
	s := t.cur
	height := bottom - top
	if n = min(max(n, -height), height); n == 0 {
		return
	}
	rows := s.cells[top*t.cols : bottom*t.cols]
	torn := s.torn[top*t.cols : bottom*t.cols]
	k := n * t.cols
	if n > 0 {
		copy(rows, rows[k:])
		copy(torn, torn[k:])
		rows, torn = rows[len(rows)-k:], torn[len(torn)-k:]
	} else {
		copy(rows[-k:], rows)
		copy(torn[-k:], torn)
		rows, torn = rows[:-k], torn[:-k]
	}
	b := s.blank()
	for i := range rows {
		rows[i], torn[i] = b, false
	}
}

func (t *Terminal) erase(from, to int) { // cell indexes, to exclusive
	b := t.cur.blank()
	for i := max(0, from); i < min(to, len(t.cur.cells)); i++ {
		t.put(i%t.cols, i/t.cols, b)
	}
}

func (t *Terminal) moveTo(row, col int) {
	s := t.cur
	if row < 0 || col < 0 || row >= t.rows || col >= t.cols {
		t.problem(Risky, "the cursor is sent to row %d column %d of a %dx%d screen", row+1, col+1, t.cols, t.rows)
	}
	s.y, s.x, s.pending = min(max(row, 0), t.rows-1), min(max(col, 0), t.cols-1), false
}

// shift moves the rest of the line right by n cells from the cursor, or left when n is negative.
func (t *Terminal) shift(n int) {
	s := t.cur
	row := append([]render.Cell(nil), s.cells[s.y*t.cols:(s.y+1)*t.cols]...)
	for x := s.x; x < t.cols; x++ {
		c := s.blank()
		if from := x - n; from >= s.x && from < t.cols {
			c = row[from]
		}
		s.cells[s.y*t.cols+x] = c
	}
	// Whatever pair was cut by the edge or the cursor is gone.
	line := s.cells[s.y*t.cols : (s.y+1)*t.cols]
	for x := range line {
		if line[x].Wide && (x+1 >= t.cols || !line[x+1].Cont) || line[x].Cont && (x == 0 || !line[x-1].Wide) {
			line[x] = s.blank()
			s.torn[s.y*t.cols+x] = true
		}
	}
	s.pending = false
}

// --- bytes in ---

// Write feeds output to the terminal. It never fails.
func (t *Terminal) Write(p []byte) (int, error) {
	for _, b := range p {
		t.feed(b)
		t.offset++
	}
	return len(p), nil
}

// WriteString is Write.
func (t *Terminal) WriteString(s string) (int, error) { return t.Write([]byte(s)) }

func (t *Terminal) text(b byte) {
	if t.nutf == 0 && b < utf8.RuneSelf {
		t.seq = append(t.seq[:0], b)
		t.print(rune(b))
		return
	}
	t.utf[t.nutf] = b
	t.nutf++
	if !utf8.FullRune(t.utf[:t.nutf]) {
		return
	}
	r, n := utf8.DecodeRune(t.utf[:t.nutf])
	t.seq = append(t.seq[:0], t.utf[:t.nutf]...)
	rest := append([]byte(nil), t.utf[n:t.nutf]...)
	t.nutf = 0
	if r == utf8.RuneError && n == 1 {
		t.problem(Malformed, "not utf-8")
	}
	t.print(r)
	for _, b := range rest {
		t.feed(b)
	}
}
