// Command labgen writes the synthetic lab clips as raw rgb24 frames on stdout,
// for scripts/fetch-lab-clips.sh to pipe into ffmpeg. Go draws them because a
// stock Homebrew ffmpeg has no drawtext filter, and because shapes that move
// slower than a pixel a frame need real antialiasing to be a fair crawl test.
package main

import (
	"bufio"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"math"
	"os"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	width  = 1280
	height = 720

	textFPS    = 30
	textFrames = 300 // one pixel of scroll a frame, so 30 px/s

	flatFPS    = 24
	flatFrames = 240
	rampHeight = 120 // near-black ramp along the bottom of the flat clip
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: labgen text|flat > frames.rgb24")
		os.Exit(2)
	}

	out := bufio.NewWriterSize(os.Stdout, 1<<20)
	var err error
	switch os.Args[1] {
	case "text":
		err = writeText(out)
	case "flat":
		err = writeFlat(out)
	default:
		err = fmt.Errorf("unknown clip %q: want text or flat", os.Args[1])
	}
	if err == nil {
		err = out.Flush()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "labgen:", err)
		os.Exit(1)
	}
}

// writeText scrolls one tall page of type past a fixed window.
func writeText(w io.Writer) error {
	page, err := textPage(height + textFrames)
	if err != nil {
		return err
	}
	frame := make([]byte, width*height*3)
	for n := 0; n < textFrames; n++ {
		packRGB(frame, page, n)
		if _, err := w.Write(frame); err != nil {
			return err
		}
	}
	return nil
}

// textPage sets the same lines light on dark (left) and dark on light (right),
// because a renderer that only draws in the foreground colour fails one of them.
func textPage(pageHeight int) (*image.RGBA, error) {
	page := image.NewRGBA(image.Rect(0, 0, width, pageHeight))
	columns := []struct {
		x         int
		back      color.RGBA
		ink, tint color.RGBA
	}{
		{0, color.RGBA{16, 18, 24, 255}, color.RGBA{236, 232, 220, 255}, color.RGBA{255, 176, 64, 255}},
		{width / 2, color.RGBA{236, 232, 220, 255}, color.RGBA{16, 18, 24, 255}, color.RGBA{176, 32, 56, 255}},
	}
	for _, c := range columns {
		area := image.Rect(c.x, 0, c.x+width/2, pageHeight)
		draw.Draw(page, area, image.NewUniform(c.back), image.Point{}, draw.Src)
	}

	lines := []struct {
		ttf  []byte
		size float64
		text string
		tint bool
	}{
		{gobold.TTF, 104, "all text", false},
		{goregular.TTF, 72, "Hamburgefonts", false},
		{gobold.TTF, 52, "can you read this?", true},
		{goregular.TTF, 38, "the quick brown fox jumps", false},
		{gomono.TTF, 28, "0123456789 {}[]<>/\\|&%$#@", false},
		{goregular.TTF, 22, "over the lazy dog, then does it again at 22 px", true},
		{goregular.TTF, 18, "at 18 px a letter is about one terminal cell wide", false},
		{gomono.TTF, 14, "at 14 px it should turn into an even grey texture, not noise", false},
		{goregular.TTF, 11, "at 11 px nobody expects to read it, but it must not flicker while it scrolls past", false},
	}
	y := 0
	for i := 0; y < pageHeight; i++ {
		line := lines[i%len(lines)]
		parsed, err := opentype.Parse(line.ttf)
		if err != nil {
			return nil, err
		}
		face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: line.size, DPI: 72})
		if err != nil {
			return nil, err
		}
		y += int(line.size * 1.3)
		for _, c := range columns {
			ink := c.ink
			if line.tint {
				ink = c.tint
			}
			d := font.Drawer{Dst: page, Src: image.NewUniform(ink), Face: face, Dot: fixed.P(c.x+32, y)}
			d.DrawString(line.text)
		}
		if err := face.Close(); err != nil {
			return nil, err
		}
	}
	return page, nil
}

func packRGB(dst []byte, src *image.RGBA, top int) {
	i := 0
	for y := top; y < top+height; y++ {
		row := src.Pix[y*src.Stride : y*src.Stride+width*4]
		for x := 0; x < len(row); x += 4 {
			dst[i], dst[i+1], dst[i+2] = row[x], row[x+1], row[x+2]
			i += 3
		}
	}
}

func writeFlat(w io.Writer) error {
	frame := make([]byte, width*height*3)
	for n := 0; n < flatFrames; n++ {
		flatFrame(frame, float64(n)/flatFPS)
		if _, err := w.Write(frame); err != nil {
			return err
		}
	}
	return nil
}

type rgb [3]float64

// flatFrame draws the banding and crawl test at time t in seconds. Values are
// rounded, never dithered: the point is to hand the renderer real 8-bit steps.
func flatFrame(dst []byte, t float64) {
	dusk, ember := rgb{22, 28, 66}, rgb{214, 112, 86}
	drift := 0.10 * math.Sin(2*math.Pi*t/10)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			var c rgb
			if y >= height-rampHeight {
				v := 40 * float64(x) / (width - 1)
				c = rgb{v, v, v}
			} else {
				s := 0.72*float64(x)/width + 0.28*float64(y)/(height-rampHeight) + drift
				c = mix(dusk, ember, math.Min(1, math.Max(0, s)))
			}
			put(dst, x, y, c)
		}
	}

	// Each shape moves at its own slow speed, in px/s.
	disc(dst, 250+12*t, 190, 96, rgb{250, 190, 70})
	box(dst, 760-7*t, 250, 88, 88, 6*t*math.Pi/180, rgb{36, 150, 150})
	box(dst, 1040, 270, 3, 170, (10+2*t)*math.Pi/180, rgb{240, 240, 236})
	box(dst, 400+30*t, 500, 150, 34, 0, rgb{206, 48, 72})
	disc(dst, 1130, 470-9*t, 26, rgb{240, 240, 236})
}

func mix(a, b rgb, s float64) rgb {
	return rgb{a[0] + (b[0]-a[0])*s, a[1] + (b[1]-a[1])*s, a[2] + (b[2]-a[2])*s}
}

func put(dst []byte, x, y int, c rgb) {
	i := (y*width + x) * 3
	for k := range c {
		dst[i+k] = uint8(c[k] + 0.5)
	}
}

func disc(dst []byte, cx, cy, r float64, c rgb) {
	shape(dst, cx, cy, r, c, func(dx, dy float64) float64 { return math.Hypot(dx, dy) - r })
}

func box(dst []byte, cx, cy, halfW, halfH, angle float64, c rgb) {
	sin, cos := math.Sincos(angle)
	shape(dst, cx, cy, math.Hypot(halfW, halfH), c, func(dx, dy float64) float64 {
		qx := math.Abs(dx*cos+dy*sin) - halfW
		qy := math.Abs(dy*cos-dx*sin) - halfH
		return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0)
	})
}

// shape blends c wherever the signed distance to the edge is below half a pixel.
func shape(dst []byte, cx, cy, reach float64, c rgb, distance func(dx, dy float64) float64) {
	x0, x1 := max(0, int(cx-reach)-1), min(width-1, int(cx+reach)+1)
	y0, y1 := max(0, int(cy-reach)-1), min(height-1, int(cy+reach)+1)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			alpha := math.Min(1, 0.5-distance(float64(x)+0.5-cx, float64(y)+0.5-cy))
			if alpha <= 0 {
				continue
			}
			i := (y*width + x) * 3
			under := rgb{float64(dst[i]), float64(dst[i+1]), float64(dst[i+2])}
			put(dst, x, y, mix(under, c, alpha))
		}
	}
}
