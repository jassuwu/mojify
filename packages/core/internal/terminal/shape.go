package terminal

import (
	"sync"

	"github.com/jass/mojify/packages/core/internal/glyph"
)

// inverse returns the character that fills exactly what r leaves empty, or 0. Drawn with its two
// colours swapped it looks the same, so the encoder can pick whichever leaves more of the
// terminal's current colours in place.
func inverse(r rune) rune {
	switch {
	case r >= 0x2580 && r < 0x25A0:
		return inverseBlocks[r-0x2580]
	case r >= 0x1CD00 && r < 0x1CDE8:
		return inverseOctants[r-0x1CD00]
	case r >= 0x1CEA0 && r < 0x1CEB0:
		return inverseQuarters[r-0x1CEA0]
	case r >= 0x1FB3C && r < 0x1FB68:
		return inverseWedges()[r-0x1FB3C]
	case r >= 0x1FB00 && r < 0x1FBF0:
		return inverseLegacy[r-0x1FB00]
	}
	return 0
}

var (
	inverseBlocks   [0x20]rune
	inverseOctants  [0xE8]rune
	inverseQuarters [0x10]rune
	inverseLegacy   [0xF0]rune
)

func init() {
	set := func(a, b rune) {
		if a == ' ' || b == ' ' { // the full block has no partner: flat cells are spaces
			return
		}
		for _, p := range [2][2]rune{{a, b}, {b, a}} {
			switch r := p[0]; {
			case r >= 0x2580 && r < 0x25A0:
				inverseBlocks[r-0x2580] = p[1]
			case r >= 0x1CD00 && r < 0x1CDE8:
				inverseOctants[r-0x1CD00] = p[1]
			case r >= 0x1CEA0 && r < 0x1CEB0:
				inverseQuarters[r-0x1CEA0] = p[1]
			case r >= 0x1FB00 && r < 0x1FBF0:
				inverseLegacy[r-0x1FB00] = p[1]
			}
		}
	}
	// Bars filled from one edge, by eighths, and from the opposite edge.
	below := [8]rune{0, '▁', '▂', '▃', '▄', '▅', '▆', '▇'}
	above := [8]rune{0, '▔', 0x1FB82, 0x1FB83, '▀', 0x1FB84, 0x1FB85, 0x1FB86}
	left := [8]rune{0, '▏', '▎', '▍', '▌', '▋', '▊', '▉'}
	right := [8]rune{0, '▕', 0x1FB87, 0x1FB88, '▐', 0x1FB89, 0x1FB8A, 0x1FB8B}
	for i := 1; i < 8; i++ {
		set(below[i], above[8-i])
		set(left[i], right[8-i])
	}
	for b := 1; b < 63; b++ {
		set(glyph.Sextant(uint8(b)), glyph.Sextant(uint8(^b&63)))
	}
	for b := 1; b < 255; b++ {
		set(glyph.Octant(uint8(b)), glyph.Octant(uint8(^b)))
	}
}

// inverseWedges pairs the smooth diagonals by drawing them, the first time one is used.
var inverseWedges = sync.OnceValue(func() (out [0x2C]rune) {
	const w, h = 12, 24
	runes := glyph.Wedges()
	masks := make([][]uint8, len(runes))
	for i, r := range runes {
		masks[i] = make([]uint8, w*h)
		glyph.Draw(masks[i], r, w, h)
	}
	for i := range runes {
		for j := range runes {
			fits := true
			for k := range masks[i] {
				if d := int(masks[i][k]) + int(masks[j][k]) - 255; d < -24 || d > 24 {
					fits = false
					break
				}
			}
			if fits && runes[i] >= 0x1FB3C && runes[i] < 0x1FB68 {
				out[runes[i]-0x1FB3C] = runes[j]
			}
		}
	}
	return out
})

// coverage is how much of each square of a 2 wide, 4 high grid a character fills, 0 to 255. It is how
// the encoder judges whether two different cells look alike.
type coverage [8]uint8

func coverageOf(r rune) (c coverage, ok bool) {
	const w, h = 8, 24
	var mask [w * h]uint8
	if !glyph.Draw(mask[:], r, w, h) {
		return c, false
	}
	for s := range c {
		sum := 0
		for y := s / 2 * h / 4; y < (s/2+1)*h/4; y++ {
			for x := s % 2 * w / 2; x < (s%2+1)*w/2; x++ {
				sum += int(mask[y*w+x])
			}
		}
		c[s] = uint8(sum / (w * h / 8))
	}
	return c, true
}
