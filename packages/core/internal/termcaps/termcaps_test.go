package termcaps

import (
	"bufio"
	"io"
	"os"
	"strings"
	"testing"
)

func TestFromEnv(t *testing.T) {
	tests := []struct {
		name   string
		env    []string
		want   string // Name
		cells  string
		colors Depth
	}{
		{"nothing at all", []string{"TERM", "", "LANG", ""}, "", "ascii", Mono},
		{"dumb", []string{"TERM", "dumb", "COLORTERM", "truecolor"}, "", "ascii", Mono},
		{"ghostty", []string{"TERM", "xterm-ghostty", "TERM_PROGRAM", "ghostty", "TERM_PROGRAM_VERSION", "1.4.0"}, "ghostty", "octants", TrueColor},
		{"ghostty with misaligned octants", []string{"TERM", "xterm-ghostty", "TERM_PROGRAM", "ghostty", "TERM_PROGRAM_VERSION", "1.1.3"}, "ghostty", "sextants", TrueColor},
		{"ghostty over ssh, version lost", []string{"TERM", "xterm-ghostty", "SSH_TTY", "/dev/pts/0"}, "ghostty", "sextants", TrueColor},
		{"kitty, version unknown", []string{"TERM", "xterm-kitty"}, "kitty", "quadrants", TrueColor},
		{"iterm2 3.7", []string{"TERM_PROGRAM", "iTerm.app", "TERM_PROGRAM_VERSION", "3.7.10"}, "iterm2", "sextants", TrueColor},
		{"iterm2 3.6", []string{"TERM_PROGRAM", "iTerm.app", "TERM_PROGRAM_VERSION", "3.6.6"}, "iterm2", "quadrants", TrueColor},
		{"terminal.app before truecolor", []string{"TERM_PROGRAM", "Apple_Terminal", "TERM_PROGRAM_VERSION", "455"}, "apple terminal", "quadrants", Colors256},
		{"terminal.app on macos 27", []string{"TERM_PROGRAM", "Apple_Terminal", "TERM_PROGRAM_VERSION", "488", "COLORTERM", "truecolor"}, "apple terminal", "quadrants", TrueColor},
		{"vs code", []string{"TERM_PROGRAM", "vscode", "TERM_PROGRAM_VERSION", "1.112.0", "COLORTERM", "truecolor"}, "vscode", "quadrants", TrueColor},
		{"wezterm stable", []string{"TERM_PROGRAM", "WezTerm", "TERM_PROGRAM_VERSION", "20240203-110809-5046fc22"}, "wezterm", "sextants", TrueColor},
		{"wezterm nightly", []string{"TERM_PROGRAM", "WezTerm", "TERM_PROGRAM_VERSION", "20260117-154428-05343b38"}, "wezterm", "octants", TrueColor},
		{"gnome terminal", []string{"VTE_VERSION", "7803", "COLORTERM", "truecolor"}, "vte", "octants", TrueColor},
		{"gnome terminal, older", []string{"VTE_VERSION", "7600", "COLORTERM", "truecolor"}, "vte", "sextants", TrueColor},
		{"konsole", []string{"KONSOLE_VERSION", "261200", "COLORTERM", "truecolor"}, "konsole", "sextants", TrueColor},
		{"windows terminal", []string{"WT_SESSION", "x"}, "windows terminal", "quadrants", TrueColor},
		{"alacritty started from ghostty", []string{"TERM", "alacritty", "TERM_PROGRAM", "ghostty", "TERM_PROGRAM_VERSION", "1.4.0"}, "alacritty", "quadrants", TrueColor},
		{"linux console", []string{"TERM", "linux"}, "linux console", "half", Colors16},
		{"unknown, truecolor", []string{"COLORTERM", "truecolor"}, "", "quadrants", TrueColor},
		{"unknown, 256", nil, "", "half", Colors256},
		{"unknown, 16", []string{"TERM", "xterm"}, "", "half", Colors16},
		{"tmux lies about COLORTERM", []string{"TERM", "tmux-256color", "TMUX", "/tmp/x,1,0", "TERM_PROGRAM", "tmux", "COLORTERM", "truecolor"}, "", "quadrants", Colors256},
		{"screen", []string{"TERM", "screen-256color", "STY", "1.x"}, "", "quadrants", Colors256},
		{"latin-1 locale", []string{"TERM_PROGRAM", "ghostty", "TERM_PROGRAM_VERSION", "1.4.0", "LC_ALL", "en_US.ISO8859-1"}, "ghostty", "ascii", TrueColor},
		{"NO_COLOR", []string{"TERM", "xterm-kitty", "NO_COLOR", "1"}, "kitty", "quadrants", Mono},
		{"MOJIFY_COLORS beats NO_COLOR", []string{"NO_COLOR", "1", "MOJIFY_COLORS", "truecolor"}, "", "half", TrueColor},
		{"MOJIFY_CELLS up", []string{"WT_SESSION", "x", "MOJIFY_CELLS", "sextants"}, "windows terminal", "sextants", TrueColor},
		{"MOJIFY_CELLS down", []string{"TERM_PROGRAM", "ghostty", "TERM_PROGRAM_VERSION", "1.4.0", "MOJIFY_CELLS", "half"}, "ghostty", "half", TrueColor},
		{"MOJIFY_CELLS nonsense", []string{"MOJIFY_CELLS", "voxels"}, "", "half", Colors256},
		{"MOJIFY_CELLS on dumb", []string{"TERM", "dumb", "MOJIFY_CELLS", "octants"}, "", "octants", Mono},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := FromEnv(env(tt.env...))
			if c.Name != tt.want || c.Cells() != tt.cells || c.Colors != tt.colors {
				t.Errorf("got %q %s %s, want %q %s %s\n%s", c.Name, c.Cells(), c.Colors, tt.want, tt.cells, tt.colors, strings.Join(c.Why, "\n"))
			}
			if !c.Sets.Has(ASCII) {
				t.Error("ascii must always be there")
			}
			if len(c.Why) == 0 {
				t.Error("no reason given")
			}
		})
	}
}

