package main

import (
	"fmt"

	"github.com/jass/mojify/packages/core/internal/glyph"
	"github.com/jass/mojify/packages/core/internal/paint"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/vt"
)

// shapeSet is what a terminal at that level draws. docs/terminals.md says which terminal is at which.
func shapeSet(level string) (paint.Shapes, error) {
	half := paint.ASCII | paint.Halves
	quadrants := half | paint.Eighths | paint.Shades | paint.Quadrants
	switch level {
	case "octants", "best":
		return paint.Best, nil
	case "sextants":
		return quadrants | paint.Sextants, nil
	case "quadrants":
		return quadrants, nil
	case "half":
		return half, nil
	case "ascii":
		return paint.ASCII, nil
	}
	return 0, fmt.Errorf("-shapes %s: want octants, sextants, quadrants, half or ascii", level)
}

var shapesOf = func() map[rune]paint.Shapes {
	m := map[rune]paint.Shapes{}
	add := func(s paint.Shapes, runes ...rune) {
		for _, r := range runes {
			m[r] |= s
		}
	}
	for r := rune(' '); r <= '~'; r++ {
		add(paint.ASCII, r)
	}
	add(paint.ASCII|paint.Halves, 0, ' ')
	add(paint.Halves, '▀', '▄', '█', '▌', '▐')
	for r := rune(0x2581); r <= 0x258F; r++ {
		add(paint.Eighths, r)
	}
	for r := rune(0x1FB82); r <= 0x1FB8B; r++ {
		add(paint.Eighths, r)
	}
	add(paint.Eighths, '▔', '▕', '▀', '▐')
	add(paint.Shades, '░', '▒', '▓')
	for i := 0; i < 256; i++ {
		add(paint.Octants, glyph.Octant(uint8(i)))
		add(paint.Braille, rune(0x2800+i))
		add(paint.Sextants, glyph.Sextant(uint8(i)))
		add(paint.Quadrants, glyph.Quadrant(uint8(i)))
	}
	add(paint.Wedges, glyph.Wedges()...)
	for r := rune(0x1FB68); r <= 0x1FB6F; r++ {
		add(paint.Wedges, r)
	}
	for r := rune(0x2500); r <= 0x257F; r++ {
		add(paint.Lines, r)
	}
	return m
}()

var palette = vt.XtermPalette()

// fit shows a cell on a terminal with fewer colours, the way a careless program would: the nearest ones.
// It reports whether the cell had to be changed.
func (n nearest) fit(c render.Cell, depth paint.Depth) (render.Cell, bool) {
	was := c
	switch depth {
	case paint.True:
		return c, false
	case paint.Mono:
		c.HasColor, c.HasBG = false, false
		c.R, c.G, c.B, c.BR, c.BG, c.BB = 0, 0, 0, 0, 0, 0
		return c, was.HasColor || was.HasBG
	}
	from, to := 16, 256 // the first sixteen are whatever the user made them
	if depth == paint.Colors16 {
		from, to = 0, 16
	}
	if c.HasColor {
		c.R, c.G, c.B = n.to(c.R, c.G, c.B, from, to)
	}
	if c.HasBG {
		c.BR, c.BG, c.BB = n.to(c.BR, c.BG, c.BB, from, to)
	}
	return c, c != was
}

// nearest remembers which palette colour is closest to which.
type nearest map[[4]uint8][3]uint8

func (n nearest) to(r, g, b uint8, from, to int) (uint8, uint8, uint8) {
	k := [4]uint8{r, g, b, uint8(from)}
	if c, ok := n[k]; ok {
		return c[0], c[1], c[2]
	}
	best, at := 1<<30, from
	for i := from; i < to; i++ {
		p := palette[i]
		dr, dg, db := int(p[0])-int(r), int(p[1])-int(g), int(p[2])-int(b)
		if d := 3*dr*dr + 6*dg*dg + db*db; d < best {
			best, at = d, i
		}
	}
	if len(n) > 1<<20 {
		clear(n)
	}
	n[k] = palette[at]
	return palette[at][0], palette[at][1], palette[at][2]
}
