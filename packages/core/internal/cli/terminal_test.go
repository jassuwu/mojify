package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jass/mojify/packages/core/internal/paint"
	"github.com/jass/mojify/packages/core/internal/termcaps"
)

func TestPaintOptionsNeverPromiseMoreThanTheTerminal(t *testing.T) {
	env := func(vars map[string]string) termcaps.Caps {
		return termcaps.FromEnv(func(k string) string { return vars[k] })
	}
	ghostty := paintOptions(env(map[string]string{"TERM": "xterm-ghostty", "TERM_PROGRAM": "ghostty", "TERM_PROGRAM_VERSION": "1.4.0", "COLORTERM": "truecolor", "LANG": "en_US.UTF-8"}))
	if ghostty.Shapes&paint.Octants == 0 || ghostty.Colors != paint.True {
		t.Fatalf("ghostty = %+v, want octants in truecolor", ghostty)
	}
	code := paintOptions(env(map[string]string{"TERM": "xterm-256color", "TERM_PROGRAM": "vscode", "COLORTERM": "truecolor", "LANG": "en_US.UTF-8"}))
	if code.Shapes&(paint.Octants|paint.Sextants|paint.Wedges) != 0 || code.Shapes&paint.Quadrants == 0 {
		t.Fatalf("vscode = %+v, want quadrants and nothing finer", code)
	}
	dumb := paintOptions(env(map[string]string{"TERM": "dumb"}))
	if dumb.Shapes != paint.ASCII || dumb.Colors != paint.Mono {
		t.Fatalf("dumb = %+v, want plain ascii without colour", dumb)
	}
}

func TestTerminalReportNamesTheTerminal(t *testing.T) {
	var out bytes.Buffer
	caps := termcaps.FromEnv(func(k string) string {
		return map[string]string{"TERM": "xterm-256color", "TERM_PROGRAM": "vscode", "COLORTERM": "truecolor", "LANG": "en_US.UTF-8"}[k]
	})
	writeTerminalReport(&out, caps, false)
	for _, want := range []string{"terminal vscode", "16 million colours"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("report misses %q:\n%s", want, out.String())
		}
	}
}
