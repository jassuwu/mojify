package termcaps

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// fakeTerm is just enough of a terminal to answer a probe: it reads a byte
// stream, tracks the cursor column, and replies the way its fields say.
type fakeTerm struct {
	name     string // XTVERSION answer, "" stays silent
	da1, da2 string
	sgr      func(params string) string // DECRQSS m payload for the last colour
	refuse   bool                       // answers DECRQSS with "invalid"
	sync     int                        // DECRPM value, -1 stays silent
	cell     string                     // "18;9"
	area     string
	width    func(r rune) int
	noREP    bool
	noCPR    bool
	noDA1    bool
	mute     bool

	col     int
	last    rune
	colour  string
	pending []byte
	printed string
}

func modern(name string) *fakeTerm {
	return &fakeTerm{
		name: name, da1: "62;22;52", da2: "1;10;0", sync: 2, cell: "18;9",
		sgr: func(p string) string { return "0;38:2::" + strings.ReplaceAll(p, ";", ":") },
	}
}

func normalWidth(r rune) int {
	if r >= 0x1f300 && r <= 0x1faff {
		return 2
	}
	return 1
}

// feed takes output and returns the terminal's replies.
func (f *fakeTerm) feed(p []byte) string {
	f.pending = append(f.pending, p...)
	var out strings.Builder
	for len(f.pending) > 0 {
		n := f.step(f.pending, &out)
		if n == 0 {
			break
		}
		f.pending = f.pending[n:]
	}
	if f.mute {
		return ""
	}
	return out.String()
}

func (f *fakeTerm) step(b []byte, out *strings.Builder) int {
	switch {
	case b[0] == '\r':
		f.col = 0
		return 1
	case b[0] != 0x1b:
		if b[0] < 0x20 {
			return 1
		}
		if !utf8.FullRune(b) {
			return 0
		}
		r, n := utf8.DecodeRune(b)
		f.print(r)
		return n
	case len(b) < 2:
		return 0
	case b[1] == '[':
		for i := 2; i < len(b); i++ {
			if b[i] >= 0x40 && b[i] <= 0x7e {
				f.csi(string(b[2:i]), b[i], out)
				return i + 1
			}
		}
		return 0
	case b[1] == 'P' || b[1] == ']' || b[1] == '_':
		end := strings.Index(string(b), "\x1b\\")
		if bel := strings.IndexByte(string(b), 7); bel > 0 && (end < 0 || bel < end) {
			return bel + 1
		}
		if end < 0 {
			return 0
		}
		if string(b[2:end]) == "$qm" {
			if f.refuse {
				out.WriteString("\x1bP0$r\x1b\\")
			} else if f.sgr != nil {
				out.WriteString("\x1bP1$r" + f.sgr(f.colour) + "m\x1b\\")
			}
		}
		return end + 2
	case b[1] == '(' || b[1] == ')':
		return min(3, len(b))
	}
	return 2
}

func (f *fakeTerm) print(r rune) {
	w := normalWidth(r)
	if f.width != nil {
		w = f.width(r)
	}
	f.col += w
	f.last = r
	f.printed += string(r)
}

func (f *fakeTerm) csi(params string, final byte, out *strings.Builder) {
	switch final {
	case 'q':
		if params == ">" && f.name != "" {
			out.WriteString("\x1bP>|" + f.name + "\x1b\\")
		}
	case 'c':
		if strings.HasPrefix(params, ">") {
			if f.da2 != "" {
				out.WriteString("\x1b[>" + f.da2 + "c")
			}
		} else if !f.noDA1 {
			out.WriteString("\x1b[?" + f.da1 + "c")
		}
	case 'm':
		if c, ok := strings.CutPrefix(params, "38;2;"); ok {
			f.colour = c
		}
	case 'p':
		if params == "?2026$" && f.sync >= 0 {
			fmt.Fprintf(out, "\x1b[?2026;%d$y", f.sync)
		}
	case 't':
		if params == "16" && f.cell != "" {
			out.WriteString("\x1b[6;" + f.cell + "t")
		}
		if params == "14" && f.area != "" {
			out.WriteString("\x1b[4;" + f.area + "t")
		}
	case 'n':
		if params == "6" && !f.noCPR {
			fmt.Fprintf(out, "\x1b[1;%dR", f.col+1)
		}
	case 'b':
		if !f.noREP {
			for i := 0; i < 3; i++ {
				f.print(f.last)
			}
		}
	}
}

// fakeConn plays a fakeTerm back to the probe in pieces.
type fakeConn struct {
	term   *fakeTerm
	keys   string // typed in the middle of the answer
	chunk  int    // bytes per read, 0 is all at once
	cut    int    // stop after this many bytes, 0 never
	window [4]int

	queue []byte
	wrote int
}

func (c *fakeConn) Write(p []byte) (int, error) {
	c.wrote++
	answer := c.term.feed(p)
	// Keys arrive between two replies: a tty never splits a write that small.
	at := strings.Index(answer[len(answer)/2:], "\x1b[")
	if at < 0 {
		at = 0
	}
	at += len(answer) / 2
	answer = answer[:at] + c.keys + answer[at:]
	if c.cut > 0 && c.cut < len(answer) {
		answer = answer[:c.cut]
	}
	c.queue = append(c.queue, answer...)
	return len(p), nil
}

func (c *fakeConn) ReadBefore(p []byte, _ time.Time) (int, error) {
	if len(c.queue) == 0 {
		return 0, errTimeout
	}
	n := len(c.queue)
	if c.chunk > 0 {
		n = min(n, c.chunk)
	}
	n = copy(p, c.queue[:n])
	c.queue = c.queue[n:]
	return n, nil
}

func (c *fakeConn) WindowPixels() (int, int, int, int) {
	return c.window[0], c.window[1], c.window[2], c.window[3]
}

func env(pairs ...string) func(string) string {
	m := map[string]string{"TERM": "xterm-256color", "LANG": "en_US.UTF-8"}
	for i := 0; i+1 < len(pairs); i += 2 {
		m[pairs[i]] = pairs[i+1]
	}
	return func(k string) string { return m[k] }
}
