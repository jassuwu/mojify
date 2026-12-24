package glyph

import (
	"fmt"
	"image/png"
	"os"
	"testing"
)

// The pictures in testdata/ghostty are Ghostty 1.4's own references for its sprites: 256 characters to a
// sheet, sixteen across, each with a margin of a quarter cell. Everything Draw knows must match them.
func TestDrawMatchesGhostty(t *testing.T) {
	sizes := []struct{ w, h, line int }{{9, 17, 1}, {11, 21, 2}, {12, 24, 3}, {18, 36, 4}}
	for _, base := range []rune{0x2500, 0x2800, 0x1CC00, 0x1CD00, 0x1CE00, 0x1FB00} {
		for _, s := range sizes {
			name := fmt.Sprintf("%X-%dx%dt%d", base, s.w, s.h, s.line)
			t.Run(name, func(t *testing.T) {
				f, err := os.Open("testdata/ghostty/" + name + ".png")
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				img, err := png.Decode(f)
				if err != nil {
					t.Fatal(err)
				}
				got := make([]uint8, s.w*s.h)
				for r := base; r < base+256; r++ {
					if !DrawLines(got, r, s.w, s.h, s.line) {
						continue
					}
					i := int(r - base)
					ox, oy := i%16*(s.w+2*(s.w/4))+s.w/4, i/16*(s.h+2*(s.h/4))+s.h/4
					off, worst := 0, 0
					for y := 0; y < s.h; y++ {
						for x := 0; x < s.w; x++ {
							_, _, _, a := img.At(ox+x, oy+y).RGBA()
							v, _, _, _ := img.At(ox+x, oy+y).RGBA()
							want := int(min(a, 0xFFFF) >> 8)
							if a == 0xFFFF {
								want = int(v >> 8)
							}
							if d := abs(int(got[y*s.w+x]) - want); d > 0 {
								off++
								worst = max(worst, d)
							}
						}
					}
					if worst > tolerance(r) {
						t.Errorf("U+%04X %c: %d pixels differ, worst by %d", r, r, off, worst)
					}
				}
			})
		}
	}
}

// tolerance allows a step or two of coverage where lines are curved, and rounding where two cross.
func tolerance(r rune) int {
	switch {
	case r >= '╭' && r <= '╰':
		return 32
	case r >= 0x1FBD0 && r <= 0x1FBDF:
		return 16
	case r == '╳':
		return 1
	}
	return 0
}

func abs(v int) int { return max(v, -v) }
