package glyph

import "math"

// LineWidth is how thick a cell h pixels high draws its light box lines. Terminals take it from the
// font (Ghostty rounds the underline's thickness up); this is what common fonts come to.
func LineWidth(h int) int { return max(1, int(math.Ceil(float64(h)*0.0378))) }

// How a box drawing character leaves the cell at each side: up, right, down, left.
// '.' nothing, 'l' light, 'h' heavy, 'd' double. In code point order from U+2500; "" is drawn elsewhere.
var boxArms = [128]string{
	0x00: ".l.l", 0x01: ".h.h", 0x02: "l.l.", 0x03: "h.h.",
	0x0C: ".ll.", 0x0D: ".hl.", 0x0E: ".lh.", 0x0F: ".hh.",
	0x10: "..ll", 0x11: "..lh", 0x12: "..hl", 0x13: "..hh",
	0x14: "ll..", 0x15: "lh..", 0x16: "hl..", 0x17: "hh..",
	0x18: "l..l", 0x19: "l..h", 0x1A: "h..l", 0x1B: "h..h",
	0x1C: "lll.", 0x1D: "lhl.", 0x1E: "hll.", 0x1F: "llh.",
	0x20: "hlh.", 0x21: "hhl.", 0x22: "lhh.", 0x23: "hhh.",
	0x24: "l.ll", 0x25: "l.lh", 0x26: "h.ll", 0x27: "l.hl",
	0x28: "h.hl", 0x29: "h.lh", 0x2A: "l.hh", 0x2B: "h.hh",
	0x2C: ".lll", 0x2D: ".llh", 0x2E: ".hll", 0x2F: ".hlh",
	0x30: ".lhl", 0x31: ".lhh", 0x32: ".hhl", 0x33: ".hhh",
	0x34: "ll.l", 0x35: "ll.h", 0x36: "lh.l", 0x37: "lh.h",
	0x38: "hl.l", 0x39: "hl.h", 0x3A: "hh.l", 0x3B: "hh.h",
	0x3C: "llll", 0x3D: "lllh", 0x3E: "lhll", 0x3F: "lhlh",
	0x40: "hlll", 0x41: "llhl", 0x42: "hlhl", 0x43: "hllh",
	0x44: "hhll", 0x45: "llhh", 0x46: "lhhl", 0x47: "hhlh",
	0x48: "lhhh", 0x49: "hlhh", 0x4A: "hhhl", 0x4B: "hhhh",
	0x50: ".d.d", 0x51: "d.d.", 0x52: ".dl.", 0x53: ".ld.",
	0x54: ".dd.", 0x55: "..ld", 0x56: "..dl", 0x57: "..dd",
	0x58: "ld..", 0x59: "dl..", 0x5A: "dd..", 0x5B: "l..d",
	0x5C: "d..l", 0x5D: "d..d", 0x5E: "ldl.", 0x5F: "dld.",
	0x60: "ddd.", 0x61: "l.ld", 0x62: "d.dl", 0x63: "d.dd",
	0x64: ".dld", 0x65: ".ldl", 0x66: ".ddd", 0x67: "ld.d",
	0x68: "dl.l", 0x69: "dd.d", 0x6A: "ldld", 0x6B: "dldl",
	0x6C: "dddd",
	0x74: "...l", 0x75: "l...", 0x76: ".l..", 0x77: "..l.",
	0x78: "...h", 0x79: "h...", 0x7A: ".h..", 0x7B: "..h.",
	0x7C: ".h.l", 0x7D: "l.h.", 0x7E: ".l.h", 0x7F: "h.l.",
}

func drawBox(dst []uint8, r rune, w, h, t int) {
	i := int(r - 0x2500)
	if arms := boxArms[i]; arms != "" {
		drawArms(dst, arms, w, h, t)
		return
	}
	light, heavy := t, 2*t
	gap := max(4, light)
	switch r {
	case '┄':
		dashes(dst, w, h, light, 3, light, gap, false)
	case '┅':
		dashes(dst, w, h, light, 3, heavy, gap, false)
	case '┆':
		dashes(dst, w, h, light, 3, light, gap, true)
	case '┇':
		dashes(dst, w, h, light, 3, heavy, gap, true)
	case '┈':
		dashes(dst, w, h, light, 4, light, gap, false)
	case '┉':
		dashes(dst, w, h, light, 4, heavy, gap, false)
	case '┊':
		dashes(dst, w, h, light, 4, light, gap, true)
	case '┋':
		dashes(dst, w, h, light, 4, heavy, gap, true)
	case '╌':
		dashes(dst, w, h, light, 2, light, light, false)
	case '╍':
		dashes(dst, w, h, light, 2, heavy, heavy, false)
	case '╎':
		dashes(dst, w, h, light, 2, light, heavy, true)
	case '╏':
		dashes(dst, w, h, light, 2, heavy, heavy, true)
	case '╭':
		arc(dst, w, h, t, 1, 1)
	case '╮':
		arc(dst, w, h, t, -1, 1)
	case '╯':
		arc(dst, w, h, t, -1, -1)
	case '╰':
		arc(dst, w, h, t, 1, -1)
	case '╱':
		diagonal(dst, w, h, t, true)
	case '╲':
		diagonal(dst, w, h, t, false)
	case '╳':
		diagonal(dst, w, h, t, true)
		diagonal(dst, w, h, t, false)
	}
}

