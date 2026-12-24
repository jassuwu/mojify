package glyph

import "testing"

// A height that isn't a multiple of four is where Ghostty rounds the middle quarter block differently
// from the two octants it is made of. None of its reference sizes show it, so it is pinned here.
func TestMiddleQuarterBlockIsRoundedAsOneBlock(t *testing.T) {
	for _, c := range []struct{ h, top, bottom int }{{17, 4, 13}, {18, 4, 13}, {34, 8, 25}, {36, 9, 27}} {
		m := make([]uint8, 10*c.h)
		if !Draw(m, 0x1FBE6, 10, c.h) {
			t.Fatal("not drawn")
		}
		for y := 0; y < c.h; y++ {
			on := y >= c.top && y < c.bottom
			if (m[y*10] == 255) != on || m[y*10+9] != 0 {
				t.Errorf("height %d row %d: %v", c.h, y, m[y*10:(y+1)*10])
			}
		}
	}
}

func TestDrawLeavesLettersToTheFont(t *testing.T) {
	m := make([]uint8, 8*16)
	for _, r := range "aZ@#é猫" {
		if Draw(m, r, 8, 16) {
			t.Errorf("Draw claims %q", r)
		}
	}
}
