package media

import "math"

// toneMap turns high dynamic range frames, which look grey and flat when shown as they are, into
// ordinary ones: undo the brightness curve, bend highlights down to what a screen can do, move the
// colours from BT.2020 to BT.709. ffmpeg can do this only when built with zimg, which Homebrew's
// isn't. Frames are small by now, so it costs little.
type toneMap struct {
	linear [4096]float32 // code value to light, 1 being white in an ordinary film
	system func(y float32) float32
	shade  [4097]float32 // square root of light over peak, to the factor that tames it
	code   [4097]uint8   // square root of light to code value
}

const (
	hdrWhite = 203  // nits of plain white in an HDR film, ITU-R BT.2408
	hdrPeak  = 1000 // nits most films are graded to
	softFrom = 0.7  // light above this is compressed
)

func newToneMap(curve string) *toneMap {
	t := &toneMap{}
	for i := range t.linear {
		v := float64(i) / float64(len(t.linear)-1)
		if curve == "hlg" {
			t.linear[i] = float32(hlgLight(v))
		} else {
			t.linear[i] = float32(pqNits(v) / hdrWhite)
		}
	}
	if curve == "hlg" {
		// HLG stores light as the camera saw it. A 1000 nit screen adds this much contrast.
		t.system = func(y float32) float32 {
			return float32(math.Pow(max(1e-6, float64(y)), 0.2)) * hdrPeak / hdrWhite
		}
	}
	const peak = float64(hdrPeak) / hdrWhite
	for i := range t.shade {
		s := float64(i) / 4096
		x := s * s * peak
		t.shade[i] = 1
		if x > softFrom {
			u, top := (x-softFrom)/(1-softFrom), (peak-softFrom)/(1-softFrom)
			t.shade[i] = float32((softFrom + (1-softFrom)*u*(1+u/(top*top))/(1+u)) / x)
		}
	}
	for i := range t.code {
		s := float64(i) / 4096
		t.code[i] = uint8(math.Round(255 * math.Pow(s, 2/2.2)))
	}
	return t
}

// pqNits is the SMPTE ST 2084 curve.
func pqNits(v float64) float64 {
	const m1, m2 = 2610.0 / 16384, 2523.0 / 32
	const c1, c2, c3 = 3424.0 / 4096, 2413.0 / 128, 2392.0 / 128
	p := math.Pow(v, 1/m2)
	return 10000 * math.Pow(max(0, p-c1)/(c2-c3*p), 1/m1)
}

// hlgLight is the ARIB STD-B67 curve, to light between 0 and 1.
func hlgLight(v float64) float64 {
	const a, b, c = 0.17883277, 0.28466892, 0.55991073
	if v <= 0.5 {
		return v * v / 3
	}
	return (math.Exp((v-c)/a) + b) / 12
}

// apply converts rgb48le in src to rgb24 in dst.
func (t *toneMap) apply(dst, src []byte) {
	const peak = float32(hdrPeak) / hdrWhite
	for i, o := 0, 0; i+5 < len(src); i, o = i+6, o+3 {
		// The high twelve bits of each sixteen.
		r := t.linear[int(src[i+1])<<4|int(src[i])>>4]
		g := t.linear[int(src[i+3])<<4|int(src[i+2])>>4]
		b := t.linear[int(src[i+5])<<4|int(src[i+4])>>4]
		if t.system != nil {
			k := t.system(0.2627*r + 0.678*g + 0.0593*b)
			r, g, b = r*k, g*k, b*k
		}
		// Bend all three channels by the same factor, so that a bright red stays red.
		k := t.shade[int(min(1, root(max(r, g, b)/peak))*4096)]
		if m := max(r, g, b); m > peak {
			k = 1 / m
		}
		r, g, b = r*k, g*k, b*k
		dst[o] = t.byteOf(1.6605*r - 0.5876*g - 0.0728*b)
		dst[o+1] = t.byteOf(-0.1246*r + 1.1329*g - 0.0083*b)
		dst[o+2] = t.byteOf(-0.0182*r - 0.1006*g + 1.1187*b)
	}
}

func (t *toneMap) byteOf(v float32) uint8 {
	return t.code[int(root(min(1, max(0, v)))*4096)]
}

func root(v float32) float32 { return float32(math.Sqrt(float64(v))) }
