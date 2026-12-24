package score

import (
	"math"
	"math/rand"
	"testing"
)

const (
	testW, testH = 240, 136
	testCell     = 8
)

// film is a made-up scene: soft shapes, hard edges, fine texture and a disc that crosses it.
func film(t int, speed float64) []uint8 {
	pix := make([]uint8, testW*testH*3)
	cx := 40 + speed*float64(t)
	for y := range testH {
		for x := range testW {
			fx, fy := float64(x), float64(y)
			v := 90 + 50*math.Sin(fx/31)*math.Cos(fy/23)
			r, g, b := v+20, v, v-10
			if x > 150 && y > 40 && y < 100 {
				r, g, b = 200, 180, 150
				if (x/6+y/6)%2 == 0 {
					r, g, b = 60, 50, 80
				}
			}
			if math.Hypot(fx-cx, fy-70) < 25 {
				r, g, b = 220, 90+fy/2, 60
			}
			o := (y*testW + x) * 3
			pix[o], pix[o+1], pix[o+2] = clamp8(r), clamp8(g), clamp8(b)
		}
	}
	return pix
}

func clamp8(v float64) uint8 { return uint8(min(255, max(0, math.Round(v)))) }

func change(pix []uint8, f func(x, y, c int, v float64) float64) []uint8 {
	out := make([]uint8, len(pix))
	for i, v := range pix {
		out[i] = clamp8(f(i/3%testW, i/3/testW, i%3, float64(v)))
	}
	return out
}

func soften(pix []uint8, sigma float64) []uint8 {
	k := gaussian(sigma)
	out := make([]uint8, len(pix))
	for c := range 3 {
		p := newPlane(testW, testH)
		for i := range p.v {
			p.v[i] = float32(pix[i*3+c])
		}
		new(shop).filter(p, p, k, k)
		for i, v := range p.v {
			out[i*3+c] = clamp8(float64(v))
		}
	}
	return out
}

// judge shows n frames of the film next to each spoiled version and returns what the near eye says.
func judge(n int, speed float64, spoil ...func(t int, pix []uint8) []uint8) []Result {
	m := NewMeter(testW, testH, testCell, 24, len(spoil), Near)
	for t := range n {
		src := film(t, speed)
		shown := make([][]uint8, len(spoil))
		for i, f := range spoil {
			shown[i] = f(t, src)
		}
		m.Look(src, shown...)
	}
	out := make([]Result, len(spoil))
	for i := range out {
		out[i] = m.Result(0, i)
	}
	return out
}

func noise(strength float64, still bool) func(int, []uint8) []uint8 {
	return func(t int, pix []uint8) []uint8 {
		if still {
			t = 0
		}
		rng := rand.New(rand.NewSource(int64(t)))
		return change(pix, func(_, _, _ int, v float64) float64 { return v + rng.NormFloat64()*strength })
	}
}

func same(_ int, pix []uint8) []uint8 { return pix }

func TestTheFilmItselfIsPerfect(t *testing.T) {
	r := judge(12, 2, same)[0]
	if r.Likeness != 100 || r.Flicker != 0 {
		t.Errorf("%+v", r)
	}
}

func TestABlankScreenScoresNothing(t *testing.T) {
	r := judge(4, 0, func(_ int, pix []uint8) []uint8 {
		var mean [3]float64
		for i, v := range pix {
			mean[i%3] += float64(linear[v]) / float64(testW*testH)
		}
		return change(pix, func(_, _, c int, _ float64) float64 { return 255 * (1.055*math.Pow(mean[c], 1/2.4) - 0.055) })
	})[0]
	if r.Likeness > 1 || r.Flicker > 0.01 {
		t.Errorf("%+v", r)
	}
}

// A steady pulse of the whole screen is what one unit of flicker is defined by.
func TestFlickerUnit(t *testing.T) {
	const w, h = 48, 32
	for _, fps := range []float64{24, 30, 60} {
		for _, steps := range []float64{1, 4} {
			m := NewMeter(w, h, testCell, fps, 1, Near, Desk)
			grey := func(l float64) []uint8 {
				y := math.Pow((l+16)/116, 3)
				v := 255 * (1.055*math.Pow(y, 1/2.4) - 0.055)
				pix := make([]uint8, w*h*3)
				rng := rand.New(rand.NewSource(1)) // dither, or eight bits can't hold a pulse this small
				for i := range pix {
					pix[i] = uint8(math.Floor(v + rng.Float64()))
				}
				return pix
			}
			for i := range int(fps * 2) {
				m.Look(grey(50), grey(50+steps*math.Sin(2*math.Pi*8*float64(i)/fps+1)))
			}
			for eye := range 2 {
				// A film's frame rate cuts the pulse into steps, which takes up to a fifth off.
				if f := m.Result(eye, 0).Flicker; f < 0.75*steps || f > 1.1*steps {
					t.Errorf("%v fps, eye %d: a pulse of %v steps measures %.2f", fps, eye, steps, f)
				}
			}
		}
	}
}

