// Package glyph knows what characters look like: which pixels of a terminal cell a character fills.
//
// Modern terminals draw blocks, quadrants, sextants, octants and wedges themselves, exactly to the
// cell's edges, so their shapes are geometry and can be computed here without any font. Draw follows
// Ghostty 1.4 to the pixel (ghostty_test.go holds it against Ghostty's own reference pictures).
// Letters come from a font and are not handled by Draw.
package glyph

import "math"

// Octant returns the character that fills the given squares of a 2 wide, 4 high grid.
// Bit 0 is the top left square, bit 1 the top right, bit 2 the left of the next row, and so on.
func Octant(bits uint8) rune { return octantRune[bits] }

// Sextant is Octant for a 2 wide, 3 high grid.
func Sextant(bits uint8) rune { return sextantRune[bits&63] }

// Quadrant is Octant for a 2 wide, 2 high grid.
func Quadrant(bits uint8) rune { return quadrantRune[bits&15] }

var quadrantRune = [16]rune{' ', '▘', '▝', '▀', '▖', '▌', '▞', '▛', '▗', '▚', '▐', '▜', '▄', '▙', '▟', '█'}

type gridShape struct {
	rows int
	bits uint8
}

var (
	gridShapes  = map[rune]gridShape{}
	wedgeShapes = map[rune]wedge{}
	// bars are cells filled from one edge, in eighths: x0, y0, x1, y1.
	bars = map[rune][4]float64{
		'▁': {0, 7, 8, 8}, '▂': {0, 6, 8, 8}, '▃': {0, 5, 8, 8}, '▄': {0, 4, 8, 8},
		'▅': {0, 3, 8, 8}, '▆': {0, 2, 8, 8}, '▇': {0, 1, 8, 8}, '█': {0, 0, 8, 8},
		'▉': {0, 0, 7, 8}, '▊': {0, 0, 6, 8}, '▋': {0, 0, 5, 8}, '▌': {0, 0, 4, 8},
		'▍': {0, 0, 3, 8}, '▎': {0, 0, 2, 8}, '▏': {0, 0, 1, 8}, '▐': {4, 0, 8, 8},
		'▀': {0, 0, 8, 4}, '▔': {0, 0, 8, 1}, '▕': {7, 0, 8, 8},
		0x1FB82: {0, 0, 8, 2}, 0x1FB83: {0, 0, 8, 3}, 0x1FB84: {0, 0, 8, 5}, 0x1FB85: {0, 0, 8, 6}, 0x1FB86: {0, 0, 8, 7},
		0x1FB87: {6, 0, 8, 8}, 0x1FB88: {5, 0, 8, 8}, 0x1FB89: {3, 0, 8, 8}, 0x1FB8A: {2, 0, 8, 8}, 0x1FB8B: {1, 0, 8, 8},
		0x1FB70: {1, 0, 2, 8}, 0x1FB71: {2, 0, 3, 8}, 0x1FB72: {3, 0, 4, 8}, 0x1FB73: {4, 0, 5, 8}, 0x1FB74: {5, 0, 6, 8}, 0x1FB75: {6, 0, 7, 8},
		0x1FB76: {0, 1, 8, 2}, 0x1FB77: {0, 2, 8, 3}, 0x1FB78: {0, 3, 8, 4}, 0x1FB79: {0, 4, 8, 5}, 0x1FB7A: {0, 5, 8, 6}, 0x1FB7B: {0, 6, 8, 7},
	}
	shades = map[rune]uint8{'░': 0x40, '▒': 0x80, '▓': 0xC0}
)

func init() {
	for bits := 0; bits < 64; bits++ {
		gridShapes[sextantRune[bits]] = gridShape{3, uint8(bits)}
	}
	for bits := 0; bits < 256; bits++ {
		gridShapes[octantRune[bits]] = gridShape{4, uint8(bits)}
	}
	for bits := 0; bits < 16; bits++ {
		gridShapes[quadrantRune[bits]] = gridShape{2, uint8(bits)}
	}
	for _, w := range wedges {
		wedgeShapes[w.r] = w
	}
}

// Wedges lists the characters that are one straight cut through the cell.
func Wedges() []rune {
	out := make([]rune, len(wedges))
	for i, w := range wedges {
		out[i] = w.r
	}
	return out
}

// Draw writes the coverage of r (0 empty, 255 full) into dst, a w by h cell, and reports whether r is
// a character whose shape is geometry. dst must hold w*h bytes. Lines get the usual width for the size.
func Draw(dst []uint8, r rune, w, h int) bool { return DrawLines(dst, r, w, h, LineWidth(h)) }

