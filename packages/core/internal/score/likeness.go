package score

import "math"

// likenessEye measures how different two pictures look when one replaces the other in place, for an eye
// that sees ppd pixels to a degree. It is NVIDIA's FLIP (Andersson et al. 2020, "FLIP: A Difference
// Evaluator for Alternating Images"): blur both pictures as the eye would, compare colours in a space
// made for large differences, then raise the result where edges or dots appeared, vanished or softened.
// That last part is the structure term: a smudge with the right average colour still scores badly.
//
// One thing differs from FLIP: edges are looked for in lightness and not in light, because half of film
// is dark, and an edge in the dark is as much of an edge.
type likenessEye struct {
	shrink int
	achro  kernel // blur of light and dark, and of red against green
	redGrn kernel //
	blue   kernel // blue against yellow is seen more coarsely
	bell   kernel // for edges and dots
	first  kernel
	second kernel
}

func newLikenessEye(ppd float64) *likenessEye {
	e := &likenessEye{shrink: max(1, int(math.Round(ppd/50)))}
	ppd /= float64(e.shrink)
	bell := func(b float64) kernel { return gaussian(math.Sqrt(b/(2*math.Pi*math.Pi)) * ppd) }
	e.achro, e.redGrn = bell(0.0047), bell(0.0053)
	// FLIP adds up two bells here, of 0.04 and 0.025. One of the same spread is not told apart, and cheaper.
	e.blue = bell(0.0364)

	sigma := 0.5 * 0.082 * ppd
	r := int(math.Ceil(3 * sigma))
	first, second := make([]float64, 2*r+1), make([]float64, 2*r+1)
	bellW := make([]float64, 2*r+1)
	var sumBell, pos1, pos2, neg2 float64
	for i := range first {
		x := float64(i - r)
		g := math.Exp(-x * x / (2 * sigma * sigma))
		bellW[i], first[i], second[i] = g, -x*g, (x*x/(sigma*sigma)-1)*g
		sumBell += g
		pos1 += max(0, first[i])
		pos2 += max(0, second[i])
		neg2 += max(0, -second[i])
	}
	e.bell, e.first, e.second = make(kernel, 2*r+1), make(kernel, 2*r+1), make(kernel, 2*r+1)
	for i := range first {
		e.bell[i], e.first[i] = float32(bellW[i]/sumBell), float32(first[i]/pos1)
		if second[i] > 0 {
			e.second[i] = float32(second[i] / pos2)
		} else {
			e.second[i] = float32(second[i] / neg2)
		}
	}
	return e
}

// view is a picture as that eye sees it: colours, and how much of an edge or a dot is at each place.
type view struct {
	lab         [3]plane
	edges, dots plane
}

func (e *likenessEye) see(s *shop, rgb [3]plane) view {
	w, h := rgb[0].w, rgb[0].h
	opp, grey := s.three(w, h), s.plane(w, h)
	r, g, b := rgb[0].v, rgb[1].v[:w*h], rgb[2].v[:w*h]
	o0, o1, o2, gr := opp[0].v[:w*h], opp[1].v[:w*h], opp[2].v[:w*h], grey.v[:w*h]
	for i := range r {
		r, g, b := r[i], g[i], b[i]
		x, y, z := xr*r+xg*g+xb*b, yr*r+yg*g+yb*b, zr*r+zg*g+zb*b
		o0[i], o1[i], o2[i] = y, x-y, y-z
		gr[i] = (116*cubeRoot(y) - 16) / 100
	}
	v := view{lab: s.three(w, h), edges: s.plane(w, h), dots: s.plane(w, h)}
	for c, k := range [3]kernel{e.achro, e.redGrn, e.blue} {
		s.filter(opp[c], opp[c], k, k)
	}
	l, a, bb := v.lab[0].v[:w*h], v.lab[1].v[:w*h], v.lab[2].v[:w*h]
	for i := range l {
		y := o0[i]
		x, z := y+o1[i], y-o2[i]
		// Blurring colour and light differently can leave what a screen can show. Clamp there.
		x, z = x*0.95045593, z*1.08905775
		r := clamp01(3.24096994*x - 1.53738318*y - 0.49861076*z)
		g := clamp01(-0.96924364*x + 1.8759675*y + 0.04155506*z)
		b := clamp01(0.05563008*x - 0.20397696*y + 1.05697151*z)
		// Hunt: colours look duller in the dark.
		li, ai, bi := lab(r, g, b)
		l[i], a[i], bb[i] = li, 0.01*li*ai, 0.01*li*bi
	}
	// Across and down, for edges and for dots: seven passes, because the softening is shared.
	soft, tx, ty := s.plane(w, h), opp[0], opp[1]
	alongRows(soft, grey, e.bell)
	alongRows(opp[2], grey, e.first)
	alongColumns(tx, opp[2], e.bell)
	alongColumns(ty, soft, e.first)
	length(v.edges, tx, ty)
	alongRows(opp[2], grey, e.second)
	alongColumns(tx, opp[2], e.bell)
	alongColumns(ty, soft, e.second)
	length(v.dots, tx, ty)
	s.back(opp[0], opp[1], opp[2], grey, soft)
	return v
}

func (v view) planes() []plane { return []plane{v.lab[0], v.lab[1], v.lab[2], v.edges, v.dots} }

func length(dst, x, y plane) {
	for i := range dst.v {
		dst.v[i] = sqrt(x.v[i]*x.v[i] + y.v[i]*y.v[i])
	}
}

func abs(v float32) float32  { return max(v, -v) }
func sqrt(v float32) float32 { return float32(math.Sqrt(float64(v))) }

func clamp01(v float32) float32 { return min(1, max(0, v)) }

// farthest is the largest colour difference there is, green against blue, after the curve below.
var farthest = func() float32 {
	gl, ga, gb := lab(0, 1, 0)
	bl, ba, bb := lab(0, 0, 1)
	da, db := 0.01*float64(gl*ga-bl*ba), 0.01*float64(gl*gb-bl*bb)
	return float32(math.Pow(math.Abs(float64(gl-bl))+math.Hypot(da, db), 0.7))
}()

// knee is where a difference counts as large. Beyond it, larger hardly matters.
var knee = 0.4 * farthest

// differ is the mean difference, 0 for the same picture and 1 for the most different there is. dst, when it
// is the size of the views, receives the difference at each place.
func differ(a, b view, dst []float32) float64 {
	n := len(a.edges.v)
	al, aa, ab, ae, ad := a.lab[0].v[:n], a.lab[1].v[:n], a.lab[2].v[:n], a.edges.v[:n], a.dots.v[:n]
	bl, ba, bb, be, bd := b.lab[0].v[:n], b.lab[1].v[:n], b.lab[2].v[:n], b.edges.v[:n], b.dots.v[:n]
	var total float64
	for i := range al {
		da, db := aa[i]-ba[i], ab[i]-bb[i]
		colour := power(abs(al[i]-bl[i])+sqrt(da*da+db*db), 0.7)
		if colour < knee {
			colour *= 0.95 / knee
		} else {
			colour = 0.95 + (colour-knee)/(farthest-knee)*0.05
		}
		feature := max(abs(ae[i]-be[i]), abs(ad[i]-bd[i]))
		d := power(colour, 1-sqrt(min(1, feature/math.Sqrt2)))
		if dst != nil {
			dst[i] = d
		}
		total += float64(d)
	}
	return total / float64(n)
}