// Every ladder goes from fine to awful. The numbers must agree at each rung.
func TestLikenessFollowsTheLadder(t *testing.T) {
	t.Parallel()
	ladders := map[string][]func(int, []uint8) []uint8{}
	for _, s := range []float64{0.7, 1.5, 3, 6, 12} {
		ladders["blur"] = append(ladders["blur"], func(_ int, p []uint8) []uint8 { return soften(p, s) })
	}
	for _, s := range []int{1, 2, 4, 8, 16} {
		ladders["shift"] = append(ladders["shift"], func(_ int, p []uint8) []uint8 {
			return change(p, func(x, y, c int, _ float64) float64 { return float64(p[(y*testW+max(0, x-s))*3+c]) })
		})
	}
	for _, s := range []float64{4, 8, 16, 32, 64} {
		ladders["noise"] = append(ladders["noise"], noise(s, true))
		ladders["colour"] = append(ladders["colour"], func(_ int, p []uint8) []uint8 {
			return change(p, func(_, _, c int, v float64) float64 { return v + s*float64(c-1) })
		})
		ladders["bands"] = append(ladders["bands"], func(_ int, p []uint8) []uint8 {
			return change(p, func(_, _, _ int, v float64) float64 { return math.Round(v/s) * s })
		})
	}
	for name, ladder := range ladders {
		last := 101.0
		for i, r := range judge(4, 2, ladder...) {
			t.Logf("%-7s %d  likeness %5.1f  flicker %.2f", name, i, r.Likeness, r.Flicker)
			if r.Likeness >= last && last > 0 {
				t.Errorf("%s: step %d scores %.2f, the milder one %.2f", name, i, r.Likeness, last)
			}
			last = r.Likeness
		}
	}
}

// A smudge that is right on average must lose to a picture that is coarse but sharp.
func TestASmudgeDoesNotBeatAMosaic(t *testing.T) {
	r := judge(6, 0,
		func(_ int, p []uint8) []uint8 { return soften(p, 6) },
		func(_ int, p []uint8) []uint8 {
			return change(p, func(x, y, c int, _ float64) float64 { return float64(p[(y/4*4*testW+x/4*4)*3+c]) })
		})
	if r[0].Likeness >= r[1].Likeness {
		t.Errorf("smudge %.1f, mosaic %.1f", r[0].Likeness, r[1].Likeness)
	}
}

func TestFlickerFollowsTheLadder(t *testing.T) {
	var ladder []func(int, []uint8) []uint8
	for _, s := range []float64{2, 5, 10, 20, 40} {
		ladder = append(ladder, noise(s, false))
	}
	last := 0.0
	for i, r := range judge(12, 0, ladder...) {
		if r.Flicker <= last {
			t.Errorf("step %d flickers %.2f, the milder one %.2f", i, r.Flicker, last)
		}
		last = r.Flicker
	}
}

func TestWhatIsNotFlicker(t *testing.T) {
	r := judge(16, 0,
		noise(20, true), // a dirty screen, but a steady one
		func(_ int, p []uint8) []uint8 { return soften(p, 5) },
	)
	for i, r := range r {
		if r.Flicker > 0.001 {
			t.Errorf("steady screen %d flickers %.3f", i, r.Flicker)
		}
	}
	// A grainy film shown without its grain is calmer than the film, not worse.
	m := NewMeter(testW, testH, testCell, 24, 2, Near)
	still := film(0, 0)
	for i := range 16 {
		grain := noise(15, false)(i, still)
		m.Look(grain, still, noise(15, false)(i+100, still))
	}
	calm, other := m.Result(0, 0).Flicker, m.Result(0, 1).Flicker
	if calm > 0.01 || other < 0.3 {
		t.Errorf("grain removed flickers %.3f, grain of its own %.3f", calm, other)
	}
}

// The same cells pop. Over a still background that is glaring, inside something that rushes past less so.
func TestMovementHidesFlicker(t *testing.T) {
	pop := func(t int, p []uint8) []uint8 {
		rng := rand.New(rand.NewSource(int64(t)))
		on := map[int]bool{}
		for range 12 {
			on[rng.Intn(testW/8*testH/16)] = true
		}
		return change(p, func(x, y, _ int, v float64) float64 {
			if on[y/16*(testW/8)+x/8] {
				return v + 25
			}
			return v
		})
	}
	flash := func(move bool) float64 {
		m := NewMeter(testW, testH, testCell, 24, 1, Near)
		for i := range 16 {
			src := film(0, 0)
			if move {
				src = change(src, func(x, y, c int, v float64) float64 { return v + 40*math.Sin(float64(x)/9+float64(i)*1.5) })
			}
			m.Look(src, pop(i, src))
		}
		return m.Result(0, 0).Flicker
	}
	if still, moving := flash(false), flash(true); moving > 0.8*still {
		t.Errorf("popping on a still picture %.2f, on a moving one %.2f", still, moving)
	}
}

func TestPower(t *testing.T) {
	for _, x := range []float32{0, 1e-6, 0.03, 0.5, 1, 7.7, 200} {
		for _, p := range []float32{0, 0.1, 0.7, 1} {
			want := math.Pow(float64(x), float64(p))
			if got := float64(power(x, p)); math.Abs(got-want) > 1e-3*want+1e-9 {
				t.Errorf("%v^%v = %v, want %v", x, p, got, want)
			}
		}
	}
}

func BenchmarkLook120Columns(b *testing.B) {
	const w, h = 960, 425
	a, c := make([]uint8, w*h*3), make([]uint8, w*h*3)
	rng := rand.New(rand.NewSource(1))
	for i := range a {
		a[i] = uint8(rng.Intn(256))
		c[i] = a[i] / 8 * 8
	}
	m := NewMeter(w, h, 8, 24, 1, Near, Desk)
	b.ResetTimer()
	for range b.N {
		m.Look(a, c)
	}
}
