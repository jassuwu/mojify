package termcaps

import (
	"io"
	"strconv"
	"strings"
)

// replies collects what the terminal said.
type replies struct {
	name       string // XTVERSION, raw: "ghostty 1.4.0", "kitty(0.51.1)"
	da1        string // "62;22;52"
	da2        string // "1;10;0"
	sgr        string // DECRQSS m, raw, "" when unanswered or refused
	sync       int    // DECRPM value for 2026: 1 and 2 mean supported
	cell       [2]int // w, h from CSI 16 t
	area       [2]int // w, h from CSI 14 t
	background string // OSC 11, "rgb:1616/1616/1e1e"
	columns    []int  // cursor columns, in the order they were asked for
	done       bool   // DA1 arrived, and it was asked for last
}

// parser splits a terminal's input into replies and keys, one byte at a time.
// Replies and keys share the wire, and both can start with ESC.
type parser struct {
	replies
	wantColumns int    // cursor reports still expected; F3 with a modifier looks the same
	held        []byte // an unfinished sequence
	str         bool   // held is a DCS or OSC string
	keys        []byte
}

const maxHeld = 4096 // longer than any reply, so a stuck string can't eat all keys

func (p *parser) feed(b byte) {
	if len(p.held) == 0 {
		if b == 0x1b {
			p.held = append(p.held, b)
			return
		}
		p.keys = append(p.keys, b)
		return
	}
	if len(p.held) >= maxHeld { // garbage: drop it, start again
		p.held, p.str = p.held[:0], false
		p.feed(b)
		return
	}

	if p.str {
		p.feedString(b)
		return
	}

	switch len(p.held) {
	case 1:
		if b == '[' || b == 'P' || b == ']' {
			p.held = append(p.held, b)
			return
		}
		p.release()
		p.feed(b) // ESC ESC [ A is alt+up: let the second ESC start over
		return
	case 2:
		// Alt+shift+P and alt+] also start like this. A reply goes on with one
		// of these characters; typing rarely does.
		switch p.held[1] {
		case 'P':
			if strings.IndexByte(">01!", b) >= 0 {
				p.held, p.str = append(p.held, b), true
				return
			}
			p.release()
			p.feed(b)
			return
		case ']':
			if b >= '0' && b <= '9' {
				p.held, p.str = append(p.held, b), true
				return
			}
			p.release()
			p.feed(b)
			return
		}
	}

	switch { // inside CSI
	case b >= 0x20 && b <= 0x3f:
		p.held = append(p.held, b)
	case b >= 0x40 && b <= 0x7e:
		p.held = append(p.held, b)
		if !p.csi(string(p.held[2:len(p.held)-1]), b) {
			p.release()
		}
		p.held = p.held[:0]
	default: // not a sequence after all
		p.release()
		p.feed(b)
	}
}

func (p *parser) feedString(b byte) {
	last := p.held[len(p.held)-1]
	switch {
	case b == 0x07, b == '\\' && last == 0x1b:
		p.string(strings.TrimSuffix(string(p.held[1:]), "\x1b"))
		p.held, p.str = p.held[:0], false
	case last == 0x1b: // the string was cut short and something new began
		p.held, p.str = append(p.held[:0], 0x1b), false
		p.feed(b)
	default:
		p.held = append(p.held, b)
	}
}

// release hands held bytes over as keys.
func (p *parser) release() {
	p.keys = append(p.keys, p.held...)
	p.held, p.str = p.held[:0], false
}

// escapeKey is called when no more bytes are waiting: a lone ESC is the key.
func (p *parser) escapeKey() {
	if len(p.held) == 1 {
		p.release()
	}
}

// csi takes one finished CSI sequence and reports whether it was a reply.
func (p *parser) csi(params string, final byte) bool {
	switch final {
	case 'c':
		switch {
		case strings.HasPrefix(params, "?"):
			p.da1, p.done = params[1:], true
			return true
		case strings.HasPrefix(params, ">"):
			p.da2 = params[1:]
			return true
		}
	case 'y': // CSI ? mode ; value $ y
		if n := ints(strings.TrimSuffix(strings.TrimPrefix(params, "?"), "$")); len(n) == 2 && strings.HasSuffix(params, "$") {
			if n[0] == 2026 {
				p.sync = n[1]
			}
			return true
		}
	case 'R':
		if n := ints(params); len(n) == 2 && p.wantColumns > 0 {
			p.wantColumns--
			p.columns = append(p.columns, n[1])
			return true
		}
	case 't':
		if n := ints(params); len(n) == 3 {
			switch n[0] {
			case 4:
				p.area = [2]int{n[2], n[1]}
				return true
			case 6:
				p.cell = [2]int{n[2], n[1]}
				return true
			case 8:
				return true
			}
		}
	}
	return false
}

func (p *parser) string(s string) {
	switch {
	case strings.HasPrefix(s, "P>|"):
		p.name = s[3:]
	case strings.HasPrefix(s, "P1$r"):
		p.sgr = strings.TrimSuffix(s[4:], "m")
	case strings.HasPrefix(s, "]11;"):
		p.background = s[4:]
	}
}

// parseColour reads "rgb:1616/1616/1e1e", with one to four digits for each, or the same with an alpha.
func parseColour(s string) (c [3]uint8, ok bool) {
	kind, s, _ := strings.Cut(s, ":")
	parts := strings.Split(s, "/")
	if kind != "rgb" && kind != "rgba" || len(parts) < 3 {
		return c, false
	}
	for i := range c {
		v, err := strconv.ParseUint(parts[i], 16, 16)
		if err != nil {
			return [3]uint8{}, false
		}
		most := uint64(1)<<(4*len(parts[i])) - 1
		c[i] = uint8((v*255 + most/2) / most)
	}
	return c, true
}

// ints parses "4;800;1200". Anything else gives nil.
func ints(s string) []int {
	var out []int
	for _, f := range strings.Split(s, ";") {
		if f == "" || len(f) > 6 {
			return nil
		}
		n := 0
		for i := 0; i < len(f); i++ {
			if f[i] < '0' || f[i] > '9' {
				return nil
			}
			n = n*10 + int(f[i]-'0')
		}
		out = append(out, n)
	}
	return out
}

// Keys reads the keyboard after a probe: first the keys typed while the probe
// was listening, then everything new, minus replies that arrive late. Without
// it the space in a late "ghostty 1.4.0" would pause the film.
func Keys(r io.Reader, unread []byte) io.Reader {
	k := &keyReader{r: r}
	k.p.wantColumns = maxProbes
	for _, b := range unread {
		k.p.feed(b)
	}
	k.p.escapeKey()
	return k
}

type keyReader struct {
	r io.Reader
	p parser
}

func (k *keyReader) Read(out []byte) (int, error) {
	if len(out) == 0 {
		return 0, nil
	}
	buf := make([]byte, 256)
	for len(k.p.keys) == 0 {
		n, err := k.r.Read(buf)
		for _, b := range buf[:n] {
			k.p.feed(b)
		}
		k.p.escapeKey()
		if err != nil {
			if !k.p.str {
				k.p.release()
			}
			if len(k.p.keys) == 0 {
				return 0, err
			}
			break
		}
		if n == 0 && len(k.p.keys) == 0 {
			return 0, nil
		}
	}
	n := copy(out, k.p.keys)
	k.p.keys = k.p.keys[n:]
	return n, nil
}
