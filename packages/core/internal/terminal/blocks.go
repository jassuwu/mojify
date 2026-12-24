package terminal

import "github.com/jass/mojify/packages/core/internal/render"

// SetBlock says that the frames to come are made of blocks of n by n cells that share two colours, as
// Enlarger makes them. They are then written block by block, which takes one change of colours for each
// instead of one in every row. 1 is a frame like any other.
func (e *Encoder) SetBlock(n int) { e.block = n }

// blocks writes the part of the screen that is covered by a frame of blocks at left, top.
func (e *Encoder) blocks(dst []byte, frame render.CharacterFrame) []byte {
	left, top := max(0, (e.cols-frame.Width)/2), max(0, (e.rows-frame.Height)/2)
	right, bottom := min(e.cols, left+frame.Width), min(e.rows, top+frame.Height)
	for y := top; y < bottom; y += e.block {
		for x := left; x < right; x += e.block {
			dst = e.square(dst, x, y, min(right, x+e.block), min(bottom, y+e.block))
		}
	}
	return dst
}

// square writes the block from x0, y0 up to x1, y1.
func (e *Encoder) square(dst []byte, x0, y0, x1, y1 int) []byte {
	differs := func(y int) bool {
		for x := x0; x < x1; x++ {
			if !e.same(e.want[y*e.cols+x], e.screen[y*e.cols+x]) {
				return true
			}
		}
		return false
	}
	set := false
	// Up one block and down the next: the cursor is there already.
	y, step := y0, 1
	if e.x == x0 && e.y == y1-1 {
		y, step = y1-1, -1
	}
	for ; y >= y0 && y < y1; y += step {
		if !differs(y) {
			continue
		}
		dst = e.hop(dst, x0, y)
		if !set {
			dst, set = e.both(dst, x0, y0, x1, y1), true
		}
		for x := x0; x < x1; {
			c, n := e.want[y*e.cols+x], 1
			for x+n < x1 && e.want[y*e.cols+x+n] == c {
				n++
			}
			dst = e.put(dst, c, n, cell{}, e.screen[y*e.cols+x:][:n])
			x += n
		}
	}
	return dst
}

// both sets the two colours of a block at once, so that its flat cells don't each bring one of them.
func (e *Encoder) both(dst []byte, x0, y0, x1, y1 int) []byte {
	for y := y0; y < y1; y++ {
		for _, c := range e.want[y*e.cols+x0 : y*e.cols+x1] {
			if c.ch == ' ' || c.ch&flags != 0 || c.fg == 0 || c.bg == 0 || e.bold {
				continue
			}
			fg, bg := e.near(c.fg, e.fg), e.near(c.bg, e.bg)
			if inv := inverse(c.ch & charMask); inv != 0 && e.canSwap(inv) {
				if ifg, ibg := e.near(c.bg, e.fg), e.near(c.fg, e.bg); e.styleLen(ifg, ibg, false) < e.styleLen(fg, bg, false) {
					fg, bg = ifg, ibg
				}
			}
			return e.style(dst, fg, bg, false)
		}
	}
	return dst
}

// hop is move for the short ways within a block: a line up or down and a few cells back.
func (e *Encoder) hop(dst []byte, x, y int) []byte {
	back := e.x - x
	if e.y >= 0 && back >= 0 && back <= 5 && e.x < e.cols && (y == e.y+1 || y == e.y-1) {
		if y > e.y {
			dst = append(dst, '\n')
		} else {
			dst = append(dst, "\x1b[A"...)
		}
		for ; back > 0; back-- {
			dst = append(dst, '\b')
		}
		e.x, e.y = x, y
		return dst
	}
	return e.move(dst, x, y, nil)
}
