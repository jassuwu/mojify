package glyph

import (
	"math"
	"sort"
)

type point struct{ x, y float64 }

// fillPath fills closed polygons (non-zero winding) the way z2d does, the library Ghostty draws its
// slanted shapes with: four sample rows to a pixel, crossings rounded to quarter pixels, sixteen steps
// of coverage. Following its arithmetic, order of operations included, keeps ties on the same side
// (float64(…) stops Go from fusing the multiply and add, which some processors would round differently).
// Later fills go over earlier ones.
func fillPath(dst []uint8, w, h int, on uint8, polygons ...[]point) {
	const scale = 4
	type edge struct {
		top, bottom, x, inc float64
		dir                 int
	}
	padX, padY := w/4, h/4
	var edges []edge
	for _, poly := range polygons {
		for i, a := range poly {
			b := poly[(i+1)%len(poly)]
			a = point{(a.x + float64(padX)) * scale, (a.y + float64(padY)) * scale}
			b = point{(b.x + float64(padX)) * scale, (b.y + float64(padY)) * scale}
			switch {
			case a.y < b.y:
				edges = append(edges, edge{a.y, b.y, a.x, (b.x - a.x) / (b.y - a.y), -1})
			case a.y > b.y:
				edges = append(edges, edge{b.y, a.y, b.x, (a.x - b.x) / (a.y - b.y), 1})
			}
		}
	}
	type crossing struct{ x, dir int }
	var cross []crossing
	hits := make([]int, w)
	for y := 0; y < h; y++ {
		clear(hits)
		for sub := 0; sub < scale; sub++ {
			mid := float64((y+padY)*scale+sub) + 0.5
			cross = cross[:0]
			for _, e := range edges {
				if e.top < mid && e.bottom >= mid {
					cross = append(cross, crossing{int(math.Round(e.x+float64(e.inc*(mid-e.top)))) - padX*scale, e.dir})
				}
			}
			sort.SliceStable(cross, func(i, j int) bool { return cross[i].x < cross[j].x })
			winding, start := 0, 0
			for _, c := range cross {
				if winding == 0 {
					start = c.x
				}
				winding += c.dir
				if winding != 0 {
					continue
				}
				for x := max(start, 0); x < min(c.x, w*scale); x++ {
					hits[x/scale]++
				}
			}
		}
		for x, n := range hits {
			if n == 0 {
				continue
			}
			a := on
			if n < scale*scale {
				a = uint8((n*256/(scale*scale) - 1) * int(on) / 255)
			}
			o := y*w + x
			dst[o] = uint8(int(a) + (int(dst[o])*(255-int(a))+127)/255)
		}
	}
}

// strokePath draws an open line through the points, square at both ends.
func strokePath(dst []uint8, w, h int, width float64, pts ...point) {
	var left, right []point
	for i, p := range pts {
		// The offset direction at a point is that of the bisector, lengthened so both sides keep their width.
		var nx, ny float64
		if i > 0 {
			ax, ay := unitNormal(pts[i-1], p)
			nx, ny = nx+ax, ny+ay
		}
		if i < len(pts)-1 {
			ax, ay := unitNormal(p, pts[i+1])
			nx, ny = nx+ax, ny+ay
		}
		if l := nx*nx + ny*ny; i > 0 && i < len(pts)-1 && l > 0 {
			nx, ny = nx*2/l, ny*2/l
		}
		nx, ny = nx*width/2, ny*width/2
		left = append(left, point{p.x + nx, p.y + ny})
		right = append(right, point{p.x - nx, p.y - ny})
	}
	for i := len(right) - 1; i >= 0; i-- {
		left = append(left, right[i])
	}
	fillPath(dst, w, h, 255, left)
}

func unitNormal(a, b point) (x, y float64) {
	dx, dy := b.x-a.x, b.y-a.y
	l := math.Hypot(dx, dy)
	if l == 0 {
		return 0, 0
	}
	return -dy / l, dx / l
}

// curve appends the points of a cubic Bézier after its start.
func curve(out []point, a, b, c, d point) []point {
	const n = 12
	for i := 1; i <= n; i++ {
		t := float64(i) / n
		u := 1 - t
		p, q, r, s := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
		out = append(out, point{p*a.x + q*b.x + r*c.x + s*d.x, p*a.y + q*b.y + r*c.y + s*d.y})
	}
	return out
}
