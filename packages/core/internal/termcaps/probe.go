package termcaps

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const (
	// A terminal on this machine answers within a few milliseconds.
	localTimeout = 250 * time.Millisecond
	// Over ssh one round trip is the price, and some of them are long.
	remoteTimeout = 1500 * time.Millisecond
	// An answer that started before the deadline may take this much longer
	// between two pieces, and the whole wait never passes twice the timeout.
	graceBetween = 100 * time.Millisecond
)

// Probe asks the terminal itself. It puts the tty in raw mode, sends every
// question in one write and returns as soon as the last one is answered, which
// is one round trip. It returns the keys typed meanwhile, and the start of a
// reply that was cut off by the timeout: hand both to Keys.
//
// timeout 0 picks one: 250 ms here, 1.5 s over ssh. Without a tty on both ends,
// it answers from the environment.
func Probe(in, out *os.File, getenv func(string) string, timeout time.Duration) (Caps, []byte) {
	c := detectEnv(getenv)
	if getenv("TERM") == "" || getenv("TERM") == "dumb" {
		c.override(getenv)
		return c, nil
	}
	t, err := openTTY(in, out)
	if err != nil {
		c.why("not asking the terminal: " + err.Error())
		c.override(getenv)
		return c, nil
	}
	defer t.Close()

	if timeout <= 0 {
		timeout = localTimeout
		if c.Remote {
			timeout = remoteTimeout
		}
	}
	var o *outer
	if getenv("TMUX") != "" {
		if o = askTmux(getenv); o == nil {
			c.why("tmux did not say which terminal it is on")
		}
	}
	unread := c.probe(t, o, timeout)
	c.override(getenv)
	return c, unread
}

// conn is a tty in raw mode, or a script in a test.
type conn interface {
	io.Writer
	// ReadBefore is Read that gives up at the deadline with errTimeout.
	ReadBefore(p []byte, deadline time.Time) (int, error)
	// WindowPixels is TIOCGWINSZ: columns, rows, width and height in pixels.
	WindowPixels() (cols, rows, w, h int)
}

var errTimeout = errors.New("no answer in time")

// probeRGB is a colour no theme would report by accident.
const probeRGB = "17:34:51"

// widthProbe is one character printed to see how far the cursor moves.
type widthProbe struct {
	r    rune
	tail string
	want int // the column afterwards
	kind Set
}

var (
	halfProbe    = widthProbe{r: '▀', want: 2, kind: Half}
	repeatProbe  = widthProbe{r: '▀', tail: "\x1b[3b", want: 5}
	emojiProbe   = widthProbe{r: '🎬', want: 3, kind: Emoji}
	sextantProbe = widthProbe{r: '🬗', want: 2, kind: Sextants}
	octantProbe  = widthProbe{r: 0x1cd00, want: 2, kind: Octants}
)

const maxProbes = 5

func widthProbes(name string) []widthProbe {
	probes := []widthProbe{halfProbe, repeatProbe, emojiProbe}
	if name == "foot" {
		return probes // printing U+1FB00-1FB9B crashes foot 1.20.0
	}
	return append(probes, sextantProbe, octantProbe)
}

// question is everything in one write. The drawing part happens on the
// alternate screen, concealed, at the start of a line that is wiped after. If a
// terminal has no alternate screen, or prints a query it doesn't know, that
// line is all it can touch.
func question(probes []widthProbe) string {
	var b strings.Builder
	b.WriteString("\x1b7\x1b[?1049h\r")
	b.WriteString("\x1b[>q")                                  // XTVERSION: name and version
	b.WriteString("\x1b[>c")                                  // DA2: some that skip XTVERSION show here
	b.WriteString("\x1b[38;2;17;34;51m\x1bP$qm\x1b\\\x1b[0m") // DECRQSS: is the colour still there?
	b.WriteString("\x1b[?2026$p")                             // DECRQM: synchronized output
	b.WriteString("\x1b[16t\x1b[14t")                         // cell size, then text area
	b.WriteString("\x1b]11;?\x1b\\")                          // the background's colour
	b.WriteString("\x1b[8m")                                  // conceal
	for _, p := range probes {
		fmt.Fprintf(&b, "\r%c%s\x1b[6n", p.r, p.tail)
	}
	b.WriteString("\x1b[0m\r\x1b[K\x1b[?1049l\x1b8")
	b.WriteString("\x1b[c") // DA1 last: everyone answers it, so nothing comes after
	return b.String()
}

