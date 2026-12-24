package vt

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// Persona is how a certain terminal answers questions, and the environment it gives its programs.
type Persona struct {
	Name string
	Env  []string // TERM, TERM_PROGRAM and so on

	da1, da2   string
	version    string // XTVERSION, "" stays silent
	sync       int    // DECRPM for mode 2026: 2 known, 0 not known, -1 silent
	style      func(params string) string
	sizes      bool // CSI 14, 16 and 18 t
	colours    bool // OSC 10 and 11
	keyboard   bool // CSI ? u
	positional bool // CSI 6 n
}

// Personas are the terminals `lab play` can pretend to be. The answers of Ghostty and xterm.js were read
// from their source; Apple Terminal's are what others report of it. apple-old is the one
// before macOS 26, with 256 colours, ssh a plain terminal at the other end of a line. Mute answers nothing at all.
func Personas() []*Persona {
	utf8 := "LANG=en_US.UTF-8"
	return []*Persona{
		{Name: "ghostty", Env: []string{"TERM=xterm-ghostty", "TERM_PROGRAM=ghostty", "TERM_PROGRAM_VERSION=1.4.0", "COLORTERM=truecolor", utf8},
			da1: "62;22;52", da2: "1;10;0", version: "ghostty 1.4.0", sync: 2, sizes: true, colours: true, keyboard: true, positional: true,
			style: func(p string) string { return p }},
		{Name: "xterm.js", Env: []string{"TERM=xterm-256color", "TERM_PROGRAM=vscode", "TERM_PROGRAM_VERSION=1.130.0", "COLORTERM=truecolor", utf8},
			da1: "1;2", da2: "0;276;0", sync: 2, sizes: true, colours: true, positional: true,
			style: func(string) string { return "0" }},
		{Name: "apple", Env: []string{"TERM=xterm-256color", "TERM_PROGRAM=Apple_Terminal", "TERM_PROGRAM_VERSION=470", "COLORTERM=truecolor", utf8},
			da1: "1;2", da2: "1;95;0", sync: -1, colours: true, positional: true},
		{Name: "apple-old", Env: []string{"TERM=xterm-256color", "TERM_PROGRAM=Apple_Terminal", "TERM_PROGRAM_VERSION=455", utf8},
			da1: "1;2", da2: "1;95;0", sync: -1, colours: true, positional: true},
		{Name: "ssh", Env: []string{"TERM=xterm-256color", "SSH_CONNECTION=192.0.2.1 5000 192.0.2.2 22", utf8},
			da1: "1;2", da2: "0;0;0", sync: -1, positional: true},
		{Name: "mute", Env: []string{"TERM=xterm-256color", "COLORTERM=truecolor", utf8}, sync: -1},
	}
}

// PersonaByName finds one of Personas.
func PersonaByName(name string) (*Persona, error) {
	var names []string
	for _, p := range Personas() {
		if p.Name == name {
			return p, nil
		}
		names = append(names, p.Name)
	}
	return nil, fmt.Errorf("unknown terminal %q; have %s", name, strings.Join(names, ", "))
}

func (t *Terminal) reply(format string, args ...any) {
	if t.Reply != nil {
		t.Reply([]byte(fmt.Sprintf(format, args...)))
	}
}

