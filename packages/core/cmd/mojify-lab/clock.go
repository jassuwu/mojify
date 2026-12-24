package main

import (
	"fmt"
	"slices"

	"github.com/jass/mojify/packages/core/internal/media"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/screen"
)

// To know which frame of the film is on a terminal without asking the player, `lab play` gives it a copy
// of the clip with the frame's number drawn along the bottom in blocks large enough to survive any painter:
// white, black, twelve bits, white. It starts with a few white frames that show where on the terminal the
// picture is.
const (
	clockBits   = 12
	clockBlocks = clockBits + 3
	clockShare  = 8 // it covers one eighth of the height
	cardSeconds = 0.25
)

func clockTop(h int) int { return h - h/clockShare }

func drawClock(pix []uint8, w, h, n int) {
	code := n ^ n>>1 // Gray: neighbours differ in one block only, so a half-drawn change is off by one at most
	for x := range w {
		b := x * clockBlocks / w
		v := uint8(235)
		if b == 1 || b > 1 && b < clockBlocks-1 && code>>(b-2)&1 == 0 {
			v = 16
		}
		for y := clockTop(h); y < h; y++ {
			o := (y*w + x) * 3
			pix[o], pix[o+1], pix[o+2] = v, v, v
		}
	}
}

// readClock finds the number in a picture whose brightness is given, one byte a pixel, or -1.
func readClock(grey []uint8, w, h int) int {
	var v [clockBlocks]float64
	for b := range v {
		sum, n := 0, 0
		for y := h - h/clockShare*3/4; y < h-h/clockShare/4; y++ {
			for x := (4*b + 1) * w / (4 * clockBlocks); x < (4*b+3)*w/(4*clockBlocks); x++ {
				sum += int(grey[y*w+x])
				n++
			}
		}
		v[b] = float64(sum) / float64(max(1, n))
	}
	white, black := (v[0]+v[clockBlocks-1])/2, v[1]
	if white-black < 25 {
		return -1
	}
	code := 0
	for i := range clockBits {
		s := (v[i+2] - black) / (white - black)
		if s > 0.35 && s < 0.65 {
			return -1 // neither: half drawn, or not a clock
		}
		if s >= 0.65 {
			code |= 1 << i
		}
	}
	n := 0
	for ; code > 0; code >>= 1 {
		n ^= code
	}
	return n
}

// box is where on the terminal the picture is, in cells.
type box struct{ x, y, w, h int }

func (b box) cut(f render.CharacterFrame) render.CharacterFrame {
	out := render.CharacterFrame{Width: b.w, Height: b.h, Cells: make([]render.Cell, 0, b.w*b.h)}
	for y := b.y; y < b.y+b.h; y++ {
		out.Cells = append(out.Cells, f.Cells[y*f.Width+b.x:y*f.Width+b.x+b.w]...)
	}
	return out
}

// reader looks at a terminal the way a camera would: at its light, not at its cells.
type reader struct {
	scr  *screen.Screen
	pix  []uint8
	grey []uint8
}

func (r *reader) see(f render.CharacterFrame) (grey []uint8, w, h int) {
	r.pix = r.scr.Draw(r.pix, f)
	w, h = r.scr.Size(f)
	r.grey = slices.Grow(r.grey[:0], w*h)[:w*h]
	for i := range r.grey {
		p := r.pix[i*3 : i*3+3]
		r.grey[i] = uint8((int(p[0])*3 + int(p[1])*6 + int(p[2])) / 10)
	}
	return r.grey, w, h
}

// find locates the white card with the clock under it.
func (r *reader) find(f render.CharacterFrame) (box, bool) {
	grey, w, _ := r.see(f)
	cw, ch := r.scr.CellW, r.scr.CellH
	level := make([]int, f.Width*f.Height)
	top := 0
	for i := range level {
		sum := 0
		for y := range ch {
			for _, v := range grey[(i/f.Width*ch+y)*w+i%f.Width*cw:][:cw] {
				sum += int(v)
			}
		}
		level[i] = sum / (cw * ch)
		top = max(top, level[i])
	}
	lit := func(x, y int) bool { return 2*level[y*f.Width+x] > top }
	if top < 40 {
		return box{}, false
	}
	// The card's rows are the ones with the longest unbroken stretch of light.
	b := box{y: -1}
	for y := range f.Height {
		from, best, at := 0, 0, 0
		for x := 0; x <= f.Width; x++ {
			if x < f.Width && lit(x, y) {
				continue
			}
			if x-from > best {
				best, at = x-from, from
			}
			from = x + 1
		}
		switch {
		case best > b.w && best >= 20:
			b = box{at, y, best, 1}
		case b.y >= 0 && best == b.w && at == b.x && y == b.y+b.h:
			b.h++
		}
	}
	if b.y < 0 || b.h < 4 {
		return box{}, false
	}
	// Below them comes the clock, light at both ends.
	for y := b.y + b.h; y < f.Height && lit(b.x, y) && lit(b.x+b.w-1, y); y++ {
		b.h++
	}
	sub := b.cut(f)
	grey, w, h := r.see(sub)
	return b, readClock(grey, w, h) >= 0
}

// withClock makes the copy of the clip.
func withClock(o options, clip, out string, sound bool) (card int, info media.Info, err error) {
	if info, err = media.Probe(clip); err != nil {
		return 0, info, err
	}
	w, h := info.Width&^1, info.Height&^1
	in, err := decode(clip, o, w, h)
	if err != nil {
		return 0, info, err
	}
	defer in.stop()
	card = max(2, int(cardSeconds*info.FPS+0.5))
	args := []string{"-f", "rawvideo", "-pix_fmt", "rgb24", "-s", fmt.Sprintf("%dx%d", w, h), "-r", fmt.Sprint(info.FPS), "-i", "-"}
	if sound {
		args = append(args, "-ss", fmt.Sprint(max(0, o.start-cardSeconds)), "-i", clip, "-map", "0:v", "-map", "1:a?", "-shortest")
	}
	args = append(args, "-vf", "scale=out_color_matrix=bt709:out_range=tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709",
		"-c:v", "libx264", "-threads", "4", "-crf", "10", "-preset", "veryfast", "-pix_fmt", "yuv420p", out)
	enc, err := startEncoder(args)
	if err != nil {
		return 0, info, err
	}
	white := make([]uint8, w*h*3)
	for i := range white {
		white[i] = 235
	}
	n := 0
	for ; n < card; n++ {
		drawClock(white, w, h, n)
		if err := enc.write(white); err != nil {
			return 0, info, err
		}
	}
	for t := 0; ; t++ {
		f, err := in.at(t)
		if err != nil {
			if err := ended(err, t); err != nil {
				return 0, info, err
			}
			break
		}
		if n >= 1<<clockBits {
			return 0, info, fmt.Errorf("the clip is too long for the clock: use -t")
		}
		drawClock(f.Data, w, h, n)
		if err := enc.write(f.Data); err != nil {
			return 0, info, err
		}
		n++
	}
	return card, info, enc.close()
}