// drawArms joins four half lines in the middle of the cell. Where an arm ends depends on what it
// meets, so that corners are square and double lines stay open.
func drawArms(dst []uint8, arms string, w, h, t int) {
	up, right, down, left := arms[0], arms[1], arms[2], arms[3]
	sub := func(a, b int) int { return max(0, a-b) }
	type axis struct{ l0, l1, h0, h1, d0, d1 int } // light, heavy and double line, near and far side
	lines := func(size int) axis {
		l0, h0 := sub(size, t)/2, sub(size, 2*t)/2
		return axis{l0, l0 + t, h0, h0 + 2*t, sub(l0, t), l0 + 2*t}
	}
	v, hz := lines(w), lines(h)
	// end is where an arm coming from the near side stops (far=true) or one from the far side starts.
	end := func(a axis, one, two, this, opposite byte, far bool) int {
		pick := func(near, away int) int {
			if far {
				return away
			}
			return near
		}
		switch {
		case one == 'h' || two == 'h':
			return pick(a.h0, a.h1)
		case one != two || this == opposite:
			if one == 'd' || two == 'd' {
				return pick(a.d0, a.d1)
			}
			return pick(a.l0, a.l1)
		case one == '.' && two == '.':
			return pick(a.l0, a.l1)
		}
		return pick(a.l1, a.l0)
	}
	upEnd := end(hz, left, right, up, down, true)
	downStart := end(hz, left, right, down, up, false)
	leftEnd := end(v, up, down, left, right, true)
	rightStart := end(v, up, down, right, left, false)
	or := func(cond bool, a, b int) int {
		if cond {
			return a
		}
		return b
	}
	switch up {
	case 'l':
		box(dst, w, h, v.l0, 0, v.l1, upEnd)
	case 'h':
		box(dst, w, h, v.h0, 0, v.h1, upEnd)
	case 'd':
		box(dst, w, h, v.d0, 0, v.l0, or(left == 'd', hz.l0, upEnd))
		box(dst, w, h, v.l1, 0, v.d1, or(right == 'd', hz.l0, upEnd))
	}
	switch right {
	case 'l':
		box(dst, w, h, rightStart, hz.l0, w, hz.l1)
	case 'h':
		box(dst, w, h, rightStart, hz.h0, w, hz.h1)
	case 'd':
		box(dst, w, h, or(up == 'd', v.l1, rightStart), hz.d0, w, hz.l0)
		box(dst, w, h, or(down == 'd', v.l1, rightStart), hz.l1, w, hz.d1)
	}
	switch down {
	case 'l':
		box(dst, w, h, v.l0, downStart, v.l1, h)
	case 'h':
		box(dst, w, h, v.h0, downStart, v.h1, h)
	case 'd':
		box(dst, w, h, v.d0, or(left == 'd', hz.l1, downStart), v.l0, h)
		box(dst, w, h, v.l1, or(right == 'd', hz.l1, downStart), v.d1, h)
	}
	switch left {
	case 'l':
		box(dst, w, h, 0, hz.l0, leftEnd, hz.l1)
	case 'h':
		box(dst, w, h, 0, hz.h0, leftEnd, hz.h1)
	case 'd':
		box(dst, w, h, 0, hz.d0, or(up == 'd', v.l0, leftEnd), hz.l0)
		box(dst, w, h, 0, hz.l1, or(down == 'd', v.l0, leftEnd), hz.d1)
	}
}

func dashes(dst []uint8, w, h, light, count, thick, gap int, vertical bool) {
	size, across := w, h
	if vertical {
		size, across = h, w
	}
	at := max(0, across-thick) / 2
	put := func(a, b, at, thick int) {
		if vertical {
			box(dst, w, h, at, a, at+thick, b)
		} else {
			box(dst, w, h, a, at, b, at+thick)
		}
	}
	if size < 2*count { // no room for gaps
		put(0, size, max(0, across-light)/2, light)
		return
	}
	gap = min(gap, size/(2*count))
	total := size - count*gap
	dash, extra := total/count, total%count
	pos := 0
	if !vertical {
		pos = gap / 2
	}
	for range count {
		end := pos + dash
		if extra > 0 {
			extra--
			end++
		}
		put(pos, end, at, thick)
		pos = end + gap
	}
}

// arc is a rounded corner: from the middle of the side dy points at to the middle of the side dx points at.
func arc(dst []uint8, w, h, t int, dx, dy float64) {
	fw, fh := float64(w), float64(h)
	cx, cy := float64(max(0, w-t)/2)+float64(t)/2, float64(max(0, h-t)/2)+float64(t)/2
	r := min(fw, fh) / 2
	const s = 0.25
	start, end := point{cx, 0}, point{0, cy}
	if dy > 0 {
		start.y = fh
	}
	if dx > 0 {
		end.x = fw
	}
	pts := []point{start, {cx, cy + dy*r}}
	pts = curve(pts, pts[1], point{cx, cy + dy*s*r}, point{cx + dx*s*r, cy}, point{cx + dx*r, cy})
	// In a cell of odd width the curve already ends on or past the cell's side.
	if last := pts[len(pts)-1]; (end.x-last.x)*dx > 0 {
		pts = append(pts, end)
	}
	if (pts[1].y-pts[0].y)*dy >= 0 {
		pts = pts[1:]
	}
	strokePath(dst, w, h, float64(t), pts...)
}

func diagonal(dst []uint8, w, h, t int, rising bool) {
	fw, fh := float64(w), float64(h)
	// Overshoot the corners a little so lines join up across cells.
	sx, sy := 0.5*min(1, fw/fh), 0.5*min(1, fh/fw)
	a, b := point{-sx, -sy}, point{fw + sx, fh + sy}
	if rising {
		a, b = point{fw + sx, -sy}, point{-sx, fh + sy}
	}
	strokePath(dst, w, h, float64(t), a, b)
}
