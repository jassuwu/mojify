package termcaps

import (
	"strconv"
	"strings"
)

// version is a dotted version as numbers. nil means unknown, and an unknown
// version is older than everything, so it only gets what every release draws.
type version []int

func parseVersion(s string) version {
	var v version
	s = strings.TrimLeft(s, "vV")
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == '.' || r == '-' || r == '_' }) {
		end := 0
		for end < len(part) && part[end] >= '0' && part[end] <= '9' {
			end++
		}
		n, err := strconv.Atoi(part[:end])
		if err != nil {
			break
		}
		v = append(v, n)
		if end < len(part) { // "3.8a", "6.1.0beta": the letters don't matter here
			break
		}
	}
	return v
}

func (v version) atLeast(want ...int) bool {
	if v == nil {
		return false
	}
	for i, w := range want {
		have := 0
		if i < len(v) {
			have = v[i]
		}
		if have != w {
			return have > w
		}
	}
	return true
}

// text is what any terminal with a normal monospace font shows.
const text = ASCII | Latin | BoxLines | Blocks | Shades

// profile is what is known about one terminal from its own source.
type profile struct {
	name     string
	sets     func(v version) Set
	colors   Depth
	sync     bool
	recolors bool
	seams    func(v version) bool
	// answers: every release says its name to XTVERSION. If this one stays
	// silent, something else is sitting in between.
	answers bool
	note    string
}

func always(s Set) func(version) Set { return func(version) Set { return s } }

const legacy = Sextants | Wedges | Bars

var profiles = map[string]profile{
	"ghostty": {
		colors: TrueColor, sync: true, answers: true,
		sets: func(v version) Set {
			s := text | Quadrants | legacy | Braille | Emoji
			if v.atLeast(1, 2) { // 1.1.1 has octants, but they don't line up at every font size
				s |= Octants | OctantQuarters
			}
			return s
		},
	},
	"kitty": {
		colors: TrueColor, sync: true, answers: true,
		sets: func(v version) Set {
			s := text | Quadrants | Braille
			if v.atLeast(0, 19) {
				s |= legacy
			}
			if v.atLeast(0, 40) {
				s |= Octants
			}
			if v.atLeast(0, 47) {
				s |= OctantQuarters
			}
			return s
		},
	},
	"wezterm": {
		colors: TrueColor, sync: true, answers: true,
		sets: func(v version) Set { // versions are dates
			s := text | Quadrants | Emoji
			if v.atLeast(20210814) {
				s |= Sextants | Braille
			}
			if v.atLeast(20250210) { // nightlies only: the last stable is 20240203
				s |= Octants | OctantQuarters | legacy
			}
			return s
		},
	},
	"iterm2": {
		colors: TrueColor, sync: true, answers: true,
		sets: func(v version) Set {
			s := text | Quadrants | Emoji
			if v.atLeast(3, 7) {
				s |= Sextants
			}
			return s
		},
	},
	"apple terminal": {
		// Truecolor only where Terminal itself sets COLORTERM (seen on macOS 27).
		colors: Colors256,
		sets:   always(text | Quadrants | Emoji),
		seams:  func(version) bool { return true },
		note:   "apple terminal takes blocks from the font: thin gaps between rows are possible",
	},
	"vscode": {
		colors: TrueColor, recolors: true,
		sets: always(text | Quadrants | Emoji),
		note: "vs code recolours low contrast text, except U+2500-259F: staying at quadrants",
	},
	"xterm.js": { // some app around xterm.js, over ssh most likely vs code
		colors: TrueColor, recolors: true,
		sets: always(text | Quadrants),
		note: "xterm.js inside an unknown app: treating it like vs code",
	},
	"alacritty": {
		colors: TrueColor, sync: true,
		sets: func(v version) Set {
			s := text | Quadrants
			if v.atLeast(0, 13, 2) {
				s |= Sextants
			}
			return s
		},
		seams: func(v version) bool { return v != nil && !v.atLeast(0, 10, 1) },
	},
	"foot": {
		colors: TrueColor, sync: true, answers: true,
		sets: func(v version) Set {
			s := text | Quadrants
			if v.atLeast(1, 9) {
				s |= Wedges | Bars
			}
			// 1.20.0 crashes on U+1FB00-1FB9B. A terminal that dies is worse
			// than a soft picture.
			if crashes := v.atLeast(1, 20) && !v.atLeast(1, 20, 1); crashes {
				return text | Quadrants | Octants
			}
			if v.atLeast(1, 8) {
				s |= Sextants
			}
			if v.atLeast(1, 13, 1) {
				s |= Braille
			}
			if v.atLeast(1, 20, 1) {
				s |= Octants
			}
			return s
		},
	},
	"windows terminal": {
		// 1.25 draws sextants itself, but 1.24 answers every query the same way.
		colors: TrueColor,
		sets:   always(text | Quadrants | Emoji),
		note:   "windows terminal 1.25 and newer also draw sextants, but it won't say its version: MOJIFY_CELLS=sextants",
	},
	"vte": {
		colors: TrueColor,
		sets: func(v version) Set {
			s := text | Quadrants
			if v.atLeast(0, 74) {
				s |= legacy
			}
			if v.atLeast(0, 78) {
				s |= Octants | OctantQuarters
			}
			return s
		},
	},
	"konsole": {
		colors: TrueColor,
		sets: func(v version) Set {
			s := text | Quadrants
			if v.atLeast(22, 4) {
				s |= legacy
			}
			if v.atLeast(24, 12) {
				s |= Braille
			}
			return s
		},
	},
	"contour": {
		colors: TrueColor, sync: true, answers: true,
		sets: func(v version) Set {
			s := text | Quadrants
			if v.atLeast(0, 3, 12) {
				s |= legacy
			}
			if v.atLeast(0, 6, 3) {
				s |= Braille
			}
			return s
		},
	},
	"rio": {
		colors: TrueColor,
		sets: func(v version) Set {
			s := text | Quadrants
			if v.atLeast(0, 5) {
				s |= Sextants | Octants | OctantQuarters | Braille
			}
			return s
		},
	},
	"warp": {
		colors: TrueColor,
		sets:   always(text | Quadrants | Emoji),
	},
	"linux console": {
		// The kernel's built-in font is cp437: half blocks and shades, nothing finer.
		colors: Colors16,
		sets:   always(ASCII | Half | Shades | BoxLines),
		note:   "linux console: 16 colours, and a font with half blocks and shades only",
	},
}

