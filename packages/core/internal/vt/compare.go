package vt

import (
	"fmt"
	"strings"

	"github.com/jass/mojify/packages/core/internal/render"
)

// SameLook reports whether two cells look the same on any terminal, however they were written: an empty
// cell is a space, a space has no foreground, a covered cell shows nothing of its own.
func SameLook(a, b render.Cell) bool { return normal(a) == normal(b) }

func normal(c render.Cell) render.Cell {
	if c.Cont {
		return render.Cell{Cont: true}
	}
	if c.Ch == 0 {
		c.Ch = ' '
	}
	if c.Ch == ' ' || c.Ch == 0xA0 || c.Ch == 0x2800 {
		c.Ch, c.HasColor, c.Bold = ' ', false, false
	}
	if !c.HasColor {
		c.R, c.G, c.B = 0, 0, 0
	}
	if !c.HasBG {
		c.BR, c.BG, c.BB = 0, 0, 0
	}
	return c
}

// Diff says how got looks different from want, or "" when it doesn't. got may be larger than want, as a
// screen is larger than the picture on it: cells outside want must then be blank.
func Diff(want, got render.CharacterFrame) string {
	if got.Width < want.Width || got.Height < want.Height {
		return fmt.Sprintf("a %dx%d screen is too small for a %dx%d frame", got.Width, got.Height, want.Width, want.Height)
	}
	n := 0
	var b strings.Builder
	for y := 0; y < got.Height; y++ {
		for x := 0; x < got.Width; x++ {
			var w render.Cell
			if x < want.Width && y < want.Height {
				w = want.Cells[y*want.Width+x]
			}
			if g := got.Cells[y*got.Width+x]; !SameLook(w, g) {
				if n++; n <= 8 {
					fmt.Fprintf(&b, "row %d column %d: want %s, got %s\n", y+1, x+1, describe(w), describe(g))
				}
			}
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%d cells differ\n%s", n, b.String())
}

func describe(c render.Cell) string {
	if c.Cont {
		return "covered"
	}
	s := fmt.Sprintf("%q", c.Ch)
	if c.HasColor {
		s += fmt.Sprintf(" #%02x%02x%02x", c.R, c.G, c.B)
	}
	if c.HasBG {
		s += fmt.Sprintf(" on #%02x%02x%02x", c.BR, c.BG, c.BB)
	}
	if c.Bold {
		s += " bold"
	}
	if c.Wide {
		s += " wide"
	}
	return s
}
