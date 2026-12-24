package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
)

// A painter's name may be followed by damage, like shapes~blur:1.5 or film~snow:6. It is how the scores
// themselves are tested: damage that grows must score worse, and as much worse as it looks.
type damage struct {
	kind     string
	strength float64
}

var damages = map[string]string{
	"blur":  "sigma in points",
	"shift": "points to the right",
	"bands": "steps of brightness in each colour",
	"grain": "strength of noise that stays where it is",
	"snow":  "strength of noise that is new in every frame",
	"crawl": "points the picture jumps to and fro, every other frame",
	"blink": "lightness of the whole screen, up and down every third frame",
	"dim":   "share of the light that is lost",
	"stale": "frames the screen is behind",
}

func parseDamage(name string) (painter string, d damage, err error) {
	painter, what, ok := strings.Cut(name, "~")
	if !ok {
		return painter, d, nil
	}
	kind, amount, _ := strings.Cut(what, ":")
	if _, known := damages[kind]; !known {
		var have []string
		for k, v := range damages {
			have = append(have, k+" ("+v+")")
		}
		slices.Sort(have)
		return "", d, fmt.Errorf("unknown damage in %q; have %s", name, strings.Join(have, ", "))
	}
	v, err := strconv.ParseFloat(amount, 64)
	return painter, damage{kind, v}, err
}

// do damages a w by h picture in place. point is how many pixels make one point of a 14 point font.
func (d damage) do(pix []uint8, w, h, frame int, point float64) {
	put := func(v float64) uint8 { return uint8(min(255, max(0, math.Round(v)))) }
	switch d.kind {
	case "blur":
		soften(pix, w, h, d.strength*point)
	case "shift":
		slide(pix, w, h, int(math.Round(d.strength*point)))
	case "crawl":
		if frame%2 == 1 {
			slide(pix, w, h, int(math.Round(d.strength*point)))
		}
	case "bands":
		step := 255 / (d.strength - 1)
		for i, v := range pix {
			pix[i] = put(math.Round(float64(v)/step) * step)
		}
	case "grain", "snow":
		seed := uint64(1)
		if d.kind == "snow" {
			seed += uint64(frame)
		}
		rng := rand.New(rand.NewPCG(seed, 7))
		size := max(1, int(math.Round(point))) // grains of one point, or they average away unseen
		line := make([]float64, w/size+1)
		for y := range h {
			if y%size == 0 {
				for i := range line {
					line[i] = rng.NormFloat64() * d.strength
				}
			}
			for x := range w {
				p := pix[(y*w+x)*3:][:3]
				for c := range p {
					p[c] = put(float64(p[c]) + line[x/size])
				}
			}
		}
	case "blink":
		if frame%6 < 3 {
			for i, v := range pix {
				pix[i] = put(float64(v) + d.strength*2.55)
			}
		}
	case "dim":
		for i, v := range pix {
			pix[i] = dark(light[v] * float32(1-d.strength))
		}
	}
}

func slide(pix []uint8, w, h, n int) {
	n = min(n, w-1)
	for y := range h {
		row := pix[y*w*3 : (y+1)*w*3]
		copy(row[n*3:], row[:(w-n)*3])
	}
}

// soften blurs with a bell curve.
func soften(pix []uint8, w, h int, sigma float64) {
	r := int(math.Ceil(3 * sigma))
	if r < 1 {
		return
	}
	bell, sum := make([]float32, 2*r+1), float32(0)
	for i := range bell {
		x := float64(i-r) / sigma
		bell[i] = float32(math.Exp(-x * x / 2))
		sum += bell[i]
	}
	for i := range bell {
		bell[i] /= sum
	}
	run := func(out, in []float32, from, step, n, stride int) { // n places, step apart
		for i := range n {
			var v float32
			for k, b := range bell {
				v += b * in[from+min(max(i+k-r, 0), n-1)*step]
			}
			out[from+i*stride] = v
		}
	}
	in, mid := make([]float32, len(pix)), make([]float32, len(pix))
	for i, v := range pix {
		in[i] = float32(v)
	}
	for y := range h {
		for c := range 3 {
			run(mid, in, y*w*3+c, 3, w, 3)
		}
	}
	for x := range w * 3 {
		run(in, mid, x, w*3, h, w*3)
	}
	for i, v := range in {
		pix[i] = uint8(v + 0.5)
	}
}
