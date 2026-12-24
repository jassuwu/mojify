// Package score puts numbers on how good a picture made of characters is, for an eye at a stated distance.
//
// Likeness is how much of the film is there: 100 can't be told from the film, 0 is no more like it than a
// blank screen in the picture's average colour. Letters on black can be below that. Flicker is how much the screen moves where, and in ways,
// the film doesn't: 0 is none, and 1 is as disturbing as the whole screen pulsing by one step of lightness
// (of a hundred) at the speed the eye notices best.
package score

import "math"

// Eye is somebody looking, at a distance in centimetres.
type Eye struct {
	Name     string
	Distance float64
}

// Near is someone at a laptop. Desk is someone looking at it from across the desk.
var (
	Near = Eye{"near", 55}
	Desk = Eye{"desk", 120}
)

// A point on a 14 inch MacBook Pro is 1/127 inch, and a 14 point font has cells 8.4 points wide.
const (
	pointCM     = 2.54 / 127
	CellPoints  = 8.4
	degreeAt1CM = 0.017455 // the width of one degree, for each centimetre of distance
)

// PixelsPerDegree is how fine a picture is for this eye when cellW of its pixels cover one terminal cell.
func (e Eye) PixelsPerDegree(cellW float64) float64 {
	return e.Distance * degreeAt1CM / pointCM * cellW / CellPoints
}

// Result is what one eye made of one screen.
type Result struct {
	Likeness float64
	Flicker  float64
	// Difference is the mean FLIP difference that Likeness is made from, 0 to 1. Blank is that of the
	// blank screen.
	Difference, Blank float64
}

// Meter compares screens with the film they show, frame by frame, for several eyes at once.
type Meter struct {
	w, h   int
	stride int
	frames int
	seen   int
	eyes   []*eyeState
	shop   shop
}

type eyeState struct {
	shrink  int // for both
	like    *likenessEye
	flick   *flickerEye
	film    history
	blank   float64
	screens []*screenState
}

type screenState struct {
	hist   history
	diff   float64
	extra  float64
	places int
}

// NewMeter compares pictures of w by h pixels, in which a terminal cell is cellW pixels wide, that change
// fps times a second.
func NewMeter(w, h int, cellW, fps float64, screens int, eyes ...Eye) *Meter {
	if fps <= 0 {
		fps = 24
	}
	// How alike two pictures are changes slowly. Five looks a second are enough; flicker needs them all.
	m := &Meter{w: w, h: h, stride: max(1, int(math.Round(fps/5)))}
	for _, e := range eyes {
		ppd := e.PixelsPerDegree(cellW)
		// Finer than fifty pixels to a degree is lost on an eye anyway.
		s := &eyeState{shrink: max(1, int(math.Round(ppd/50)))}
		ppd /= float64(s.shrink)
		s.like, s.flick = newLikenessEye(ppd), newFlickerEye(ppd, fps)
		for range screens {
			s.screens = append(s.screens, &screenState{})
		}
		m.eyes = append(m.eyes, s)
	}
	return m
}

// Look takes the film's next frame and what each screen shows at that moment, as packed RGB.
func (m *Meter) Look(film []uint8, screens ...[]uint8) {
	sights := make([][]Sight, len(screens)+1)
	together(len(sights), func(i int) {
		pix := film
		if i > 0 {
			pix = screens[i-1]
		}
		sights[i] = []Sight{m.See(m.frames, pix)}
	})
	m.Judge(sights[0], sights[1:]...)
}

// Sight is a picture as the eyes got it.
type Sight struct {
	views   []view // empty when this frame isn't looked at for likeness
	moments []moment
}

