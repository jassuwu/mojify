package vt

import "bytes"

type parseState uint8

const (
	ground parseState = iota
	escape
	escapeInter
	csi
	osc
	dcs
	otherString // APC, PM and SOS: swallowed
	stringEscape
)

// param is one number of a CSI sequence. sub marks one that follows a colon.
type param struct {
	v        int
	set, sub bool
}

const maxSeq = 1 << 20 // an OSC or DCS longer than this is a runaway

func (t *Terminal) feed(b byte) {
	if t.nutf > 0 && b < 0x80 { // a multi-byte character was cut short
		t.seq = append(t.seq[:0], t.utf[:t.nutf]...)
		t.nutf = 0
		t.problem(Malformed, "a utf-8 character is cut short")
		t.print(0xFFFD)
	}
	switch t.state {
	case ground:
		switch {
		case b == 0x1B:
			t.startSequence()
		case b < 0x20 || b == 0x7F:
			t.seq = append(t.seq[:0], b)
			t.control(b)
		default:
			t.text(b)
		}
		return
	case osc, dcs, otherString:
		t.stringByte(b)
		return
	case stringEscape:
		t.seq = append(t.seq, b)
		if b == '\\' {
			t.endString()
			return
		}
		t.problem(Malformed, "a string is broken off by another escape sequence")
		t.startSequence()
		t.feed(b)
		return
	}

	// Inside an escape or CSI sequence.
	switch b {
	case 0x18, 0x1A:
		t.seq = append(t.seq, b)
		t.problem(Malformed, "a sequence is cancelled")
		t.state = ground
		return
	case 0x1B:
		t.problem(Malformed, "a sequence is broken off by another")
		t.startSequence()
		return
	}
	if b < 0x20 {
		t.problem(Malformed, "a control character inside a sequence")
		t.control(b)
		return
	}
	t.seq = append(t.seq, b)
	switch t.state {
	case escape:
		switch {
		case b == '[':
			t.state = csi
			t.params, t.priv, t.inter = t.params[:0], 0, t.inter[:0]
		case b == ']':
			t.state, t.str = osc, t.str[:0]
		case b == 'P':
			t.state, t.str = dcs, t.str[:0]
		case b == '_' || b == '^' || b == 'X':
			t.state, t.str = otherString, t.str[:0]
		case b < 0x30:
			t.state = escapeInter
		default:
			t.state = ground
			t.esc(b)
		}
	case escapeInter:
		if b >= 0x30 {
			t.state = ground
			if s := string(t.seq[1:]); s != "(B" && s != ")B" { // plain ASCII, which it already is
				t.problem(Unknown, "an escape sequence")
			}
		}
	case csi:
		t.csiByte(b)
	}
}

func (t *Terminal) startSequence() {
	t.state = escape
	t.seq = append(t.seq[:0], 0x1B)
}

func (t *Terminal) csiByte(b byte) {
	switch {
	case b >= '0' && b <= '9':
		if len(t.params) == 0 {
			t.params = append(t.params, param{})
		}
		p := &t.params[len(t.params)-1]
		p.v, p.set = min(p.v*10+int(b-'0'), 1<<24), true
	case b == ';' || b == ':':
		if len(t.params) == 0 {
			t.params = append(t.params, param{})
		}
		t.params = append(t.params, param{sub: b == ':'})
	case b >= '<' && b <= '?':
		if len(t.params) > 0 || t.priv != 0 {
			t.problem(Malformed, "a private marker in the middle of a sequence")
		}
		t.priv = b
	case b < 0x30:
		t.inter = append(t.inter, b)
	case b >= 0x40 && b <= 0x7E:
		t.state = ground
		t.dispatch(b)
	default:
		t.state = ground
		t.problem(Malformed, "a byte that can't be in a control sequence")
	}
}

func (t *Terminal) stringByte(b byte) {
	switch {
	case b == 0x1B:
		t.state = stringEscape
	case b == 0x07:
		t.endString()
	case b == 0x18 || b == 0x1A:
		t.problem(Malformed, "a string is cancelled")
		t.state = ground
	case len(t.str) >= maxSeq:
		t.problem(Malformed, "a string that never ends")
		t.state = ground
	default:
		if len(t.seq) < 60 { // enough of it for a message
			t.seq = append(t.seq, b)
		}
		t.str = append(t.str, b)
	}
}

