package exporter

import "testing"

// Letters have to fill an 8x16 cell the way they fill a terminal's, with none of them cut off.
func TestExportsDrawWholeLetters(t *testing.T) {
	scr, err := newExportScreen(Layout{CellWidth: ExportCellWidth, CellHeight: terminalCellHeight})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		r        rune
		from, to int // rows that have ink in them, about
	}{{'T', 2, 12}, {'H', 2, 12}, {'g', 5, 15}, {'|', 1, 14}} {
		a, ok := scr.Coverage(tt.r, false, false)
		if !ok {
			t.Fatalf("no %q in the export font", tt.r)
		}
		first, last := terminalCellHeight, 0
		for i, v := range a {
			if v > 60 {
				first, last = min(first, i/ExportCellWidth), max(last, i/ExportCellWidth)
			}
		}
		if first > tt.from+1 || last < tt.to-1 {
			t.Errorf("%q has ink from row %d to %d, want about %d to %d", tt.r, first, last, tt.from, tt.to)
		}
	}
}
