package player

import (
	"math"

	"github.com/jass/mojify/packages/core/internal/media"
	"github.com/jass/mojify/packages/core/internal/render"
)

// view is the part of the picture being looked at.
type view struct {
	zoom float64 // 1 shows all of it
	x, y float64 // the centre, as a share of the picture's width and height
}

const (
	zoomStep = 1.25
	panStep  = 0.12 // of what can be seen
	margin   = 0.25 // of what can be seen, on every side: two steps
)

// closest is the zoom at which every dot of the terminal shows one pixel of the film, two to a cell.
// There is nothing to see beyond that.
func closest(width, height, cols, rows int, cellAspect float64) float64 {
	film := float64(max(1, width)) / float64(max(1, height))
	fit := min(float64(max(1, cols)), float64(max(1, rows))*cellAspect*film)
	return max(1, float64(width)/(2*fit))
}

// layout fits a film into a window. The picture gets the largest grid that keeps its shape; zooming in
// first fills what was left empty, and then cuts away. cellAspect is a cell's height over its width.
func (v view) layout(width, height, cols, rows int, cellAspect, scale float64) (render.Grid, media.Area) {
	cols, rows = max(1, cols), max(1, rows)
	w, h := float64(cols), float64(rows)*cellAspect // the window, in cell widths
	film := float64(max(1, width)) / float64(max(1, height))
	fit := min(w, h*film) * max(1, v.zoom) // the picture's width
	seeW, seeH := min(w, fit), min(h, fit/film)
	a := media.Area{W: seeW / fit, H: seeH / (fit / film)}
	a.X = min(1-a.W, max(0, v.x-a.W/2))
	a.Y = min(1-a.H, max(0, v.y-a.H/2))
	grid := render.Grid{
		Cols: min(cols, max(1, int(math.Round(seeW*scale)))),
		Rows: min(rows, max(1, int(math.Round(seeH/cellAspect*scale)))),
	}
	return grid, a
}

// zoomed and panned return the view after a key. a is what is seen now, on a grid of cells.
func (v view) zoomed(by float64, a media.Area) view {
	v.x, v.y = a.X+a.W/2, a.Y+a.H/2
	v.zoom *= by
	return v.within(math.Inf(1))
}

// within keeps the zoom between all of the picture and the closest.
func (v view) within(closest float64) view {
	v.zoom = min(v.zoom, closest)
	if v.zoom < 1.01 {
		return view{1, 0.5, 0.5}
	}
	return v
}

// panned moves by whole cells, so that what stays in sight is drawn the same.
func (v view) panned(dx, dy float64, a media.Area, grid render.Grid) view {
	step := func(cells int) float64 { return max(1, math.Round(panStep*float64(cells))) / float64(max(1, cells)) }
	v.x = min(1-a.W/2, max(a.W/2, a.X+a.W/2+dx*step(grid.Cols)*a.W))
	v.y = min(1-a.H/2, max(a.H/2, a.Y+a.H/2+dy*step(grid.Rows)*a.H))
	return v
}

// cutout is what a decoder is asked for: what is seen and some more around it, and all of the picture
// in fewer rows. Together they have something to show for every place, wherever the view goes next.
type cutout struct {
	near          media.Area
	width, height int
	far           int
}

// around works out the cutout for an area that is seen in w by h samples. What is seen lies on whole
// samples of it, so that a copy is all it takes to get it out.
func around(a media.Area, w, h int) cutout {
	if whole(a) == (media.Area{W: 1, H: 1}) {
		return cutout{near: a, width: w, height: h}
	}
	extra := func(from, size float64, samples int) (before, after int) {
		one := size / float64(samples)
		most := int(margin * float64(samples))
		return min(most, int(from/one+1e-6)), min(most, int(max(0, 1-from-size)/one+1e-6))
	}
	left, right := extra(a.X, a.W, w)
	up, down := extra(a.Y, a.H, h)
	c := cutout{width: left + w + right, height: up + h + down}
	x, y := a.W/float64(w), a.H/float64(h)
	c.near = media.Area{X: a.X - float64(left)*x, Y: a.Y - float64(up)*y, W: float64(c.width) * x, H: float64(c.height) * y}
	c.far = max(1, c.height/3)
	return c
}