// probe asks over t and folds the answers into c. It returns unread keys.
func (c *Caps) probe(t conn, o *outer, timeout time.Duration) []byte {
	name := c.Name
	if o != nil {
		name = o.profileName()
	}
	probes := widthProbes(name)
	p := parser{wantColumns: len(probes)}
	if _, err := io.WriteString(t, question(probes)); err != nil {
		c.why("asking the terminal failed: " + err.Error())
		return nil
	}

	start := time.Now()
	deadline := start.Add(timeout)
	buf := make([]byte, 512)
	for !p.done {
		n, err := t.ReadBefore(buf, deadline)
		for _, b := range buf[:n] {
			p.feed(b)
		}
		if err != nil {
			break
		}
		if n > 0 {
			if next := time.Now().Add(graceBetween); next.After(deadline) && next.Before(start.Add(2*timeout)) {
				deadline = next
			}
		}
	}
	c.decide(p.replies, probes, o, timeout)
	c.cellSize(p.replies, t)
	c.Background, _ = parseColour(p.background)
	return append(p.keys, p.held...)
}

// decide turns answers into capabilities.
func (c *Caps) decide(r replies, probes []widthProbe, o *outer, timeout time.Duration) {
	c.identify(r, o)
	c.checkColour(r, o)

	if r.sync == 1 || r.sync == 2 {
		c.Sync = true
	} else if r.done {
		c.Sync = false // asked, and it said no or didn't know the question
	}
	c.checkWidths(r.columns, probes, r.done)
	if !r.done {
		c.limit("quadrants")
		c.why(fmt.Sprintf("the terminal did not finish answering within %s: nothing finer than quadrants", timeout))
	}
}

// cellSize takes the most direct answer: the cell, the text area divided by the
// grid, or what the tty driver was told.
func (c *Caps) cellSize(r replies, t conn) {
	if r.cell[0] > 0 && r.cell[1] > 0 {
		c.CellW, c.CellH = r.cell[0], r.cell[1]
		return
	}
	cols, rows, w, h := t.WindowPixels()
	if r.area[0] > 0 && r.area[1] > 0 {
		w, h = r.area[0], r.area[1]
	}
	if cols > 0 && rows > 0 && w >= cols && h >= rows {
		c.CellW, c.CellH = w/cols, h/rows
	}
}

// identify settles who is drawing, now that the terminal has spoken.
func (c *Caps) identify(r replies, o *outer) {
	said, ver := splitName(r.name)
	if said == "" && r.done {
		said, ver = nameFromDA2(r.da1, r.da2)
	}

	switch said {
	case "tmux", "screen", "zellij":
		if c.Multiplexer != said {
			c.unknown(Colors256)
			c.Sets |= Quadrants
			c.why("it answers as " + said + ": the terminal behind it can't be seen from here")
		}
		c.Multiplexer = said
	case "mosh":
		c.Multiplexer, c.Remote = "mosh", true
		c.Colors = Colors256
		c.limit("quadrants")
		c.why("looks like mosh: 256 colours, because mosh before 1.4 garbles truecolor (MOJIFY_COLORS=truecolor if yours is newer)")
		return
	case "":
		if p, ok := profiles[c.Name]; ok && p.answers && r.done && c.Multiplexer == "" {
			c.limit("quadrants")
			c.why(c.Name + " would have said its name, so something sits in between: nothing finer than quadrants")
		}
	default:
		if c.Multiplexer != "" {
			break // screen passes nothing on; whoever this is, tmux is asked below
		}
		p, ok := profiles[said]
		if said == "xterm.js" && c.Name == "vscode" {
			break // the same terminal, and the app's version says more
		}
		if !ok {
			c.unknown(max(c.Colors, Colors256))
			c.Name, c.Version = said, ver
			c.why(fmt.Sprintf("the terminal says %s %s, which has no entry here", said, orUnknown(ver)))
			break
		}
		c.why(fmt.Sprintf("the terminal says %s %s", said, orUnknown(ver)))
		c.apply(p, parseVersion(ver))
		c.Version = ver
	}

	if c.Multiplexer == "tmux" && o != nil {
		c.behindTmux(o)
	}
}