// ask runs a probe against a fake terminal.
func ask(c *fakeConn, o *outer, getenv func(string) string) (Caps, []byte) {
	caps := detectEnv(getenv)
	keys := caps.probe(c, o, localTimeout)
	caps.override(getenv)
	return caps, keys
}

func TestProbeTerminals(t *testing.T) {
	apple := &fakeTerm{da1: "1;2", sync: -1}
	mosh := &fakeTerm{da1: "62", da2: "1;10;0", sync: -1, noREP: true}
	xtermjs := modern("xterm.js(6.1.0-beta.191)")
	xtermjs.da1, xtermjs.da2 = "1;2", "0;276;0"
	xtermjs.sgr = func(string) string { return "0" }
	rounds := modern("")
	rounds.da2, rounds.sgr = "41;1;0", func(string) string { return "0;38:5:234" }
	cp437 := &fakeTerm{da1: "6", sync: -1, noREP: true}
	bytesWide := &fakeTerm{da1: "1;2", sync: -1, width: func(r rune) int { return len(string(r)) }}
	ambiguous := modern("ghostty 1.4.0")
	ambiguous.width = func(r rune) int {
		if r == '▀' {
			return 2
		}
		return normalWidth(r)
	}
	noOctants := modern("ghostty 1.4.0")
	noOctants.width = func(r rune) int {
		if r >= 0x1cd00 && r <= 0x1cde5 {
			return 0
		}
		return normalWidth(r)
	}
	noCPR := modern("ghostty 1.4.0")
	noCPR.noCPR = true

	tests := []struct {
		name   string
		term   *fakeTerm
		env    []string
		want   string
		cells  string
		colors Depth
		sync   bool
		rep    bool
		mux    string
	}{
		{"ghostty", modern("ghostty 1.4.0"), nil, "ghostty", "octants", TrueColor, true, true, ""},
		{"ghostty tip build", modern("ghostty 1.5.0-main+abc"), nil, "ghostty", "octants", TrueColor, true, true, ""},
		{"kitty", modern("kitty(0.51.1)"), nil, "kitty", "octants", TrueColor, true, true, ""},
		{"vte", modern("VTE(7600)"), nil, "vte", "sextants", TrueColor, true, true, ""},
		{"leaked environment", modern("foot(1.16.2)"), []string{"TERM_PROGRAM", "ghostty", "TERM_PROGRAM_VERSION", "1.4.0"}, "foot", "sextants", TrueColor, true, true, ""},
		{"new terminal nobody knows", modern("supernova 9"), nil, "supernova", "quadrants", TrueColor, true, true, ""},
		{"terminal.app", apple, []string{"TERM_PROGRAM", "Apple_Terminal", "TERM_PROGRAM_VERSION", "488", "COLORTERM", "truecolor"}, "apple terminal", "quadrants", TrueColor, false, true, ""},
		{"terminal.app over ssh", apple, []string{"SSH_TTY", "x"}, "", "half", Colors256, false, true, ""},
		{"vs code", xtermjs, []string{"TERM_PROGRAM", "vscode", "TERM_PROGRAM_VERSION", "1.112.0"}, "vscode", "quadrants", TrueColor, true, true, ""},
		{"vs code over ssh", xtermjs, nil, "xterm.js", "quadrants", TrueColor, true, true, ""},
		{"alacritty by its DA2", &fakeTerm{da1: "6", da2: "0;1700;1", sync: 2}, []string{"TERM", "alacritty"}, "alacritty", "sextants", TrueColor, true, true, ""},
		{"windows terminal by its DA2", &fakeTerm{da1: "61;4;6", da2: "0;10;1", sync: 2, sgr: func(p string) string { return "0;38;2;" + p }}, nil, "windows terminal", "quadrants", TrueColor, true, true, ""},
		{"mosh from ghostty", mosh, []string{"TERM", "xterm-ghostty"}, "ghostty", "quadrants", Colors256, false, false, "mosh"},
		{"something swallows the name", &fakeTerm{da1: "1", sync: -1}, []string{"TERM", "xterm-ghostty"}, "ghostty", "quadrants", TrueColor, false, true, ""},
		{"proved truecolor", &fakeTerm{da1: "1", sync: 0, sgr: func(p string) string { return "38:2:" + strings.ReplaceAll(p, ";", ":") }}, nil, "", "quadrants", TrueColor, false, true, ""},
		{"rounds to 256", rounds, []string{"COLORTERM", "truecolor"}, "", "quadrants", Colors256, true, true, ""},
		{"linux console", cp437, []string{"TERM", "linux"}, "linux console", "half", Colors16, false, false, ""},
		{"bytes for characters", bytesWide, []string{"COLORTERM", "truecolor"}, "", "ascii", TrueColor, false, false, ""},
		{"utf-8 with a C locale", modern("kitty(0.51.1)"), []string{"LANG", "C"}, "kitty", "octants", TrueColor, true, true, ""},
		{"ambiguous is wide", ambiguous, nil, "ghostty", "ascii", TrueColor, true, false, ""},
		{"octants dropped on the way", noOctants, nil, "ghostty", "sextants", TrueColor, true, true, ""},
		{"no cursor reports", noCPR, nil, "ghostty", "quadrants", TrueColor, true, false, ""},
		{"tmux over ssh", &fakeTerm{name: "tmux 3.8a", da1: "1;2;4", da2: "84;0;0", sync: 2, refuse: true}, []string{"TERM", "screen-256color"}, "", "quadrants", Colors256, true, true, "tmux"},
		{"old tmux over ssh", &fakeTerm{da1: "1;2", da2: "84;0;0", sync: -1}, []string{"TERM", "screen-256color"}, "", "quadrants", Colors256, false, true, "tmux"},
		{"screen", &fakeTerm{da1: "1;2", da2: "83;50000;0", sync: -1, noREP: true}, []string{"TERM", "screen", "STY", "1.x"}, "", "quadrants", Colors256, false, false, "screen"},
	}
	for _, tt := range tests {
		for _, chunk := range []int{0, 1, 7} {
			t.Run(tt.name, func(t *testing.T) {
				term := *tt.term
				conn := &fakeConn{term: &term, chunk: chunk, keys: " q\x1b[A"}
				c, keys := ask(conn, nil, env(tt.env...))
				why := strings.Join(c.Why, "\n")
				if c.Name != tt.want || c.Cells() != tt.cells || c.Colors != tt.colors || c.Multiplexer != tt.mux {
					t.Errorf("got %q %s %s mux=%q, want %q %s %s mux=%q\n%s", c.Name, c.Cells(), c.Colors, c.Multiplexer, tt.want, tt.cells, tt.colors, tt.mux, why)
				}
				if c.Sync != tt.sync || c.REP != tt.rep {
					t.Errorf("sync=%v rep=%v, want %v %v", c.Sync, c.REP, tt.sync, tt.rep)
				}
				if string(keys) != " q\x1b[A" {
					t.Errorf("keys = %q", keys)
				}
				if conn.wrote != 1 {
					t.Errorf("%d writes, want one", conn.wrote)
				}
			})
		}
	}
}

