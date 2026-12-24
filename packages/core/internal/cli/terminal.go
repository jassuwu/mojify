package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jass/mojify/packages/core/internal/paint"
	"github.com/jass/mojify/packages/core/internal/termcaps"
)

// paintOptions tells a painter what the terminal it paints for can draw.
func paintOptions(caps termcaps.Caps) paint.Options {
	options := paint.Options{CellW: caps.CellW, CellH: caps.CellH}
	if caps.Recolors {
		options.Contrast = 4.5 // what VS Code does unless told otherwise
	}
	for _, group := range []struct {
		has termcaps.Set
		use paint.Shapes
	}{
		{termcaps.ASCII, paint.ASCII},
		{termcaps.Half, paint.Halves},
		{termcaps.Eighths, paint.Eighths},
		{termcaps.Shades, paint.Shades},
		{termcaps.BoxLines, paint.Lines},
		{termcaps.Quadrants, paint.Quadrants},
		{termcaps.Sextants, paint.Sextants},
		{termcaps.Wedges, paint.Wedges},
		{termcaps.Braille, paint.Braille},
		{termcaps.Octants, paint.Octants},
	} {
		if caps.Sets.Has(group.has) {
			options.Shapes |= group.use
		}
	}
	switch caps.Colors {
	case termcaps.TrueColor:
		options.Colors = paint.True
	case termcaps.Colors256:
		options.Colors = paint.Colors256
	case termcaps.Colors16:
		options.Colors = paint.Colors16
	default:
		options.Colors = paint.Mono
	}
	return options
}

// writeTerminalReport says which terminal this is and how many colours it shows.
func writeTerminalReport(w io.Writer, caps termcaps.Caps, verbose bool) {
	name := strings.TrimSpace(caps.Name + " " + caps.Version)
	if name == "" {
		name = "unknown"
	}
	if caps.Multiplexer != "" {
		name += " in " + caps.Multiplexer
	}
	if caps.Remote {
		name += " over ssh"
	}
	colors := map[termcaps.Depth]string{
		termcaps.TrueColor: "16 million colours", termcaps.Colors256: "256 colours",
		termcaps.Colors16: "16 colours", termcaps.Mono: "no colour",
	}[caps.Colors]
	fmt.Fprintf(w, "\nterminal %s, %s\n", name, colors)
	if verbose {
		for _, why := range caps.Why {
			fmt.Fprintf(w, "         %s\n", why)
		}
	}
}

// currentTerminal asks the terminal on stdin and stdout what it is.
func currentTerminal() termcaps.Caps {
	caps, _ := termcaps.Probe(os.Stdin, os.Stdout, os.Getenv, 0)
	return caps
}
