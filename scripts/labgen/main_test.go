package main

import (
	"bytes"
	"testing"
)

func at(frame []byte, x, y int) [3]byte {
	i := (y*width + x) * 3
	return [3]byte{frame[i], frame[i+1], frame[i+2]}
}

func TestFlatFrame(t *testing.T) {
	start := make([]byte, width*height*3)
	flatFrame(start, 0)

	tests := []struct {
		name string
		x, y int
		want [3]byte
	}{
		{"ramp starts at black", 0, height - 1, [3]byte{0, 0, 0}},
		{"ramp ends near black", width - 1, height - 1, [3]byte{40, 40, 40}},
		{"disc is one flat colour", 250, 190, [3]byte{250, 190, 70}},
		{"box is one flat colour", 760, 250, [3]byte{36, 150, 150}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := at(start, tt.x, tt.y); got != tt.want {
				t.Fatalf("pixel %d,%d = %v, want %v", tt.x, tt.y, got, tt.want)
			}
		})
	}

	again := make([]byte, len(start))
	flatFrame(again, 0)
	if !bytes.Equal(start, again) {
		t.Fatal("the same time drew two different frames")
	}
	flatFrame(again, 1.0/flatFPS)
	if bytes.Equal(start, again) {
		t.Fatal("nothing moved between two frames")
	}
}

func TestTextPageHasBothPolarities(t *testing.T) {
	page, err := textPage(height + textFrames)
	if err != nil {
		t.Fatal(err)
	}
	for _, half := range []struct {
		name     string
		x0       int
		darkBack bool
	}{{"light on dark", 0, true}, {"dark on light", width / 2, false}} {
		t.Run(half.name, func(t *testing.T) {
			var dark, light int
			for y := 0; y < page.Rect.Dy(); y++ {
				for x := half.x0; x < half.x0+width/2; x++ {
					if page.RGBAAt(x, y).G < 100 {
						dark++
					} else {
						light++
					}
				}
			}
			if dark == 0 || light == 0 || (dark > light) != half.darkBack {
				t.Fatalf("dark %d, light %d", dark, light)
			}
		})
	}
}