func TestProbeNeverPrintsSextantsOnFoot(t *testing.T) {
	term := modern("foot(1.20.0)")
	c, _ := ask(&fakeConn{term: term}, nil, env("TERM", "foot"))
	if strings.ContainsRune(term.printed, '🬗') {
		t.Error("printed a sextant: foot 1.20.0 crashes on those")
	}
	if c.Sets&(Sextants|Wedges|Bars) != 0 {
		t.Errorf("foot 1.20.0 must not get U+1FB00-1FB9B, got %s", c.Sets)
	}
}

func TestProbeSilentTerminal(t *testing.T) {
	c, keys := ask(&fakeConn{term: &fakeTerm{mute: true}, keys: "q"}, nil,
		env("TERM", "xterm-ghostty", "TERM_PROGRAM", "ghostty", "TERM_PROGRAM_VERSION", "1.4.0"))
	if c.Cells() != "quadrants" || string(keys) != "q" {
		t.Errorf("got %s, keys %q: silence must not earn octants or cost keys", c.Cells(), keys)
	}
}

func TestProbeCellSize(t *testing.T) {
	tests := []struct {
		name       string
		cell, area string
		window     [4]int
		w, h       int
	}{
		{"cell report", "18;9", "900;800", [4]int{100, 50, 1, 1}, 9, 18},
		{"text area", "", "900;800", [4]int{100, 50, 0, 0}, 8, 18},
		{"tty driver", "", "", [4]int{100, 50, 1000, 1000}, 10, 20},
		{"nobody knows", "", "", [4]int{100, 50, 0, 0}, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			term := modern("ghostty 1.4.0")
			term.cell, term.area = tt.cell, tt.area
			c, _ := ask(&fakeConn{term: term, window: tt.window}, nil, env())
			if c.CellW != tt.w || c.CellH != tt.h {
				t.Errorf("got %dx%d, want %dx%d", c.CellW, c.CellH, tt.w, tt.h)
			}
		})
	}
}