func (t *Terminal) endString() {
	kind := byte(0)
	if len(t.seq) > 1 {
		kind = t.seq[1]
	}
	t.state = ground
	t.last = 0
	switch kind {
	case ']':
		t.osc(t.str)
	case 'P':
		t.dcs(t.str)
	default:
		t.problem(Unknown, "an application string")
	}
}

func (t *Terminal) control(b byte) {
	s := t.cur
	t.last = 0
	switch b {
	case '\r':
		s.x, s.pending = 0, false
	case '\n', 0x0B, 0x0C:
		t.lineFeed()
	case '\b':
		if s.x > 0 {
			s.x--
		}
		s.pending = false
	case '\t':
		s.x, s.pending = min(t.cols-1, (s.x/8+1)*8), false
	case 0x07: // the bell
	default:
		t.problem(Malformed, "a control character with no meaning here")
	}
}

func (t *Terminal) esc(b byte) {
	s := t.cur
	t.last = 0
	switch b {
	case '7':
		s.saved.x, s.saved.y, s.saved.pen = s.x, s.y, s.pen
	case '8':
		s.x, s.y, s.pen, s.pending = min(s.saved.x, t.cols-1), min(s.saved.y, t.rows-1), s.saved.pen, false
	case 'c':
		t.main, t.alt = t.newScreen(), t.newScreen()
		t.cur, t.sync, t.cursor, t.wrap = &t.main, false, true, true
	case 'D':
		t.lineFeed()
	case 'E':
		s.x = 0
		t.lineFeed()
	case 'M':
		if s.y == s.top {
			t.scroll(s.top, s.bottom, -1)
		} else if s.y > 0 {
			s.y--
		}
	case '=', '>': // keypad modes
	case '\\': // a stray string end is harmless
	default:
		t.problem(Unknown, "an escape sequence")
	}
}

// arg is the i'th number, or def when it is missing. zeroIsDef treats 0 as missing, as counts do.
func (t *Terminal) arg(i, def int, zeroIsDef bool) int {
	if i >= len(t.params) || !t.params[i].set || zeroIsDef && t.params[i].v == 0 {
		return def
	}
	return t.params[i].v
}

func (t *Terminal) dispatch(final byte) {
	s := t.cur
	last := t.last
	t.last = 0
	count := t.arg(0, 1, true)
	want := func(n int) {
		if len(t.params) > n {
			t.problem(Malformed, "%d numbers where at most %d belong", len(t.params), n)
		}
		for _, p := range t.params {
			if p.sub {
				t.problem(Malformed, "a colon where none belongs")
				return
			}
		}
	}
	if len(t.inter) > 0 || t.priv != 0 {
		t.dispatchPrivate(final)
		return
	}
	switch final {
	case 'm':
		t.sgr()
		return
	case 'H', 'f':
		want(2)
		t.moveTo(count-1, t.arg(1, 1, true)-1)
	case 'A':
		want(1)
		s.y, s.pending = max(0, s.y-count), false
	case 'B', 'e':
		want(1)
		t.step(0, count)
	case 'C', 'a':
		want(1)
		t.step(count, 0)
	case 'D':
		want(1)
		s.x, s.pending = max(0, s.x-count), false
	case 'E':
		want(1)
		t.step(0, count)
		s.x = 0
	case 'F':
		want(1)
		s.x, s.y, s.pending = 0, max(0, s.y-count), false
	case 'G', '`':
		want(1)
		t.moveTo(s.y, count-1)
	case 'd':
		want(1)
		t.moveTo(count-1, s.x)
	case 'J':
		want(1)
		at := s.y*t.cols + s.x
		switch t.arg(0, 0, false) {
		case 0:
			t.erase(at, len(s.cells))
		case 1:
			t.erase(0, at+1)
		case 2:
			t.erase(0, len(s.cells))
		case 3: // the scrollback, of which there is none
		default:
			t.problem(Unknown, "a way to erase the screen")
		}
	case 'K':
		want(1)
		row := s.y * t.cols
		switch t.arg(0, 0, false) {
		case 0:
			t.erase(row+s.x, row+t.cols)
		case 1:
			t.erase(row, row+s.x+1)
		case 2:
			t.erase(row, row+t.cols)
		default:
			t.problem(Unknown, "a way to erase the line")
		}
		if s.pending {
			t.problem(Risky, "a line is erased while the cursor hangs past its end: terminals differ on the last cell")
		}
	case 'X':
		want(1)
		at := s.y*t.cols + s.x
		t.erase(at, min(at+count, (s.y+1)*t.cols))
	case 'b':
		want(1)
		if last == 0 {
			t.problem(Risky, "repeat without a character right before it: some terminals repeat the last one, others nothing")
			return
		}
		for range min(count, t.cols*t.rows) {
			t.print(last)
		}
	case '@':
		want(1)
		t.shift(count)
	case 'P':
		want(1)
		t.shift(-count)
	case 'L', 'M':
		want(1)
		if s.y >= s.top && s.y < s.bottom {
			n := count
			if final == 'L' {
				n = -n
			}
			t.scroll(s.y, s.bottom, n)
			s.x, s.pending = 0, false
		}
	case 'S':
		want(1)
		t.scroll(s.top, s.bottom, count)
	case 'T':
		want(1)
		t.scroll(s.top, s.bottom, -count)
	case 'r':
		want(2)
		top, bottom := count-1, t.arg(1, t.rows, true)
		if top >= bottom || bottom > t.rows {
			t.problem(Risky, "a scroll region that doesn't fit the screen")
			return
		}
		s.top, s.bottom = top, bottom
		s.x, s.y, s.pending = 0, 0, false
	case 's':
		s.saved.x, s.saved.y, s.saved.pen = s.x, s.y, s.pen
	case 'u':
		s.x, s.y, s.pen, s.pending = min(s.saved.x, t.cols-1), min(s.saved.y, t.rows-1), s.saved.pen, false
	case 'h', 'l':
		t.problem(Unknown, "an ANSI mode")
	case 'c', 'n', 't':
		t.query(final)
	default:
		t.problem(Unknown, "a control sequence")
	}
}