func init() {
	for name, p := range profiles {
		p.name = name
		profiles[name] = p
	}
}

// aliases maps what terminals call themselves (XTVERSION, TERM_PROGRAM, TERM)
// to a profile name.
var aliases = map[string]string{
	"ghostty": "ghostty", "xterm-ghostty": "ghostty",
	"kitty": "kitty", "xterm-kitty": "kitty",
	"wezterm": "wezterm",
	"iterm2":  "iterm2", "iterm.app": "iterm2",
	"apple_terminal": "apple terminal", "nsterm": "apple terminal",
	"vscode": "vscode", "xterm.js": "xterm.js",
	"alacritty": "alacritty", "alacritty-direct": "alacritty",
	"foot": "foot", "foot-extra": "foot", "foot-direct": "foot",
	"vte": "vte", "konsole": "konsole",
	"contour": "contour", "contour-latest": "contour", "contour-direct": "contour",
	"rio": "rio", "xterm-rio": "rio",
	"warp": "warp", "warpterminal": "warp",
	"linux": "linux console",
	"tmux":  "tmux", "screen": "screen", "zellij": "zellij",
}

// apply fills c from a profile, keeping what the caller already knows.
func (c *Caps) apply(p profile, v version) {
	c.Name = p.name
	c.Sets = p.sets(v)
	c.Colors = p.colors
	c.Sync = p.sync
	c.Recolors = p.recolors
	c.Seams = p.seams != nil && p.seams(v)
	if p.note != "" {
		c.why(p.note)
	}
}
