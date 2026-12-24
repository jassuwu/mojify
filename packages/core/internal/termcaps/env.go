package termcaps

import (
	"fmt"
	"strings"
)

// FromEnv answers from environment variables alone. It is the fallback when
// nobody can be asked (no tty) and the starting point for Probe. Variables leak
// from one terminal into another, so Probe trusts the terminal over this.
func FromEnv(getenv func(string) string) Caps {
	c := detectEnv(getenv)
	c.override(getenv)
	return c
}

// detectEnv is FromEnv before the user's overrides, which must win last.
func detectEnv(getenv func(string) string) Caps {
	var c Caps
	term := getenv("TERM")
	if getenv("SSH_CONNECTION") != "" || getenv("SSH_TTY") != "" || getenv("SSH_CLIENT") != "" {
		c.Remote = true
	}
	if term == "" || term == "dumb" {
		c.Sets = ASCII
		c.why(fmt.Sprintf("TERM=%q: plain ascii, no colour", term))
		return c
	}

	switch {
	case getenv("TMUX") != "" || strings.HasPrefix(term, "tmux"):
		c.Multiplexer = "tmux"
	case getenv("STY") != "":
		c.Multiplexer = "screen"
	case getenv("ZELLIJ") != "":
		c.Multiplexer = "zellij"
	case strings.HasPrefix(term, "screen"):
		// Old tmux sets this too, so the probe gets to correct it.
		c.Multiplexer = "screen"
	}

	if c.Multiplexer != "" {
		// Whatever TERM_PROGRAM says was true when the session started, maybe
		// in another terminal. COLORTERM is no better: tmux always sets it.
		c.unknown(Colors256)
		c.Sets |= Quadrants
		c.why("inside " + c.Multiplexer + ": starting at quadrants and 256 colours, the environment can't be trusted here")
		if c.Multiplexer == "zellij" && saysTruecolor(getenv) {
			c.Colors = TrueColor // it passes 38;2 through untouched
		}
	} else if name, ver := nameFromEnv(getenv); name != "" {
		c.why(fmt.Sprintf("the environment says %s %s", name, orUnknown(ver)))
		c.Version = ver
		c.apply(profiles[name], parseVersion(ver))
		if c.Colors < TrueColor && name != "linux console" && saysTruecolor(getenv) {
			c.Colors = TrueColor
			c.why("COLORTERM promises truecolor")
		}
	} else {
		c.unknown(depthFromEnv(getenv))
		c.why(fmt.Sprintf("unknown terminal (TERM=%s): %s colours, %s", term, c.Colors, c.Cells()))
	}

	if loc := locale(getenv); loc != "" && !isUTF8(loc) {
		c.Sets = ASCII
		c.why("locale " + loc + " is not utf-8: ascii only")
	}
	return c
}

// unknown fills in what is safe on a terminal nobody has read the source of.
func (c *Caps) unknown(d Depth) {
	c.Name, c.Version = "", ""
	c.Colors = d
	c.Sets = text
	if d == TrueColor { // modern enough that its font has quadrants
		c.Sets |= Quadrants
	}
	c.Sync, c.Recolors, c.Seams = false, false, false
}

// nameFromEnv finds the terminal's profile name and version. TERM comes first:
// the terminal sets it for its own children, while TERM_PROGRAM survives
// starting one terminal from inside another.
func nameFromEnv(getenv func(string) string) (name, ver string) {
	program := aliases[strings.ToLower(getenv("TERM_PROGRAM"))]
	if name = aliases[strings.ToLower(getenv("TERM"))]; name != "" {
		if program == name {
			ver = getenv("TERM_PROGRAM_VERSION")
		}
		return known(name, ver)
	}
	if program != "" {
		return known(program, getenv("TERM_PROGRAM_VERSION"))
	}
	if v := getenv("KONSOLE_VERSION"); v != "" {
		return "konsole", packed(v)
	}
	if v := getenv("VTE_VERSION"); v != "" {
		return "vte", packed(v)
	}
	if getenv("WT_SESSION") != "" {
		return "windows terminal", ""
	}
	return "", ""
}

func known(name, ver string) (string, string) {
	if _, ok := profiles[name]; !ok {
		return "", ""
	}
	return name, ver
}

// packed unpacks 7803 (vte 0.78.3) and 261200 (konsole 26.12.0).
func packed(s string) string {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return s
		}
		n = n*10 + int(r-'0')
	}
	return fmt.Sprintf("%d.%d.%d", n/10000, n/100%100, n%100)
}

func saysTruecolor(getenv func(string) string) bool {
	v := strings.ToLower(getenv("COLORTERM"))
	return v == "truecolor" || v == "24bit"
}

func depthFromEnv(getenv func(string) string) Depth {
	term := getenv("TERM")
	switch {
	case saysTruecolor(getenv) || strings.HasSuffix(term, "-direct"):
		return TrueColor
	case strings.Contains(term, "256color"):
		return Colors256
	case strings.HasPrefix(term, "vt"):
		return Mono
	}
	return Colors16
}

func locale(getenv func(string) string) string {
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := getenv(k); v != "" {
			return v
		}
	}
	return ""
}

func isUTF8(loc string) bool {
	loc = strings.ToLower(loc)
	return strings.Contains(loc, "utf-8") || strings.Contains(loc, "utf8")
}

func orUnknown(ver string) string {
	if ver == "" {
		return "(version unknown)"
	}
	return ver
}

// override applies NO_COLOR, MOJIFY_COLORS and MOJIFY_CELLS. Someone who typed
// a variable has looked at the screen, and we haven't.
func (c *Caps) override(getenv func(string) string) {
	if getenv("NO_COLOR") != "" {
		c.Colors = Mono
		c.why("NO_COLOR is set: no colour")
	}
	if v := strings.ToLower(getenv("MOJIFY_COLORS")); v != "" {
		depths := map[string]Depth{"truecolor": TrueColor, "256": Colors256, "16": Colors16, "none": Mono}
		if d, ok := depths[v]; ok {
			c.Colors = d
			c.why("MOJIFY_COLORS=" + v)
		} else {
			c.why("MOJIFY_COLORS=" + v + " ignored: use truecolor, 256, 16 or none")
		}
	}
	if v := strings.ToLower(getenv("MOJIFY_CELLS")); v != "" {
		if c.force(v) {
			c.why("MOJIFY_CELLS=" + v)
		} else {
			c.why("MOJIFY_CELLS=" + v + " ignored: use octants, sextants, quadrants, half or ascii")
		}
	}
}

// force turns a level on, with every plain level under it, and everything finer
// off. Extras such as wedges stay only if they were found.
func (c *Caps) force(level string) bool {
	for i, l := range levels {
		if l.name != level {
			continue
		}
		c.Sets &= l.allow
		for _, below := range levels[i:] {
			c.Sets |= below.need
		}
		return true
	}
	return false
}