// DrawLines is Draw with the thickness of a light line given.
func DrawLines(dst []uint8, r rune, w, h, line int) bool {
	dst = dst[:w*h]
	clear(dst)
	if r == ' ' || r == 0 {
		return true
	}
	if s, ok := shades[r]; ok {
		for i := range dst {
			dst[i] = s
		}
		return true
	}
	if r == 0x1FBE6 || r == 0x1FBE7 {
		// The middle two rows of one side. Named as a block of its own, so it is rounded as one block
		// and not as two octants: on some cell heights it is a pixel shorter.
		bw, bh := hi(0.5, w), hi(0.5, h)
		x, y := 0, (h-bh)/2
		if r == 0x1FBE7 {
			x = w - bw
		}
		box(dst, w, h, x, y, x+bw, y+bh)
		return true
	}
	if g, ok := gridShapes[r]; ok {
		for i := 0; i < g.rows*2; i++ {
			if g.bits>>i&1 == 0 {
				continue
			}
			col, row := i%2, i/2
			box(dst, w, h,
				lo(float64(col)/2, w), lo(float64(row)/float64(g.rows), h),
				hi(float64(col+1)/2, w), hi(float64(row+1)/float64(g.rows), h))
		}
		return true
	}
	if b, ok := bars[r]; ok {
		box(dst, w, h, lo(b[0]/8, w), lo(b[1]/8, h), hi(b[2]/8, w), hi(b[3]/8, h))
		return true
	}
	if wd, ok := wedgeShapes[r]; ok {
		fillPath(dst, w, h, 255, wd.polygon(w, h))
		return true
	}
	if r >= 0x2800 && r <= 0x28FF {
		drawBraille(dst, uint8(r-0x2800), w, h)
		return true
	}
	if r >= 0x2500 && r <= 0x257F {
		drawBox(dst, r, w, h, line)
		return true
	}
	return drawMore(dst, r, w, h, line)
}

// lo and hi round a fraction of the cell to a pixel so that neighbouring pieces meet or overlap,
// never leave a gap.
func lo(f float64, size int) int { return size - int(math.Round((1-f)*float64(size))) }
func hi(f float64, size int) int { return int(math.Round(f * float64(size))) }

func box(dst []uint8, w, h, x0, y0, x1, y1 int) {
	for y := max(y0, 0); y < min(y1, h); y++ {
		for x := max(x0, 0); x < min(x1, w); x++ {
			dst[y*w+x] = 255
		}
	}
}

// polygon is the filled side of the cut, in pixels: the cut itself, then the corners on that side.
func (wd wedge) polygon(w, h int) []point {
	at := func(x, y uint8) point {
		return point{float64(x) / 2 * float64(w), float64(y) * (1.0 / 3.0) * float64(h)}
	}
	a, b := at(wd.ax, wd.ay), at(wd.bx, wd.by)
	side := func(p point) float64 { return (b.x-a.x)*(p.y-a.y) - (b.y-a.y)*(p.x-a.x) }
	inside := side(at(wd.cx, wd.cy))
	// Walk the cell's outline from b back to a, on the filled side.
	ring := [][2]uint8{{0, 0}, {1, 0}, {2, 0}, {2, 1}, {2, 2}, {2, 3}, {1, 3}, {0, 3}, {0, 2}, {0, 1}}
	index := func(x, y uint8) int {
		for i, p := range ring {
			if p == [2]uint8{x, y} {
				return i
			}
		}
		panic("glyph: wedge corner not on the cell's edge")
	}
	from, to := index(wd.bx, wd.by), index(wd.ax, wd.ay)
	for _, step := range []int{1, len(ring) - 1} {
		poly, ok := []point{a, b}, true
		for i := (from + step) % len(ring); i != to; i = (i + step) % len(ring) {
			p := at(ring[i][0], ring[i][1])
			ok = ok && side(p)*inside > 0
			poly = append(poly, p)
		}
		if ok {
			return poly
		}
	}
	panic("glyph: wedge has no filled side")
}

// drawBraille spreads what space is left over first to the gaps, then to the margins, then to the dots,
// so that every dot is the same size.
func drawBraille(dst []uint8, bits uint8, w, h int) {
	dot, gapX, gapY := min(w/4, h/8), w/4, h/8
	marginX, marginY := gapX/2, gapY/2
	leftX := w - 2*marginX - gapX - 2*dot
	leftY := h - 2*marginY - 3*gapY - 4*dot
	if leftX >= 2 && leftY >= 4 && dot == 0 {
		dot, leftX, leftY = dot+1, leftX-2, leftY-4
	}
	if leftX >= 2 && marginX == 0 {
		marginX, leftX = 1, leftX-2
	}
	if leftY >= 2 && marginY == 0 {
		marginY, leftY = 1, leftY-2
	}
	if leftX >= 1 {
		gapX, leftX = gapX+1, leftX-1
	}
	if leftY >= 3 {
		gapY, leftY = gapY+1, leftY-3
	}
	if leftX >= 2 {
		marginX, leftX = marginX+1, leftX-2
	}
	if leftY >= 2 {
		marginY, leftY = marginY+1, leftY-2
	}
	if leftX >= 2 && leftY >= 4 {
		dot++
	}
	// Unicode numbers the dots down the left column, then the right, with the bottom row last.
	order := [8][2]int{{0, 0}, {0, 1}, {0, 2}, {1, 0}, {1, 1}, {1, 2}, {0, 3}, {1, 3}}
	for i, p := range order {
		if bits>>i&1 == 0 {
			continue
		}
		x0, y0 := marginX+p[0]*(dot+gapX), marginY+p[1]*(dot+gapY)
		box(dst, w, h, x0, y0, x0+dot, y0+dot)
	}
}