// splitName reads an XTVERSION reply: "ghostty 1.4.0", "kitty(0.51.1)",
// "VTE(8500)", "WezTerm 20240203-110809-5046fc22".
func splitName(s string) (name, ver string) {
	i := strings.IndexAny(s, " (")
	if i < 0 {
		i = len(s)
	}
	name = strings.ToLower(clean(s[:i]))
	ver = clean(strings.Trim(s[i:], " ()"))
	if a, ok := aliases[name]; ok {
		name = a
	}
	if name == "vte" {
		ver = packed(ver)
	}
	return name, ver
}

// clean keeps a terminal from writing escapes or novels into doctor's output.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r >= 0x7f {
			return -1
		}
		return r
	}, s)
	if len(s) > 40 {
		s = s[:40]
	}
	return s
}

// nameFromDA2 recognises the few that don't answer XTVERSION.
func nameFromDA2(da1, da2 string) (name, ver string) {
	n := ints(da2)
	if len(n) != 3 {
		return "", ""
	}
	switch {
	case n[0] == 84:
		return "tmux", ""
	case n[0] == 83:
		return "screen", ""
	case da1 == "62" && da2 == "1;10;0":
		return "mosh", "" // ghostty shares the DA2, but has a longer DA1 and a name
	case da2 == "0;10;1":
		return "windows terminal", ""
	case n[0] == 0 && n[2] == 1 && n[1] >= 800 && n[1] < 100000 && da1 == "6":
		return "alacritty", fmt.Sprintf("%d.%d.%d", n[1]/10000, n[1]/100%100, n[1]%100)
	}
	return "", ""
}

// checkColour believes the terminal's own echo of a colour over any promise.
func (c *Caps) checkColour(r replies, o *outer) {
	if c.Multiplexer != "" {
		return // the multiplexer's own memory says nothing about the glass
	}
	sgr := strings.ReplaceAll(r.sgr, ";", ":")
	switch {
	case strings.HasSuffix(sgr, probeRGB) || strings.Contains(sgr, probeRGB+":"):
		if c.Colors != TrueColor {
			c.why("it kept a 24-bit colour: truecolor")
		}
		c.Colors = TrueColor
		if _, ok := profiles[c.Name]; !ok && c.Sets.Has(text) {
			c.Sets |= Quadrants // see unknown
		}
	case strings.Contains(sgr, "38:5:"):
		c.Colors = Colors256
		c.why("it rounded a 24-bit colour to its palette: 256 colours")
	}
}

// checkWidths drops every group whose sample moved the cursor the wrong way:
// a multiplexer that disagrees about width shifts the rest of the row, and one
// that doesn't know the character drops it.
func (c *Caps) checkWidths(columns []int, probes []widthProbe, done bool) {
	if len(columns) == 0 {
		if done {
			c.limit("quadrants")
			c.why("it won't say where the cursor is, so widths are unchecked: nothing finer than quadrants")
		}
		return
	}
	for i, p := range probes {
		if i >= len(columns) {
			break
		}
		ok := columns[i] == p.want
		moved := columns[i] - 1
		switch p.kind {
		case 0:
			c.REP = ok
		case Half:
			if !ok {
				c.Sets &= ASCII
				c.why(fmt.Sprintf("▀ moved the cursor %d cells instead of 1: ascii only", moved))
				return
			}
			if c.Sets == ASCII && c.Multiplexer == "" {
				// The locale said no, but the terminal decoded it. A multiplexer
				// decodes for itself, so there it proves nothing.
				c.Sets = text
				c.why("▀ is one cell wide after all: this is a utf-8 terminal")
			}
		case Emoji:
			if !ok {
				c.Sets &^= Emoji
			}
		case Sextants:
			if !ok && c.Sets&(uptoSextants&^uptoQuadrants&^Braille|Octants) != 0 {
				c.Sets &^= Sextants | Wedges | Bars | Octants | OctantQuarters
				c.why(fmt.Sprintf("a sextant moved the cursor %d cells instead of 1: no sextants or octants", moved))
			}
		case Octants:
			if !ok && c.Sets.Has(Octants) {
				c.Sets &^= Octants | OctantQuarters
				c.why(fmt.Sprintf("an octant moved the cursor %d cells instead of 1: no octants", moved))
			}
		}
	}
}
