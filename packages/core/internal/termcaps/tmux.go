package termcaps

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// outer is the terminal tmux itself is drawing on, as tmux sees it.
type outer struct {
	says     string // its XTVERSION answer, "ghostty 1.4.0"
	term     string // its TERM
	features string // "256,RGB,sync,…"
	utf8     bool
	tmux     string // tmux's version
}

const tmuxFormat = "#{client_termtype}\t#{client_termname}\t#{client_termfeatures}\t#{client_utf8}\t#{version}"

// askTmux is a variable so tests can do without a server.
var askTmux = func(getenv func(string) string) *outer {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	args := []string{"display-message", "-p"}
	if socket, _, ok := strings.Cut(getenv("TMUX"), ","); ok {
		args = append([]string{"-S", socket}, args...)
	}
	if pane := getenv("TMUX_PANE"); pane != "" {
		args = append(args, "-t", pane)
	}
	out, err := exec.CommandContext(ctx, "tmux", append(args, tmuxFormat)...).Output()
	if err != nil {
		return nil
	}
	return parseOuter(string(out))
}

func parseOuter(s string) *outer {
	f := strings.Split(strings.TrimRight(s, "\r\n"), "\t")
	if len(f) != 5 {
		return nil
	}
	return &outer{says: f[0], term: f[1], features: f[2], utf8: f[3] == "1", tmux: f[4]}
}

func (o *outer) name() (name, ver string) {
	if name, ver = splitName(o.says); name != "" {
		return name, ver
	}
	return aliases[strings.ToLower(o.term)], ""
}

func (o *outer) profileName() string {
	name, _ := o.name()
	return name
}

func (o *outer) feature(want string) bool {
	for _, f := range strings.Split(o.features, ",") {
		if f == want {
			return true
		}
	}
	return false
}

// behindTmux replaces the cautious guess with the terminal that is attached
// right now. A second terminal on the same session may still differ.
func (c *Caps) behindTmux(o *outer) {
	if o.term == "" {
		c.why("tmux " + o.tmux + " has nobody attached: keeping quadrants and 256 colours")
		return
	}
	name, ver := o.name()
	p, ok := profiles[name]
	switch {
	case !ok:
		c.unknown(Colors256)
		c.Sets |= Quadrants
		c.why(fmt.Sprintf("tmux %s on an unknown terminal (TERM=%s): quadrants", o.tmux, o.term))
	default:
		c.why(fmt.Sprintf("tmux %s on %s %s", o.tmux, name, orUnknown(ver)))
		c.apply(p, parseVersion(ver))
		c.Version = ver
	}
	if !o.utf8 {
		c.Sets = ASCII
		c.why("tmux thinks this terminal has no utf-8 and would print _ instead: start it with tmux -u")
	}

	c.Colors = Colors256
	switch has := "for all of them"; {
	case strings.HasPrefix(o.says, "tmux") || strings.HasPrefix(o.term, "tmux"):
		c.why("a tmux in a tmux always claims all colours, so this stays at 256. MOJIFY_COLORS=truecolor if they do arrive")
	case o.feature("RGB"): // tmux knows this terminal, or somebody who does has told it
		c.Colors = TrueColor
	case name == "linux console":
		c.Colors = Colors16
	default:
		if p.colors != TrueColor { // nobody here knows. an older apple terminal shows wrong colours if it's told so
			has = "if this terminal has all of them"
		}
		c.why(fmt.Sprintf("tmux rounds colours to 256 here. %s, add this to tmux.conf and start tmux again: set -as terminal-features ',%s:RGB'", has, o.term))
	}
}
