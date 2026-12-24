package glyph

import "math"

// Shapes no painter was built on yet but that the same terminals draw: triangles, sixteenths,
// checkerboards, separated blocks.

// quarters are cells filled in sixteenths, U+1CE90 to U+1CEAF: x0, y0, x1, y1 in quarters of the cell.
var quarters = [32][4]uint8{
	{0, 0, 1, 1}, {1, 0, 2, 1}, {2, 0, 3, 1}, {3, 0, 4, 1},
	{0, 1, 1, 2}, {1, 1, 2, 2}, {2, 1, 3, 2}, {3, 1, 4, 2},
	{0, 2, 1, 3}, {1, 2, 2, 3}, {2, 2, 3, 3}, {3, 2, 4, 3},
	{0, 3, 1, 4}, {1, 3, 2, 4}, {2, 3, 3, 4}, {3, 3, 4, 4},
	{2, 3, 4, 4}, {1, 3, 4, 4}, {0, 3, 3, 4}, {0, 3, 2, 4},
	{0, 2, 1, 4}, {0, 1, 1, 4}, {0, 0, 1, 3}, {0, 0, 1, 2},
	{0, 0, 2, 1}, {0, 0, 3, 1}, {1, 0, 4, 1}, {2, 0, 4, 1},
	{3, 0, 4, 2}, {3, 0, 4, 3}, {3, 1, 4, 4}, {3, 2, 4, 4},
}

func drawMore(dst []uint8, r rune, w, h, line int) bool {
	fw, fh := float64(w), float64(h)
	fill := func(x0, y0, x1, y1 float64) { box(dst, w, h, lo(x0, w), lo(y0, h), hi(x1, w), hi(y1, h)) }
	shade := func(x0, y0, x1, y1 int, a uint8) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				dst[y*w+x] = a
			}
		}
	}
	halfW, halfH := hi(0.5, w), hi(0.5, h)
	mid := point{math.Round(fw / 2), math.Round(fh / 2)}
	corner := [4]point{{0, 0}, {fw, 0}, {fw, fh}, {0, fh}} // clockwise from the top left
	edge := func(i int) { fillPath(dst, w, h, 255, []point{mid, corner[i], corner[(i+1)%4]}) }
	switch {
	case r >= 0x1CE90 && r <= 0x1CEAF:
		q := quarters[r-0x1CE90]
		fill(float64(q[0])/4, float64(q[1])/4, float64(q[2])/4, float64(q[3])/4)
	case r >= 0x1FB68 && r <= 0x1FB6F: // a triangle on one side, or everything but
		edge([4]int{3, 0, 1, 2}[(r-0x1FB68)%4])
		if r < 0x1FB6C {
			for i := range dst {
				dst[i] = 255 - dst[i]
			}
		}
	case r == 0x1FB9A:
		edge(0)
		edge(2)
	case r == 0x1FB9B:
		edge(3)
		edge(1)
	case r >= 0x25E2 && r <= 0x25E5: // ◢ ◣ ◤ ◥
		cornerTriangle(dst, w, h, [4]int{2, 3, 0, 1}[r-0x25E2], 255)
	case r >= 0x1FB9C && r <= 0x1FB9F:
		cornerTriangle(dst, w, h, int(r-0x1FB9C), 0x80)
	case r == 0x1FB7C:
		fill(0, 0, 1.0/8, 1)
		fill(0, 7.0/8, 1, 1)
	case r == 0x1FB7D:
		fill(0, 0, 1.0/8, 1)
		fill(0, 0, 1, 1.0/8)
	case r == 0x1FB7E:
		fill(7.0/8, 0, 1, 1)
		fill(0, 0, 1, 1.0/8)
	case r == 0x1FB7F:
		fill(7.0/8, 0, 1, 1)
		fill(0, 7.0/8, 1, 1)
	case r == 0x1FB80:
		fill(0, 0, 1, 1.0/8)
		fill(0, 7.0/8, 1, 1)
	case r == 0x1FB81:
		for _, n := range []float64{0, 2, 4, 7} {
			fill(0, n/8, 1, (n+1)/8)
		}
	case r == 0x1FB8C:
		shade(0, 0, halfW, h, 0x80)
	case r == 0x1FB8D:
		shade(w-halfW, 0, w, h, 0x80)
	case r == 0x1FB8E:
		shade(0, 0, w, halfH, 0x80)
	case r == 0x1FB8F:
		shade(0, h-halfH, w, h, 0x80)
	case r >= 0x1FB90 && r <= 0x1FB94 && r != 0x1FB93:
		shade(0, 0, w, h, 0x80)
		switch r {
		case 0x1FB91:
			fill(0, 0, 1, 0.5)
		case 0x1FB92:
			fill(0, 0.5, 1, 1)
		case 0x1FB94:
			fill(0.5, 0, 1, 1)
		}
	case r == 0x1FB95 || r == 0x1FB96:
		rows := int(math.Round(4 * (fh / fw)))
		for x := 0; x < 4; x++ {
			for y := 0; y < rows; y++ {
				if (x+y)%2 == int(r-0x1FB95) {
					box(dst, w, h, w*x/4, h*y/rows, w*(x+1)/4, h*(y+1)/rows)
				}
			}
		}
	case r == 0x1FB97:
		box(dst, w, h, 0, h/4, w, 2*h/4)
		box(dst, w, h, 0, 3*h/4, w, h)
	case r == 0x1FBCE:
		fill(0, 0, 2.0/3, 1)
	case r == 0x1FBCF:
		fill(0, 0, 1.0/3, 1)
	case r == 0x1FBE4:
		box(dst, w, h, (w-halfW)/2, 0, (w-halfW)/2+halfW, halfH)
	case r == 0x1FBE5:
		box(dst, w, h, (w-halfW)/2, h-halfH, (w-halfW)/2+halfW, h)
	case r >= 0x1FBD0 && r <= 0x1FBDF:
		for _, l := range cellDiagonals[r-0x1FBD0] {
			at := func(p [2]uint8) point { return point{float64(p[0]) * fw / 2, float64(p[1]) * fh / 2} }
			strokePath(dst, w, h, float64(line), at(l[0]), at(l[1]))
		}
	case r > 0x1CC20 && r <= 0x1CC2F:
		separated(dst, uint8(r-0x1CC20), 2, w, h)
	case r > 0x1CE50 && r <= 0x1CE8F:
		separated(dst, uint8(r-0x1CE50), 3, w, h)
	default:
		return false
	}
	return true
}