// step moves the cursor right and down, reporting a bump against the edge.
func (t *Terminal) step(dx, dy int) {
	s := t.cur
	if s.x+dx >= t.cols || s.y+dy >= t.rows {
		t.problem(Risky, "the cursor is moved past the edge of a %dx%d screen", t.cols, t.rows)
	}
	s.x, s.y, s.pending = min(s.x+dx, t.cols-1), min(s.y+dy, t.rows-1), false
}

func (t *Terminal) dispatchPrivate(final byte) {
	switch {
	case t.priv == '?' && len(t.inter) == 0 && (final == 'h' || final == 'l'):
		if len(t.params) == 0 {
			t.problem(Malformed, "a mode without a number")
		}
		for _, p := range t.params {
			t.mode(p.v, final == 'h')
		}
	case final == 'q' && t.priv == 0 && bytes.Equal(t.inter, []byte(" ")): // cursor shape
	case t.priv == '>' && final == 'm', final == 'u' && (t.priv == '>' || t.priv == '<' || t.priv == '='):
		// keyboard protocols: nothing to see
	case final == 'p' && t.priv == '?' && bytes.Equal(t.inter, []byte("$")),
		final == 'q' && t.priv == '>', final == 'c', final == 'u' && t.priv == '?', final == 'n':
		t.query(final)
	default:
		t.problem(Unknown, "a control sequence")
	}
}

func (t *Terminal) mode(n int, on bool) {
	switch n {
	case 2026:
		if on {
			if t.sync {
				t.problem(Risky, "a synchronized update is opened inside another: the first end closes both")
			}
			t.sync = true
			return
		}
		// Closing one that isn't open is a good habit on the way out, and not a frame.
		if t.sync {
			t.sync = false
			t.endFrame()
		}
	case 7:
		t.wrap = on
	case 25:
		t.cursor = on
	case 1049, 47, 1047:
		if on == (t.cur == &t.alt) {
			return
		}
		if on {
			t.main.saved.x, t.main.saved.y, t.main.saved.pen = t.main.x, t.main.y, t.main.pen
			pen := t.main.pen
			t.alt = t.newScreen()
			t.alt.pen, t.alt.x, t.alt.y = pen, t.main.x, t.main.y
			t.cur = &t.alt
		} else {
			pen := t.alt.pen
			t.cur = &t.main
			if t.main.pen = pen; n == 1049 {
				t.main.pen, t.main.x, t.main.y = t.main.saved.pen, t.main.saved.x, t.main.saved.y
			}
		}
	case 1, 12, 1000, 1002, 1003, 1004, 1005, 1006, 1007, 1015, 1016, 1034, 2004, 2031, 2048:
		// keys, mouse, focus, paste and reports: nothing to see
	default:
		t.problem(Unknown, "mode %d", n)
	}
}