// query answers a control sequence that asks something.
func (t *Terminal) query(final byte) {
	p := t.Persona
	n := t.arg(0, 0, false)
	known := true
	switch {
	case final == 'c' && t.priv == 0:
		if p != nil && p.da1 != "" {
			t.reply("\x1b[?%sc", p.da1)
		}
	case final == 'c' && t.priv == '>':
		if p != nil && p.da2 != "" {
			t.reply("\x1b[>%sc", p.da2)
		}
	case final == 'n' && t.priv == 0 && n == 6:
		if p != nil && p.positional {
			t.reply("\x1b[%d;%dR", t.cur.y+1, t.cur.x+1)
		}
	case final == 'n' && t.priv == 0 && n == 5:
		if p != nil && p.positional {
			t.reply("\x1b[0n")
		}
	case final == 'q':
		if p != nil && p.version != "" {
			t.reply("\x1bP>|%s\x1b\\", p.version)
		}
	case final == 'p':
		if p == nil || p.sync < 0 {
			break
		}
		state := 0
		if n == 2026 && p.sync > 0 {
			if state = 2; t.sync {
				state = 1
			}
		}
		t.reply("\x1b[?%d;%d$y", n, state)
	case final == 't' && (n == 14 || n == 16 || n == 18):
		if p == nil || !p.sizes {
			break
		}
		switch n {
		case 14:
			t.reply("\x1b[4;%d;%dt", t.rows*t.CellH, t.cols*t.CellW)
		case 16:
			t.reply("\x1b[6;%d;%dt", t.CellH, t.CellW)
		case 18:
			t.reply("\x1b[8;%d;%dt", t.rows, t.cols)
		}
	case final == 't' && (n == 22 || n == 23): // keep and restore the title
	case final == 'u':
		if p != nil && p.keyboard {
			t.reply("\x1b[?0u")
		}
	default:
		known = false
	}
	if !known {
		t.problem(Unknown, "a question")
	}
}

func (t *Terminal) osc(s []byte) {
	code, rest, _ := bytes.Cut(s, []byte(";"))
	n, err := strconv.Atoi(string(code))
	if err != nil {
		t.problem(Malformed, "an operating system command without a number")
		return
	}
	switch n {
	case 0, 1, 2, 7, 8, 9, 22, 104, 110, 111, 112, 133, 777, 1337: // titles, links, notes, resets
	case 10, 11:
		if string(rest) != "?" {
			t.problem(Lost, "the default colours are changed")
			return
		}
		if t.Persona != nil && t.Persona.colours {
			c := t.DefaultFG
			if n == 11 {
				c = t.DefaultBG
			}
			t.reply("\x1b]%d;rgb:%02x%02x/%02x%02x/%02x%02x\x1b\\", n, c[0], c[0], c[1], c[1], c[2], c[2])
		}
	case 4:
		if !bytes.HasSuffix(rest, []byte("?")) {
			t.problem(Lost, "the palette is changed")
			return
		}
		idx, _, _ := bytes.Cut(rest, []byte(";"))
		if i, err := strconv.Atoi(string(idx)); err == nil && i >= 0 && i < 256 && t.Persona != nil && t.Persona.colours {
			c := t.Palette[i]
			t.reply("\x1b]4;%d;rgb:%02x%02x/%02x%02x/%02x%02x\x1b\\", i, c[0], c[0], c[1], c[1], c[2], c[2])
		}
	default:
		t.problem(Unknown, "operating system command %d", n)
	}
}

func (t *Terminal) dcs(s []byte) {
	switch {
	case bytes.Equal(s, []byte("$qm")):
		if t.Persona != nil && t.Persona.style != nil {
			t.reply("\x1bP1$r%sm\x1b\\", t.Persona.style(t.cur.pen.sgr()))
		}
	case bytes.HasPrefix(s, []byte("+q")):
		if t.Persona != nil && t.Persona.style != nil {
			t.reply("\x1bP0+r\x1b\\")
		}
	default:
		t.problem(Unknown, "a device control string")
	}
}

// sgr writes the pen the way DECRQSS wants it back.
func (p style) sgr() string {
	s := "0"
	if p.bold {
		s += ";1"
	}
	if p.inverse {
		s += ";7"
	}
	if p.hasFG {
		s += fmt.Sprintf(";38:2::%d:%d:%d", p.fg[0], p.fg[1], p.fg[2])
	}
	if p.hasBG {
		s += fmt.Sprintf(";48:2::%d:%d:%d", p.bg[0], p.bg[1], p.bg[2])
	}
	return s
}
