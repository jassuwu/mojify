package terminal

import (
	"strconv"

	"github.com/jass/mojify/packages/core/internal/termcaps"
)

// ink is a colour as it goes over the wire: nothing (the terminal's own), an entry of its palette, or
// 24 bits.
type ink uint32

const (
	inkIndexed ink = 1 << 24
	inkRGB     ink = 2 << 24
	inkKind    ink = 0xFF << 24
)

func rgb(r, g, b uint8) ink { return inkRGB | ink(r)<<16 | ink(g)<<8 | ink(b) }

// brightInk reports whether c is one of the palette's second eight.
func brightInk(c ink) bool { return c&inkKind == inkIndexed && c&255 >= 8 && c&255 < 16 }

// mix picks the closest colour the terminal can show.
func mix(depth termcaps.Depth, r, g, b uint8) ink {
	switch depth {
	case termcaps.TrueColor:
		return rgb(r, g, b)
	case termcaps.Colors256:
		return inkIndexed | ink(nearest256(r, g, b))
	case termcaps.Colors16:
		return inkIndexed | ink(nearest16(r, g, b))
	}
	return 0
}

// far reports whether two colours differ by more than tol in any channel. Palette entries are only
// ever the same or not.
func far(a, b ink, tol int) bool {
	if a == b {
		return false
	}
	if tol == 0 || a&inkKind != inkRGB || b&inkKind != inkRGB {
		return true
	}
	for shift := 0; shift < 24; shift += 8 {
		if d := int(a>>shift&255) - int(b>>shift&255); d > tol || d < -tol {
			return true
		}
	}
	return false
}

// decimals saves formatting the same 256 numbers a hundred thousand times a second.
var decimals = func() (t [256]string) {
	for i := range t {
		t[i] = strconv.Itoa(i)
	}
	return t
}()

// appendInk writes the numbers that select c as a foreground or background colour.
func appendInk(dst []byte, c ink, background bool) []byte {
	switch c & inkKind {
	case inkRGB:
		if background {
			dst = append(dst, "48;2;"...)
		} else {
			dst = append(dst, "38;2;"...)
		}
		dst = append(dst, decimals[c>>16&255]...)
		dst = append(dst, ';')
		dst = append(dst, decimals[c>>8&255]...)
		dst = append(dst, ';')
		return append(dst, decimals[c&255]...)
	case inkIndexed:
		n, base := int(c&255), 30
		if background {
			base = 40
		}
		switch {
		case n < 8:
			return append(dst, decimals[base+n]...)
		case n < 16:
			return append(dst, decimals[base+60+n-8]...)
		case background:
			dst = append(dst, "48;5;"...)
		default:
			dst = append(dst, "38;5;"...)
		}
		return append(dst, decimals[n]...)
	}
	if background {
		return append(dst, "49"...)
	}
	return append(dst, "39"...)
}

// inkLen is how many bytes appendInk writes.
func inkLen(c ink) int {
	switch c & inkKind {
	case inkRGB:
		return 7 + len(decimals[c>>16&255]) + len(decimals[c>>8&255]) + len(decimals[c&255])
	case inkIndexed:
		switch n := int(c & 255); {
		case n < 8:
			return 2
		case n < 16:
			return 3
		default:
			return 5 + len(decimals[n])
		}
	}
	return 2
}

var cubeLevels = [6]int{0, 95, 135, 175, 215, 255}

// nearest256 finds the closest entry of the fixed part of the palette, 16 to 255. The first 16 belong
// to the user's theme and could be anything.
func nearest256(r, g, b uint8) uint8 {
	level := func(v uint8) int {
		switch {
		case v < 48:
			return 0
		case v < 115:
			return 1
		}
		return (int(v) - 35) / 40
	}
	ri, gi, bi := level(r), level(g), level(b)
	cube := distance(r, g, b, cubeLevels[ri], cubeLevels[gi], cubeLevels[bi])
	grey := (int(r)*3 + int(g)*6 + int(b) + 5) / 10
	step := min(23, max(0, (grey-3)/10))
	v := 8 + 10*step
	if distance(r, g, b, v, v, v) < cube {
		return uint8(232 + step)
	}
	return uint8(16 + 36*ri + 6*gi + bi)
}

var basic16 = [16][3]int{
	{0, 0, 0}, {205, 0, 0}, {0, 205, 0}, {205, 205, 0}, {0, 0, 238}, {205, 0, 205}, {0, 205, 205}, {229, 229, 229},
	{127, 127, 127}, {255, 0, 0}, {0, 255, 0}, {255, 255, 0}, {92, 92, 255}, {255, 0, 255}, {0, 255, 255}, {255, 255, 255},
}

func nearest16(r, g, b uint8) uint8 {
	best, at := 1<<30, 0
	for i, c := range basic16 {
		if d := distance(r, g, b, c[0], c[1], c[2]); d < best {
			best, at = d, i
		}
	}
	return uint8(at)
}

func distance(r, g, b uint8, x, y, z int) int {
	dr, dg, db := int(r)-x, int(g)-y, int(b)-z
	return 3*dr*dr + 6*dg*dg + db*db
}