// See is the slow half of Look and may be called for many pictures at once: frame counts from 0.
func (m *Meter) See(frame int, pix []uint8) Sight {
	var s Sight
	s.moments = make([]moment, len(m.eyes))
	alike := m.alike(frame)
	if alike {
		s.views = make([]view, len(m.eyes))
	}
	for i, e := range m.eyes {
		rgb := m.shop.shrink(pix, m.w, m.h, e.shrink)
		s.moments[i] = e.flick.see(&m.shop, rgb)
		if alike {
			s.views[i] = e.like.see(&m.shop, rgb)
		}
		m.shop.back(rgb[:]...)
	}
	return s
}

func (m *Meter) alike(frame int) bool { return frame%m.stride == m.stride/2 }

// Judge takes the next frames, in order, as seen on the film and on every screen, and uses them up.
func (m *Meter) Judge(film []Sight, screens ...[]Sight) {
	for t := range film {
		if m.alike(m.frames + t) {
			m.seen++
		}
	}
	m.frames += len(film)
	moved := make([][]moment, len(m.eyes))
	together(len(m.eyes), func(i int) {
		e := m.eyes[i]
		for _, f := range film {
			moved[i] = append(moved[i], e.flick.respond(&m.shop, &e.film, f.moments[i]))
			if f.views != nil {
				b := blank(&m.shop, f.views[i])
				e.blank += differ(f.views[i], b, nil)
				m.shop.back(b.planes()...)
			}
		}
	})
	together(len(m.eyes)*len(screens), func(k int) {
		i, n := k%len(m.eyes), k/len(m.eyes)
		e := m.eyes[i]
		s := e.screens[n]
		for t, f := range film {
			got := screens[n][t]
			r := e.flick.respond(&m.shop, &s.hist, got.moments[i])
			x, places := e.flick.extra(moved[i][t], r, nil)
			m.shop.back(r[:]...)
			s.extra += x
			s.places += places
			if f.views != nil {
				s.diff += differ(f.views[i], got.views[i], nil)
				m.shop.back(got.views[i].planes()...)
			}
		}
	})
	for i := range m.eyes {
		for t, f := range film {
			m.shop.back(moved[i][t][:]...)
			if f.views != nil {
				m.shop.back(f.views[i].planes()...)
			}
		}
	}
}

// blank is a screen all in the picture's average colour.
func blank(s *shop, of view) view {
	w, h := of.edges.w, of.edges.h
	v := view{lab: s.three(w, h), edges: s.plane(w, h), dots: s.plane(w, h)}
	for c := range v.lab {
		var sum float64
		for _, x := range of.lab[c].v {
			sum += float64(x)
		}
		k := float32(sum / float64(w*h))
		for i := range v.lab[c].v {
			v.lab[c].v[i] = k
		}
	}
	clear(v.edges.v)
	clear(v.dots.v)
	return v
}

// Result is the verdict of eye number eye on screen number screen, over all frames so far.
func (m *Meter) Result(eye, screen int) Result {
	e, s := m.eyes[eye], m.eyes[eye].screens[screen]
	if m.seen == 0 {
		return Result{}
	}
	r := Result{Difference: s.diff / float64(m.seen), Blank: e.blank / float64(m.seen)}
	r.Likeness = 100
	if r.Blank > 0 {
		r.Likeness = 100 * (1 - r.Difference/r.Blank)
	}
	// The mean of |sin|³ is 0.4244, so a pulse of one step comes out as one.
	r.Flicker = math.Pow(s.extra/float64(max(1, s.places))/0.4244, 1/flickerPower)
	return r
}

// Map is where an eye finds a screen different from the film, 0 to 1 for every place it can tell apart.
func Map(film, screen []uint8, w, h int, cellW float64, eye Eye) (d []float32, dw, dh int) {
	e := NewMeter(w, h, cellW, 1, 1, eye).eyes[0]
	var s shop
	a, b := e.like.see(&s, s.shrink(film, w, h, e.shrink)), e.like.see(&s, s.shrink(screen, w, h, e.shrink))
	d = make([]float32, len(a.edges.v))
	differ(a, b, d)
	return d, a.edges.w, a.edges.h
}
