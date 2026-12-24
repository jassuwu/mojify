// Package paint holds the painters: ways of turning video into characters.
package paint

import (
	"fmt"
	"sort"
	"strings"

	"github.com/jass/mojify/packages/core/internal/render"
)

// Shapes is the set of characters a painter may use, by how they are shaped.
type Shapes uint16

const (
	ASCII     Shapes = 1 << iota // the printable 7-bit characters, from the font
	Halves                       // upper and lower half, full block
	Eighths                      // blocks filled from one edge in eighths, U+2581-258F and U+1FB82-1FB8B
	Shades                       // light, medium and dark shade
	Quadrants                    // 2x2
	Sextants                     // 2x3
	Octants                      // 2x4
	Wedges                       // one straight cut, U+1FB3C-1FB67
	Braille                      // 2x4 round dots
	Lines                        // box drawing
)

// Best is what the most capable terminals draw exactly.
const Best = ASCII | Halves | Eighths | Shades | Quadrants | Sextants | Octants | Wedges | Braille | Lines

// Depth is how many colours the terminal shows.
type Depth uint8

const (
	True Depth = iota
	Colors256
	Colors16
	Mono
)

// Options describe the terminal being painted for.
type Options struct {
	Shapes Shapes // zero means Best
	Colors Depth
	// CellW and CellH are the cell's size in real pixels, zero when unknown. A cell is about twice
	// as high as it is wide.
	CellW, CellH int
	// Contrast is the least a character may have with its background before the terminal changes its
	// colour by itself, 0 when it leaves colours alone. Blocks and lines are always left alone.
	Contrast float32
}

var registry = map[string]func(Options) render.Painter{}

// Register adds a painter under a name. Call it from init.
func Register(name string, make func(Options) render.Painter) { registry[name] = make }

// New makes a painter by name. "recipe:NAME" gives what that recipe looks like.
func New(name string, o Options) (render.Painter, error) {
	if o.Shapes == 0 {
		o.Shapes = Best
	}
	if recipe, ok := strings.CutPrefix(name, "recipe:"); ok {
		r, err := render.RecipeByName(recipe)
		if err != nil {
			return nil, err
		}
		if r.Painter == "" {
			return recipePainter{render.NewRenderer(r)}, nil
		}
		name = r.Painter
	}
	if f, ok := registry[name]; ok {
		return f(o), nil
	}
	return nil, fmt.Errorf("unknown painter %q; have %s", name, strings.Join(Names(), ", "))
}

// Names lists registered painters.
func Names() []string {
	out := make([]string, 0, len(registry))
	for n := range registry {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

type recipePainter struct{ r render.Renderer }

func (p recipePainter) SampleSize(render.Grid) (int, int) { return 0, 0 }
func (p recipePainter) Reset()                            {}
func (p recipePainter) Paint(f render.RGBFrame, g render.Grid) render.CharacterFrame {
	return p.r.Render(f, g)
}