func TestBehindTmux(t *testing.T) {
	inside := func() *fakeTerm {
		return &fakeTerm{name: "tmux 3.8a", da1: "1;2;4", da2: "84;0;0", sync: 2, refuse: true, cell: "18;9"}
	}
	tests := []struct {
		name   string
		tmux   string // what display-message printed
		want   string
		cells  string
		colors Depth
		hint   string
	}{
		{"ghostty", "ghostty 1.4.0\txterm-ghostty\t256,RGB,sync\t1\t3.8a", "ghostty", "octants", TrueColor, ""},
		{"alacritty without RGB", "\talacritty\t256,mouse\t1\t3.3a", "alacritty", "quadrants", Colors256, "set -as terminal-features ',alacritty:RGB'"},
		{"no utf-8 client", "ghostty 1.4.0\txterm-ghostty\t256,RGB\t0\t3.8a", "ghostty", "ascii", TrueColor, "tmux -u"},
		{"detached", "\t\t\t\t3.8a", "", "quadrants", Colors256, "nobody attached"},
		{"tmux in tmux", "tmux 3.8a\ttmux-256color\t256,RGB\t1\t3.8a", "", "quadrants", Colors256, "always claims all colours"},
		{"a terminal without a name", "\txterm-256color\tclipboard,title\t1\t3.8a", "", "quadrants", Colors256,
			"if this terminal has all of them, add this to tmux.conf and start tmux again: set -as terminal-features ',xterm-256color:RGB'"},
		{"a terminal without a name that tmux was told about", "\txterm-256color\tclipboard,RGB,title\t1\t3.8a", "", "quadrants", TrueColor, "unknown terminal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := parseOuter(tt.tmux + "\n")
			if o == nil {
				t.Fatal("not parsed")
			}
			c, _ := ask(&fakeConn{term: inside()}, o, env("TERM", "tmux-256color", "TMUX", "/tmp/s,1,0", "COLORTERM", "truecolor"))
			why := strings.Join(c.Why, "\n")
			if c.Name != tt.want || c.Cells() != tt.cells || c.Colors != tt.colors || c.Multiplexer != "tmux" {
				t.Errorf("got %q %s %s, want %q %s %s\n%s", c.Name, c.Cells(), c.Colors, tt.want, tt.cells, tt.colors, why)
			}
			if !strings.Contains(why, tt.hint) {
				t.Errorf("no %q in:\n%s", tt.hint, why)
			}
		})
	}
	if parseOuter("garbage") != nil || parseOuter("") != nil {
		t.Error("garbage from tmux must be ignored")
	}
}

