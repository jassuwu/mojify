package main

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/vt"
)

func TestTheCardIsWhatItSays(t *testing.T) {
	data, spots := testCard()
	term := vt.New(cardW, cardH)
	if _, err := term.Write([]byte(data)); err != nil {
		t.Fatal(err)
	}
	if err := term.Check(); err != nil {
		t.Fatal(err)
	}
	f := term.Frame()
	seen := map[render.Cell]bool{}
	for _, s := range spots {
		if s.y >= cardH-1 {
			t.Fatalf("%c is in the row of the marks", s.r)
		}
		c := f.Cells[s.y*cardW+s.x]
		if c.Ch != s.r && !(s.r == ' ' && c.Ch == 0) {
			t.Errorf("%c at %d,%d is %c", s.r, s.x, s.y, c.Ch)
		}
		seen[c] = true
	}
	for _, r := range "█▄▌▐▟🬗𜴀🭪⣿╬Zz" {
		if !strings.ContainsRune(data, r) {
			t.Errorf("no %c on the card", r)
		}
	}
}

func TestAWindowIsLinedUp(t *testing.T) {
	data, _ := testCard()
	pix, w, h, _, err := onOurs(options{cellW: 7, cellH: 15, contrast: 1}, []byte(data), cardW, cardH)
	if err != nil {
		t.Fatal(err)
	}
	// A window with a title bar and some padding.
	window := image.NewNRGBA(image.Rect(0, 0, w+31, h+77))
	for y := range h {
		for x := range w {
			i := (y*w + x) * 3
			window.Set(x+11, y+60, color.NRGBA{pix[i], pix[i+1], pix[i+2], 255})
		}
	}
	at, cw, ch, err := lineUp(window, cardW, cardH)
	if err != nil || at != image.Pt(11, 60) || cw != 7 || ch != 15 {
		t.Errorf("%v %dx%d %v", at, cw, ch, err)
	}
	if _, _, _, err := lineUp(image.NewNRGBA(image.Rect(0, 0, 300, 300)), cardW, cardH); err == nil {
		t.Error("lined up an empty window")
	}
}