// sgr changes the pen.
func (t *Terminal) sgr() {
	pen := &t.cur.pen
	if len(t.params) == 0 {
		*pen = style{}
		return
	}
	for i := 0; i < len(t.params); {
		p := t.params[i]
		next := i + 1
		for next < len(t.params) && t.params[next].sub {
			next++
		}
		subs := t.params[i+1 : next]
		if len(subs) > 0 && p.v != 38 && p.v != 48 && p.v != 58 && p.v != 4 {
			t.problem(Malformed, "a colon after style %d", p.v)
		}
		switch {
		case p.v == 0:
			*pen = style{}
		case p.v == 1:
			pen.bold = true
		case p.v == 22:
			pen.bold = false
		case p.v == 7:
			pen.inverse = true
		case p.v == 27:
			pen.inverse = false
		case p.v == 8:
			pen.hidden = true
		case p.v == 28:
			pen.hidden = false
		case p.v >= 30 && p.v <= 37:
			pen.fg, pen.hasFG = t.Palette[p.v-30], true
		case p.v >= 90 && p.v <= 97:
			pen.fg, pen.hasFG = t.Palette[p.v-90+8], true
		case p.v == 39:
			pen.fg, pen.hasFG = [3]uint8{}, false
		case p.v >= 40 && p.v <= 47:
			pen.bg, pen.hasBG = t.Palette[p.v-40], true
		case p.v >= 100 && p.v <= 107:
			pen.bg, pen.hasBG = t.Palette[p.v-100+8], true
		case p.v == 49:
			pen.bg, pen.hasBG = [3]uint8{}, false
		case p.v == 38 || p.v == 48 || p.v == 58:
			c, used, ok := t.colour(subs, t.params[next:])
			next += used
			if !ok {
				i = len(t.params)
				continue
			}
			switch p.v {
			case 38:
				pen.fg, pen.hasFG = c, true
			case 48:
				pen.bg, pen.hasBG = c, true
			}
		case p.v == 2 || p.v == 3 || p.v == 4 || p.v == 5 || p.v == 6 || p.v == 9 || p.v == 21 || p.v == 53:
			if p.v == 4 && len(subs) == 1 && subs[0].v == 0 {
				break
			}
			t.problem(Lost, "style %d can't be held in a cell", p.v)
		case p.v == 23 || p.v == 24 || p.v == 25 || p.v == 29 || p.v == 55 || p.v == 59: // ends of those
		default:
			t.problem(Unknown, "style %d", p.v)
		}
		i = next
	}
}

// colour reads what follows a 38 or 48: subs when written with colons, rest when with semicolons.
func (t *Terminal) colour(subs, rest []param) (c [3]uint8, used int, ok bool) {
	args, colons := rest, false
	if len(subs) > 0 {
		args, colons = subs, true
	}
	if len(args) == 0 {
		t.problem(Malformed, "a colour with nothing after it")
		return c, 0, false
	}
	switch args[0].v {
	case 5:
		if len(args) < 2 || !args[1].set {
			t.problem(Malformed, "an indexed colour without an index")
			return c, 0, false
		}
		if args[1].v > 255 {
			t.problem(Malformed, "colour index %d", args[1].v)
			return c, 2, false
		}
		if !colons {
			used = 2
		}
		return t.Palette[args[1].v], used, true
	case 2:
		vals := args[1:]
		if colons && len(vals) >= 4 {
			vals = vals[1:] // the colour space comes first in the long form
		}
		if len(vals) < 3 {
			t.problem(Malformed, "a colour with %d parts", len(vals))
			return c, 0, false
		}
		for k := range c {
			if !vals[k].set {
				t.problem(Malformed, "a colour with an empty part")
			}
			if vals[k].v > 255 {
				t.problem(Malformed, "a colour part of %d", vals[k].v)
			}
			c[k] = uint8(min(vals[k].v, 255))
		}
		if !colons {
			used = 4
		}
		return c, used, true
	}
	t.problem(Malformed, "a colour of kind %d", args[0].v)
	return c, 0, false
}
