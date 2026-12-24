package score

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// plane is one channel of a picture.
type plane struct {
	w, h int
	v    []float32
}

func newPlane(w, h int) plane { return plane{w, h, make([]float32, w*h)} }

// shop lends out planes and takes them back, because a score goes through gigabytes of them. What is in a
// plane when it is lent is whatever was left there.
type shop struct {
	mu   sync.Mutex
	free map[int][]plane
}

func (s *shop) plane(w, h int) plane {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.free[w*h]; len(l) > 0 {
		p := l[len(l)-1]
		s.free[w*h] = l[:len(l)-1]
		return plane{w, h, p.v}
	}
	return newPlane(w, h)
}

func (s *shop) three(w, h int) [3]plane { return [3]plane{s.plane(w, h), s.plane(w, h), s.plane(w, h)} }

func (s *shop) back(planes ...plane) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.free == nil {
		s.free = map[int][]plane{}
	}
	for _, p := range planes {
		if p.v != nil {
			s.free[len(p.v)] = append(s.free[len(p.v)], p)
		}
	}
}

// together runs f for 0 to n-1, a few at a time. Jobs are whole pictures: splitting them finer means waiting
// for the slowest part again and again, which on a busy machine is most of the time.
func together(n int, f func(i int)) {
	workers := min(4, runtime.GOMAXPROCS(0), n)
	if workers <= 1 {
		for i := range n {
			f(i)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				f(i)
			}
		}()
	}
	wg.Wait()
}

// kernel is an odd-length filter, centre in the middle.
type kernel []float32

// gaussian samples a normalized bell curve, sigma in pixels.
func gaussian(sigma float64) kernel {
	r := max(1, int(math.Ceil(3*sigma)))
	k, sum := make([]float64, 2*r+1), 0.0
	for i := range k {
		x := float64(i - r)
		k[i] = math.Exp(-x * x / (2 * sigma * sigma))
		sum += k[i]
	}
	out := make(kernel, len(k))
	for i := range k {
		out[i] = float32(k[i] / sum)
	}
	return out
}

// filter runs src through kx along rows and ky along columns, repeating the picture's edge.
func (s *shop) filter(dst, src plane, kx, ky kernel) {
	tmp := s.plane(src.w, src.h)
	alongRows(tmp, src, kx)
	alongColumns(dst, tmp, ky)
	s.back(tmp)
}

func alongRows(dst, src plane, k kernel) {
	w, r := src.w, len(k)/2
	pad := make([]float32, w+2*r)
	lines := make([][]float32, len(k))
	for i := range lines {
		lines[i] = pad[i : i+w]
	}
	for y := range src.h {
		row := src.v[y*w : (y+1)*w]
		for i := range r {
			pad[i], pad[w+r+i] = row[0], row[w-1]
		}
		copy(pad[r:], row)
		gather(dst.v[y*w:(y+1)*w], k, lines)
	}
}

// alongColumns must not be given the same plane twice.
func alongColumns(dst, src plane, k kernel) {
	w, h, r := src.w, src.h, len(k)/2
	lines := make([][]float32, len(k))
	for y := range h {
		for i := range lines {
			from := min(max(y+i-r, 0), h-1)
			lines[i] = src.v[from*w : (from+1)*w]
		}
		gather(dst.v[y*w:(y+1)*w], k, lines)
	}
}

// gather sums the lines, each times its place in the kernel. Kernels here mirror about their middle, some
// with the sign turned, so lines are taken in pairs, and two pairs at a time: this loop is most of the cost
// of a score.
func gather(out []float32, k kernel, lines [][]float32) {
	last := len(k) - 1
	r := last / 2
	mid, km := lines[r][:len(out)], k[r]
	for x := range out {
		out[x] = km * mid[x]
	}
	turned := k[last] != k[0]
	i := 0
	for ; i+1 < r; i += 2 {
		a, b, k1 := lines[i][:len(out)], lines[last-i][:len(out)], k[i]
		c, d, k2 := lines[i+1][:len(out)], lines[last-i-1][:len(out)], k[i+1]
		if turned {
			for x := range out {
				out[x] += k1*(a[x]-b[x]) + k2*(c[x]-d[x])
			}
		} else {
			for x := range out {
				out[x] += k1*(a[x]+b[x]) + k2*(c[x]+d[x])
			}
		}
	}
	if i < r {
		a, b, k1 := lines[i][:len(out)], lines[last-i][:len(out)], k[i]
		if turned {
			for x := range out {
				out[x] += k1 * (a[x] - b[x])
			}
		} else {
			for x := range out {
				out[x] += k1 * (a[x] + b[x])
			}
		}
	}
}