// cellDiagonals are the lines of U+1FBD0 to U+1FBDF, between points in halves of the cell.
var cellDiagonals = [16][][2][2]uint8{
	{{{2, 1}, {0, 2}}}, {{{2, 0}, {0, 1}}}, {{{0, 0}, {2, 1}}}, {{{0, 1}, {2, 2}}},
	{{{0, 0}, {1, 2}}}, {{{1, 0}, {2, 2}}}, {{{2, 0}, {1, 2}}}, {{{1, 0}, {0, 2}}},
	{{{0, 0}, {1, 1}}, {{1, 1}, {2, 0}}}, {{{2, 0}, {1, 1}}, {{1, 1}, {2, 2}}},
	{{{0, 2}, {1, 1}}, {{1, 1}, {2, 2}}}, {{{0, 0}, {1, 1}}, {{1, 1}, {0, 2}}},
	{{{0, 0}, {1, 2}}, {{1, 2}, {2, 0}}}, {{{2, 0}, {0, 1}}, {{0, 1}, {2, 2}}},
	{{{0, 2}, {1, 0}}, {{1, 0}, {2, 2}}}, {{{0, 0}, {2, 1}}, {{2, 1}, {0, 2}}},
}

// cornerTriangle fills half the cell, on the side of one corner (clockwise from the top left).
func cornerTriangle(dst []uint8, w, h, corner int, a uint8) {
	fw, fh := float64(w), float64(h)
	c := [4]point{{0, 0}, {fw, 0}, {fw, fh}, {0, fh}}
	fillPath(dst, w, h, a, []point{c[(corner+3)%4], c[corner], c[(corner+1)%4]})
}

// separated draws quadrants or sextants with a gap around each square.
func separated(dst []uint8, bits uint8, rows, w, h int) {
	gap := max(1, w/12)
	midX := gap*2 + w%2
	bw := (w - gap*2 - midX) / 2
	midY, bh := gap*2+h%2, 0
	inner := 0 // height of the middle row, which takes what is left over
	if rows == 2 {
		bh = (h - gap*2 - midY) / 2
	} else {
		midY = gap*2 + h%3/2
		bh = (h - gap*2 - midY*2) / 3
		inner = h - gap*2 - midY*2 - bh*2
	}
	for i := 0; i < rows*2; i++ {
		if bits>>i&1 == 0 {
			continue
		}
		x, y, height := gap+i%2*(bw+midX), gap, bh
		if row := i / 2; rows == 2 {
			y += row * (bh + midY)
		} else if row == 1 {
			y, height = y+bh+midY, inner
		} else if row == 2 {
			y += bh + midY + inner + midY
		}
		box(dst, w, h, x, y, x+bw, y+height)
	}
}
