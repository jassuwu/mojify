package terminal

import (
	"strings"
	"testing"

	"github.com/jass/mojify/packages/core/internal/render"
)

func TestPenSendsPaletteNumbers(t *testing.T) {
	cell := func(fi, bi uint8) render.Cell {
		return render.Cell{Ch: 'x', HasColor: true, HasBG: true, Indexed: true, FI: fi, BI: bi, R: 9, BR: 8}
	}
	for _, tc := range []struct {
		name  string
		cells []render.Cell
		want  string
	}{
		{"cube and greys", []render.Cell{cell(196, 232)}, "\x1b[38;5;196;48;5;232mx"},
		{"sixteen", []render.Cell{cell(3, 4)}, "\x1b[33;44mx"},
		{"black is a colour", []render.Cell{cell(0, 0)}, "\x1b[30;40mx"},
		{"only what changed", []render.Cell{cell(20, 30), cell(20, 31), cell(20, 31)}, "\x1b[38;5;20;48;5;30mx\x1b[48;5;31mxx"},
		{"bright, then not: the linux console keeps the bold", []render.Cell{cell(9, 0), cell(1, 0)}, "\x1b[91;40mx\x1b[22;31mx"},
		{"bright, then none", []render.Cell{{Ch: 'x', HasColor: true, Indexed: true, FI: 15}, {Ch: 'x'}}, "\x1b[97mx\x1b[22;39mx"},
		{"a number and a value that look alike", []render.Cell{{Ch: 'x', HasColor: true, R: 20}, {Ch: 'x', HasColor: true, Indexed: true, FI: 20}}, "\x1b[38;2;20;0;0mx\x1b[38;5;20mx"},
	} {
		var b strings.Builder
		var pen Pen
		for _, c := range tc.cells {
			pen.Write(&b, c)
		}
		if b.String() != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, b.String(), tc.want)
		}
	}
}