// sampleSize is what to have the picture decoded at for a painter that takes any size.
func sampleSize(p render.Painter, grid render.Grid, a media.Area, width, height int) (int, int) {
	w, h := p.SampleSize(grid)
	if w > 0 && h > 0 {
		return w, h
	}
	seen := max(1, a.W*float64(width))
	w = max(1, int(min(seen, 640)))
	return w, max(1, int(math.Round(float64(w)/seen*a.H*float64(height))))
}

// seen is the part of a decoded frame that a view shows, w by h samples of it. Mostly that only has to
// be copied out. Until the decoder has followed a zoom or a long way it is put together from what there
// is, from the coarse picture where there is nothing better.
func (r raw) seen(dst []byte, want media.Area, w, h int) render.RGBFrame {
	want, have := whole(want), whole(r.area)
	f := r.frame
	if want == have && f.Width == w && f.Height == h {
		return f
	}
	n := w * h * 3
	if cap(dst) < n {
		dst = make([]byte, n)
	}
	dst = dst[:n]
	x := (want.X - have.X) / have.W * float64(f.Width)
	y := (want.Y - have.Y) / have.H * float64(f.Height)
	left, top := int(math.Round(x)), int(math.Round(y))
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.02 }
	if near(x, float64(left)) && near(y, float64(top)) && left >= 0 && top >= 0 && left+w <= f.Width && top+h <= f.Height &&
		near(want.W/have.W*float64(f.Width), float64(w)) && near(want.H/have.H*float64(f.Height), float64(h)) {
		for row := 0; row < h; row++ {
			copy(dst[row*w*3:(row+1)*w*3], f.Data[((top+row)*f.Width+left)*3:])
		}
		return render.NewRGBFrame(w, h, dst)
	}
	sharp := blend(f, have, want, w, h)
	if r.far.Data != nil {
		coarse := blend(r.far, media.Area{W: 1, H: 1}, want, w, h)
		coarse.stretch(dst, r.far, &sharp)
	} else {
		clear(dst)
	}
	sharp.stretch(dst, f, nil)
	return render.NewRGBFrame(w, h, dst)
}

// mixing is two neighbouring samples, and how much of the second goes in, of 256. a is negative where
// the picture has nothing.
type mixing struct{ a, b, share int }

// blending says how to make every sample of one area out of a picture of another.
type blending struct{ columns, rows []mixing }

func blend(src render.RGBFrame, have, want media.Area, w, h int) blending {
	steps := func(n, size int, want0, wantSize, have0, haveSize float64) []mixing {
		out := make([]mixing, n)
		for i := range out {
			u := (want0 + (float64(i)+0.5)/float64(n)*wantSize - have0) / haveSize
			if out[i].a = -1; u < 0 || u >= 1 {
				continue
			}
			at := max(0, min(float64(size-1), u*float64(size)-0.5))
			a := int(at)
			out[i] = mixing{a, min(size-1, a+1), int((at - float64(a)) * 256)}
		}
		return out
	}
	return blending{steps(w, src.Width, want.X, want.W, have.X, have.W), steps(h, src.Height, want.Y, want.H, have.Y, have.H)}
}

// stretch draws src as far as it goes, except where a better one will be drawn after it.
func (b blending) stretch(dst []byte, src render.RGBFrame, better *blending) {
	w := len(b.columns)
	for y, row := range b.rows {
		if row.a < 0 {
			continue
		}
		covered := better != nil && better.rows[y].a >= 0
		upper, lower := src.Data[row.a*src.Width*3:][:src.Width*3], src.Data[row.b*src.Width*3:][:src.Width*3]
		out := dst[y*w*3 : (y+1)*w*3]
		for x, col := range b.columns {
			if col.a < 0 || covered && better.columns[x].a >= 0 {
				continue
			}
			p, q, r, s := upper[col.a*3:][:3], upper[col.b*3:][:3], lower[col.a*3:][:3], lower[col.b*3:][:3]
			to := out[x*3:][:3]
			for c := range to {
				top := int(p[c])<<8 + (int(q[c])-int(p[c]))*col.share
				bottom := int(r[c])<<8 + (int(s[c])-int(r[c]))*col.share
				to[c] = uint8((top<<8 + (bottom-top)*row.share + 1<<15) >> 16)
			}
		}
	}
}

func whole(a media.Area) media.Area {
	if a == (media.Area{}) {
		return media.Area{W: 1, H: 1}
	}
	return a
}