func TestKeysDropsLateReplies(t *testing.T) {
	// The probe gave up in the middle of the name. The rest comes later, with a
	// space in it that would pause the film.
	term := modern("ghostty 1.4.0")
	answer := term.feed([]byte(question(widthProbes(""))))
	cut := strings.Index(answer, "tty 1.4")
	c, unread := ask(&fakeConn{term: modern("ghostty 1.4.0"), cut: cut}, nil, env())
	if c.Cells() != "half" {
		t.Errorf("cells = %s", c.Cells())
	}
	got, err := io.ReadAll(Keys(strings.NewReader(answer[cut:]+" x\x1b[Bq"), unread))
	if err != nil || string(got) != " x\x1b[Bq" {
		t.Errorf("keys = %q, %v", got, err)
	}
}

func TestKeysPassesTypingThrough(t *testing.T) {
	typed := []string{
		"q", " ", "\x03", "\x1b", "\x1b[A\x1b[B", "\x1bOP", "\x1b\x1b[A", "é🎬", "\x1b[15~", "\x1b[200~paste me\x1b[201~", "\x1b[<0;10;5M", "\x1bPq", "\x1b]q", "\x1b[q",
	}
	for _, s := range typed {
		// One key at a time, the way ReadControls reads.
		r := bufio.NewReaderSize(Keys(strings.NewReader(s), []byte("z")), 16)
		got, err := io.ReadAll(r)
		if err != nil || string(got) != "z"+s {
			t.Errorf("typed %q, got %q (%v)", s, got, err)
		}
	}
}

func FuzzParser(f *testing.F) {
	f.Add([]byte("\x1bP>|ghostty 1.4.0\x1b\\\x1b[?62;22c"))
	f.Add([]byte("\x1b[;;;R\x1b]\x1bP1\x1b\x1b[?2026;2$yq"))
	f.Fuzz(func(t *testing.T, data []byte) {
		p := parser{wantColumns: 2}
		for _, b := range data {
			p.feed(b)
		}
		if len(p.keys)+len(p.held) > len(data) {
			t.Errorf("%d bytes in, %d out", len(data), len(p.keys)+len(p.held))
		}
		if len(p.held) > maxHeld {
			t.Errorf("holding %d bytes", len(p.held))
		}
		var c Caps
		c.decide(p.replies, widthProbes(""), nil, localTimeout)
		if c.Sets != 0 && !c.Sets.Has(ASCII) {
			t.Errorf("sets without ascii: %s", c.Sets)
		}
	})
}

func TestProbeWithoutTTY(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	c, keys := Probe(null, null, env("TERM_PROGRAM", "ghostty", "TERM_PROGRAM_VERSION", "1.4.0"), 0)
	if c.Name != "ghostty" || len(keys) != 0 || !strings.Contains(strings.Join(c.Why, "\n"), "not a tty") {
		t.Errorf("%+v %q", c, keys)
	}
	if c, _ := Probe(nil, nil, env("TERM", "dumb"), 0); c.Sets != ASCII || c.Colors != Mono {
		t.Errorf("dumb: %+v", c)
	}
}

func TestDraws(t *testing.T) {
	c := Caps{Sets: text | Quadrants | Octants}
	for r, want := range map[rune]bool{
		'a': true, 'é': true, '▀': true, '▁': true, '▒': true, '▕': true, '▟': true, '┼': true,
		0x1cd00: true, 0x1cde5: true, 0x1cea0: false, 0x1fbe6: false, 0x1fb00: false, '⣿': false, '🎬': false, 0x1cde6: false, '\n': false,
	} {
		if c.Draws(r) != want {
			t.Errorf("Draws(%U) = %v", r, !want)
		}
	}
}
