// Package termcaps answers one question before playback starts: what can this
// exact terminal draw? It never guesses upwards. A missing answer means the
// smaller character set, because one row of tofu costs more than a softer
// picture. The evidence behind every rule is in docs/terminals.md.
package termcaps

import "strings"

// Depth is how many colours survive the trip to the glass.
type Depth uint8

const (
	Mono Depth = iota
	Colors16
	Colors256
	TrueColor
)

func (d Depth) String() string {
	return [...]string{"none", "16", "256", "truecolor"}[d]
}

// Set is a bit set of character groups that will show correctly.
type Set uint16

const (
	ASCII     Set = 1 << iota
	Latin         // U+00A0-00FF
	Half          // ▀ ▄ █ ▌ ▐
	Eighths       // ▁..▇ ▉..▏ ▔ ▕
	Shades        // ░ ▒ ▓
	BoxLines      // U+2500-257F
	Quadrants     // U+2596-259F
	Emoji         // two cells wide, in colour
	Sextants      // U+1FB00-1FB3B
	Wedges        // U+1FB3C-1FB6F, the smooth mosaics
	Bars          // U+1FB70-1FB8B, one-eighth bars and the upper/right blocks
	Braille       // U+2800-28FF, only where the terminal draws the dots itself
	Octants       // U+1CD00-1CDE5
	// OctantQuarters are the six pieces that complete the 256 octant patterns
	// but live outside the octant block: U+1CEA0 1CEA3 1CEA8 1CEAB 1FBE6 1FBE7.
	// Several terminals draw octants and forget these. The inverse of each one
	// is a normal octant, so swap the two colours and nothing is lost.
	OctantQuarters
)

// Blocks is what the classic half-block renderers need.
const Blocks = Half | Eighths

var setNames = []struct {
	bit  Set
	name string
}{
	{ASCII, "ascii"}, {Latin, "latin"}, {Half, "half"}, {Eighths, "eighths"},
	{Shades, "shades"}, {BoxLines, "boxlines"}, {Quadrants, "quadrants"},
	{Emoji, "emoji"}, {Sextants, "sextants"}, {Wedges, "wedges"}, {Bars, "bars"},
	{Braille, "braille"}, {Octants, "octants"}, {OctantQuarters, "octant-quarters"},
}

// Has reports whether every group in want is present.
func (s Set) Has(want Set) bool { return s&want == want }

func (s Set) String() string {
	var names []string
	for _, n := range setNames {
		if s.Has(n.bit) {
			names = append(names, n.name)
		}
	}
	return strings.Join(names, " ")
}

// Caps is the answer.
type Caps struct {
	Name    string // "ghostty", "kitty", … or "" when nobody said
	Version string
	Colors  Depth
	Sets    Set
	Sync    bool // synchronized output, mode 2026
	REP     bool // CSI n b repeats the last character, blocks included

	// CellW and CellH are the cell in pixels, 0 when unknown. iTerm2 answers in
	// points and Windows Terminal always says 10x20, so trust the ratio more
	// than the numbers.
	CellW, CellH int

	// Background is the colour behind the text, black when the terminal doesn't say.
	Background [3]uint8

	Multiplexer string // "tmux", "screen", "zellij", "mosh" or ""
	Remote      bool   // over ssh or mosh

	// Seams: block characters come from the font here and are shorter than the
	// cell, so rows can show thin gaps. The cell background always fills the
	// cell: put the larger area of the picture there.
	Seams bool
	// Recolors: the terminal changes foreground colours that contrast too
	// little with their background. Only U+2500-259F are exempt, so any other
	// character comes out in a colour nobody asked for.
	Recolors bool

	Why []string // one line per decision, printed by doctor
}

func (c *Caps) why(line string) { c.Why = append(c.Why, line) }

// Cells names the finest cell set available, in the words MOJIFY_CELLS takes.
func (c Caps) Cells() string {
	for _, l := range levels {
		if c.Sets.Has(l.need) {
			return l.name
		}
	}
	return "ascii"
}

// Draws reports whether r will show correctly. Emoji are answered as a group:
// any wide pictograph counts.
func (c Caps) Draws(r rune) bool {
	g := groupOf(r)
	return g != 0 && c.Sets.Has(g)
}

func groupOf(r rune) Set {
	switch {
	case r >= 0x20 && r < 0x7f:
		return ASCII
	case r >= 0xa0 && r <= 0xff:
		return Latin
	case r >= 0x2500 && r <= 0x257f:
		return BoxLines
	case r == 0x2580 || r == 0x2584 || r == 0x2588 || r == 0x258c || r == 0x2590:
		return Half
	case r >= 0x2591 && r <= 0x2593:
		return Shades
	case r >= 0x2581 && r <= 0x2595:
		return Eighths
	case r >= 0x2596 && r <= 0x259f:
		return Quadrants
	case r >= 0x2800 && r <= 0x28ff:
		return Braille
	case r >= 0x1fb00 && r <= 0x1fb3b:
		return Sextants
	case r >= 0x1fb3c && r <= 0x1fb6f:
		return Wedges
	case r >= 0x1fb70 && r <= 0x1fb8b:
		return Bars
	case r >= 0x1cd00 && r <= 0x1cde5:
		return Octants
	case r == 0x1cea0 || r == 0x1cea3 || r == 0x1cea8 || r == 0x1ceab || r == 0x1fbe6 || r == 0x1fbe7:
		return OctantQuarters
	case r >= 0x1f300 && r <= 0x1faff:
		return Emoji
	}
	return 0
}

// levels is the ladder behind Cells and MOJIFY_CELLS, best first. need is what
// makes the level, allow is everything that may be used at or below it.
var levels = []struct {
	name        string
	need, allow Set
}{
	{"octants", Octants, ^Set(0)},
	{"sextants", Sextants, uptoSextants},
	{"quadrants", Quadrants, uptoQuadrants},
	{"half", Half, uptoHalf},
	{"ascii", ASCII, ASCII},
}

const (
	uptoHalf      = ASCII | Latin | Half | Eighths | Shades | BoxLines
	uptoQuadrants = uptoHalf | Quadrants | Emoji
	uptoSextants  = uptoQuadrants | Sextants | Wedges | Bars | Braille
)

// limit drops every group finer than the named level.
func (c *Caps) limit(level string) {
	for _, l := range levels {
		if l.name == level {
			c.Sets &= l.allow
		}
	}
}
