package screen

import (
	"fmt"
	"image"
	"math"
	"os"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/jass/mojify/packages/core/internal/glyph"
)

// LoadFont reads a font file. index picks a face from a collection (.ttc).
func LoadFont(path string, index int) (*opentype.Font, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) > 4 && string(data[:4]) == "ttcf" {
		c, err := opentype.ParseCollection(data)
		if err != nil {
			return nil, err
		}
		if index >= c.NumFonts() {
			return nil, fmt.Errorf("%s has %d faces", path, c.NumFonts())
		}
		return c.Font(index)
	}
	return opentype.Parse(data)
}

// SystemFonts finds the monospace font a Mac terminal would use, its bold weight, and fonts to fall back
// on. regular is nil when there is none, as on Linux without the usual packages.
func SystemFonts() (regular, bold *opentype.Font, fallback []*opentype.Font) {
	for _, c := range []struct {
		regular, bold string
		boldIndex     int
	}{
		{"/System/Library/Fonts/Menlo.ttc", "/System/Library/Fonts/Menlo.ttc", 1},
		{"/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf", "/usr/share/fonts/truetype/dejavu/DejaVuSansMono-Bold.ttf", 0},
		{"/usr/share/fonts/TTF/DejaVuSansMono.ttf", "/usr/share/fonts/TTF/DejaVuSansMono-Bold.ttf", 0},
	} {
		f, err := LoadFont(c.regular, 0)
		if err != nil {
			continue
		}
		regular = f
		bold, _ = LoadFont(c.bold, c.boldIndex)
		break
	}
	for _, path := range []string{"/System/Library/Fonts/Apple Symbols.ttf", "/System/Library/Fonts/Supplemental/Arial Unicode.ttf"} {
		if f, err := LoadFont(path, 0); err == nil {
			fallback = append(fallback, f)
		}
	}
	return regular, bold, fallback
}

// CellSize is the cell Ghostty would use for this font at a size in pixels (points times the display's
// scale), and the thickness of its box lines.
func CellSize(f *opentype.Font, px float64) (w, h, line int, err error) {
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: px, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return 0, 0, 0, err
	}
	defer face.Close()
	adv, ok := face.GlyphAdvance('M')
	if !ok {
		return 0, 0, 0, fmt.Errorf("the font has no letters")
	}
	w, h = int(math.Round(float64(adv)/64)), int(math.Round(float64(face.Metrics().Height)/64))
	line = glyph.LineWidth(h)
	if post := f.PostTable(); post != nil && post.UnderlineThickness > 0 {
		line = max(1, int(math.Ceil(float64(post.UnderlineThickness)*px/float64(f.UnitsPerEm()))))
	}
	return w, h, line, nil
}

// fontSet is the fonts at the size that fits the cell. Faces keep scratch space, so one at a time.
type fontSet struct {
	mu     sync.Mutex
	faces  []sizedFace // regular, then fallbacks
	bold   *sizedFace
	cellW  int
	fakeBy float64 // how far to smear for a made-up bold
}

type sizedFace struct {
	face font.Face
	font *opentype.Font
	size float64
	base int // of the baseline, from the top of the cell
	dx   float64
}

func newFontSet(cellW, cellH int, px float64, regular, bold *opentype.Font, fallback []*opentype.Font) (*fontSet, error) {
	set := &fontSet{cellW: cellW}
	open := func(f *opentype.Font, base int) (*sizedFace, error) {
		probe, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 1000, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			return nil, err
		}
		defer probe.Close()
		adv, ok := probe.GlyphAdvance('M')
		size := float64(cellH) / 1.2
		if ok && adv > 0 {
			size = 1000 * float64(cellW) / (float64(adv) / 64)
		}
		if px > 0 {
			size = px
		}
		if base >= 0 { // a fallback: keep it inside the cell, whatever its own letters measure
			size = min(size, float64(cellH)/1.2)
		}
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			return nil, err
		}
		if base < 0 {
			base = baseline(face, cellH)
		}
		return &sizedFace{face: face, font: f, size: size, base: base}, nil
	}
	r, err := open(regular, -1)
	if err != nil {
		return nil, err
	}
	set.faces = append(set.faces, *r)
	set.fakeBy = r.size / 28
	if bold != nil {
		if set.bold, err = open(bold, r.base); err != nil {
			return nil, err
		}
	}
	for _, f := range fallback {
		if f == nil {
			continue
		}
		b, err := open(f, r.base)
		if err != nil {
			return nil, err
		}
		set.faces = append(set.faces, *b)
	}
	return set, nil
}

// baseline is Ghostty's (src/font/Metrics.zig): half the line gap goes under the letters, and what the
// cell's height gains or loses by rounding is split evenly. Ghostty moves the letters the wrong way when it
// does that, which nobody can see in half a pixel. In a cell that isn't the font's own height, such as the
// 8x16 of exports, it cuts them in half, so there they are put in the middle for real.
func baseline(face font.Face, cellH int) int {
	m := face.Metrics()
	asc, desc, height := float64(m.Ascent)/64, float64(m.Descent)/64, float64(m.Height)/64
	gap := max(0, height-asc-desc)
	spare := float64(cellH) - (asc + desc + gap)
	if math.Abs(spare) > .5 {
		spare = -spare
	}
	fromBottom := math.Round(gap/2 + desc - spare/2)
	return cellH - int(fromBottom)
}

// draw writes the coverage of a letter into a, w by h. It reports whether any font had it.
func (set *fontSet) draw(a []uint8, r rune, bold bool, w, h int) bool {
	if set == nil {
		return false
	}
	set.mu.Lock()
	defer set.mu.Unlock()
	try := make([]*sizedFace, 0, len(set.faces)+1)
	real := false
	if bold && set.bold != nil {
		try = append(try, set.bold)
	}
	for i := range set.faces {
		try = append(try, &set.faces[i])
	}
	var buf sfnt.Buffer
	for _, f := range try {
		if i, err := f.font.GlyphIndex(&buf, r); err != nil || i == 0 {
			continue
		}
		real = f == set.bold
		x := 0.0
		if adv, ok := f.face.GlyphAdvance(r); ok && (w > set.cellW || f != try[0]) {
			// A wide or borrowed character sits in the middle of its cells.
			x = (float64(w) - float64(adv)/64) / 2
		}
		dst := &image.Alpha{Pix: a, Stride: w, Rect: image.Rect(0, 0, w, h)}
		put := func(x float64) {
			d := font.Drawer{Dst: dst, Src: image.Opaque, Face: f.face, Dot: fixed.Point26_6{X: fixed.Int26_6(math.Round(x * 64)), Y: fixed.I(f.base)}}
			d.DrawString(string(r))
		}
		put(x)
		if bold && !real {
			put(x + set.fakeBy)
		}
		return true
	}
	return false
}