// linear is sRGB decoded to light.
var linear = func() (t [256]float32) {
	for i := range t {
		v := float64(i) / 255
		if v <= 0.04045 {
			v /= 12.92
		} else {
			v = math.Pow((v+0.055)/1.055, 2.4)
		}
		t[i] = float32(v)
	}
	return t
}()

// shrink turns packed 8-bit RGB into three planes of light, averaging blocks of n by n pixels as an eye
// far enough away does.
func (s *shop) shrink(pix []uint8, w, h, n int) [3]plane {
	sw, sh := max(1, w/n), max(1, h/n)
	out := s.three(sw, sh)
	scale := 1 / float32(n*n)
	for y := range sh {
		for x := range sw {
			var r, g, b float32
			for dy := range n {
				o := (min(y*n+dy, h-1)*w + x*n) * 3
				for range n {
					p := pix[o : o+3 : o+3]
					r += linear[p[0]]
					g += linear[p[1]]
					b += linear[p[2]]
					o += 3
				}
			}
			i := y*sw + x
			out[0].v[i], out[1].v[i], out[2].v[i] = r*scale, g*scale, b*scale
		}
	}
	return out
}

// again shrinks a shrunken picture further.
func (s *shop) again(in [3]plane, n int) [3]plane {
	w, h := in[0].w, in[0].h
	if n == 1 {
		return s.copy(in)
	}
	sw, sh := max(1, w/n), max(1, h/n)
	out := s.three(sw, sh)
	scale := 1 / float32(n*n)
	for c := range out {
		for y := range sh {
			row := out[c].v[y*sw : (y+1)*sw]
			clear(row)
			for dy := range n {
				src := in[c].v[min(y*n+dy, h-1)*w:][:w]
				if n == 2 && w > 1 { // the usual case, and most of the time spent here
					for x := range row {
						row[x] += src[2*x] + src[2*x+1]
					}
					continue
				}
				for x := range row {
					for _, v := range src[x*n : min(x*n+n, w)] {
						row[x] += v
					}
				}
			}
			for x := range row {
				row[x] *= scale
			}
		}
	}
	return out
}

// Linear RGB to XYZ divided by the white point, and back.
const (
	xr, xg, xb = 0.41239080 / 0.95045593, 0.35758434 / 0.95045593, 0.18048079 / 0.95045593
	yr, yg, yb = 0.21263901, 0.71516868, 0.07219232
	zr, zg, zb = 0.01933082 / 1.08905775, 0.11919478 / 1.08905775, 0.95053215 / 1.08905775
)

// cubeRoot is the lightness curve of CIELAB, from a table: it is asked for millions of times a frame.
var cubeTable = func() (t [4097]float32) {
	for i := range t {
		v := float64(i) / 4096
		v *= v // finer steps near black
		if v > 216.0/24389 {
			t[i] = float32(math.Cbrt(v))
		} else {
			t[i] = float32((24389.0/27*v + 16) / 116)
		}
	}
	return t
}()

func cubeRoot(v float32) float32 {
	if v <= 0 {
		return cubeTable[0]
	}
	if v >= 1 {
		return cubeTable[4096]
	}
	p := float32(math.Sqrt(float64(v))) * 4096
	i := int(p)
	return cubeTable[i] + (cubeTable[i+1]-cubeTable[i])*(p-float32(i))
}

func lab(r, g, b float32) (l, a, bb float32) {
	x, y, z := cubeRoot(xr*r+xg*g+xb*b), cubeRoot(yr*r+yg*g+yb*b), cubeRoot(zr*r+zg*g+zb*b)
	return 116*y - 16, 500 * (x - y), 200 * (y - z)
}
