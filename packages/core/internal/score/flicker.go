package score

import "math"

// flickerEye measures change over time that the film doesn't have. What counts is what the eye's fast
// ("transient") channel makes of the screen: it answers to change and not to a steady picture, best around
// eight times a second, and sees coarse patches rather than fine detail.
type flickerEye struct {
	shrink int
	blur   kernel
	taps   []float32 // newest frame first
	weight [3]float32
}

const (
	// chromaWeight: colour alone flickers far less visibly than lightness.
	chromaWeight = 0.35
	// maskAt is the film's own movement, in the same units as the result, that halves what is seen on top.
	maskAt = 3.0
	// flickerPower pools so that a few cells popping count for more than an even shimmer of the same energy.
	flickerPower = 3.0
)

// newFlickerEye is given pictures already shrunk by a factor and may shrink them further.
func newFlickerEye(ppd, fps float64) *flickerEye {
	// At eight changes a second the eye's sharpness is down to half at about four cycles to a degree
	// (Kelly 1979): a bell of exp(-0.043 f²).
	sigma := math.Sqrt(0.043/(2*math.Pi*math.Pi)) * ppd
	e := &flickerEye{shrink: max(1, int(sigma)), weight: [3]float32{1, chromaWeight, chromaWeight}}
	e.blur = gaussian(sigma / float64(e.shrink))
	e.taps = transient(fps)
	return e
}

// transient is the fast channel's memory of a light that is on for one frame, cut into frames: Watson's
// 1986 model, the difference of two gamma functions, with no answer at all to a steady light. It is scaled
// so that the flicker seen best comes through at its own size.
func transient(fps float64) []float32 {
	const tau, kappa, step = 0.00494, 1.33, 0.0001
	gamma := func(t, tau float64, n int) float64 {
		v := math.Exp(-t/tau) / tau
		for i := 1; i < n; i++ {
			v *= t / tau / float64(i)
		}
		return v
	}
	h := func(t float64) float64 { return gamma(t, tau, 9) - gamma(t, tau*kappa, 10) }
	// The strongest response to any sine wave.
	peak := 0.0
	for f := 2.0; f < 20; f += 0.25 {
		var re, im float64
		for t := step / 2; t < 0.3; t += step {
			v := h(t) * step
			re += v * math.Cos(2*math.Pi*f*t)
			im += v * math.Sin(2*math.Pi*f*t)
		}
		peak = max(peak, math.Hypot(re, im))
	}
	n := max(3, int(math.Ceil(0.2*fps)))
	taps, sum := make([]float64, n), 0.0
	for i := range taps {
		for t := float64(i)/fps + step/2; t < float64(i+1)/fps; t += step {
			taps[i] += h(t) * step / peak
		}
		sum += taps[i]
	}
	out := make([]float32, n)
	for i := range out {
		out[i] = float32(taps[i] - sum/float64(n))
	}
	return out
}

// moment is one frame as the fast channel gets it: blurred, in lightness and colour steps.
type moment [3]plane

func (e *flickerEye) see(s *shop, rgb [3]plane) moment {
	m := moment(s.again(rgb, e.shrink))
	for c := range m {
		s.filter(m[c], m[c], e.blur, e.blur)
	}
	n := len(m[0].v)
	r, g, b := m[0].v[:n], m[1].v[:n], m[2].v[:n]
	for i := range r {
		r[i], g[i], b[i] = lab(r[i], g[i], b[i])
	}
	return m
}

// history keeps the last few moments of one picture. Before the first frame, the first frame stood there.
type history struct {
	past []moment
	at   int
}

// respond is what the fast channel answers at this moment.
func (e *flickerEye) respond(s *shop, h *history, m moment) moment {
	if h.past == nil {
		h.past = make([]moment, len(e.taps))
		for i := range h.past {
			h.past[i] = s.copy(m)
		}
	}
	h.at = (h.at + 1) % len(h.past)
	s.back(h.past[h.at][:]...)
	h.past[h.at] = m
	resp := moment(s.three(m[0].w, m[0].h))
	for c := range resp {
		dst := resp[c].v
		clear(dst)
		for i, tap := range e.taps {
			src := h.past[(h.at-i+len(h.past))%len(h.past)][c].v[:len(dst)]
			tap *= e.weight[c]
			for x := range dst {
				dst[x] += tap * src[x]
			}
		}
	}
	return resp
}

func (s *shop) copy(m moment) moment {
	out := moment(s.three(m[0].w, m[0].h))
	for c := range m {
		copy(out[c].v, m[c].v)
	}
	return out
}

// extra adds up what the screen does beyond the film, raised to flickerPower. A screen that does part of
// what the film does, or nothing, adds none: holding still is never flicker. dst receives it by place.
func (e *flickerEye) extra(film, screen moment, dst []float32) (sum float64, n int) {
	n = len(film[0].v)
	f0, f1, f2 := film[0].v[:n], film[1].v[:n], film[2].v[:n]
	s0, s1, s2 := screen[0].v[:n], screen[1].v[:n], screen[2].v[:n]
	for i := range f0 {
		ff := f0[i]*f0[i] + f1[i]*f1[i] + f2[i]*f2[i]
		share := float32(0) // how much of the film's own change this looks like
		if ff > 0 {
			share = clamp01((f0[i]*s0[i] + f1[i]*s1[i] + f2[i]*s2[i]) / ff)
		}
		x, y, z := s0[i]-share*f0[i], s1[i]-share*f1[i], s2[i]-share*f2[i]
		v := sqrt(x*x+y*y+z*z) / (1 + sqrt(ff)/maskAt)
		if dst != nil {
			dst[i] = v
		}
		sum += float64(v * v * v)
	}
	return sum, n
}
