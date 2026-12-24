package main

import (
	"bytes"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/jass/mojify/packages/core/internal/paint"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/terminal"
	"github.com/jass/mojify/packages/core/internal/vt/tape"
)

func TestTheClockSurvivesPainters(t *testing.T) {
	scr, err := newScreen(options{cellW: 8, cellH: 16, contrast: 1})
	if err != nil {
		t.Fatal(err)
	}
	r := &reader{scr: scr}
	for _, size := range [][2]int{{80, 17}, {120, 25}, {200, 56}} {
		for _, name := range []string{"recipe:default", "recipe:blocks"} {
			p, err := paint.New(name, paint.Options{CellW: 8, CellH: 16})
			if err != nil {
				t.Fatal(err)
			}
			grid := render.Grid{Cols: size[0], Rows: size[1]}
			w, h := p.SampleSize(grid)
			if w == 0 {
				w, h = 640, 360
			}
			for _, n := range []int{0, 1, 2, 255, 1365, 2730, 4095} {
				pix := make([]uint8, w*h*3)
				for i := range pix {
					pix[i] = uint8(rand.IntN(256))
				}
				drawClock(pix, w, h, n)
				grey, gw, gh := r.see(p.Paint(render.NewRGBFrame(w, h, pix), grid))
				if got := readClock(grey, gw, gh); got != n {
					t.Errorf("%s at %v: %d reads as %d", name, size, n, got)
				}
			}
		}
	}
}

// film makes a tape of a perfect player, 10 cells from the left and 2 from the top of an 80x30 terminal,
// whose frame n comes when at says, or never if it says so.
func film(t *testing.T, card, frames int, at func(n int) (time.Duration, bool)) *tape.Tape {
	t.Helper()
	p, err := paint.New("recipe:blocks", paint.Options{})
	if err != nil {
		t.Fatal(err)
	}
	grid := render.Grid{Cols: 60, Rows: 20}
	w, h := 640, 360
	var out bytes.Buffer
	pres := terminal.Presenter{Out: &out}
	tp := &tape.Tape{Header: tape.Header{Width: 80, Height: 30}}
	if err := pres.Start(); err != nil {
		t.Fatal(err)
	}
	for n := range card + frames {
		pix := make([]uint8, w*h*3)
		for i := range pix {
			pix[i] = 235
			if n >= card {
				pix[i] = uint8(40 + (i/3+n)%64)
			}
		}
		drawClock(pix, w, h, n)
		f := p.Paint(render.NewRGBFrame(w, h, pix), grid)
		when, ok := at(n)
		if !ok {
			continue
		}
		whole := render.CharacterFrame{Width: 80, Height: 30, Cells: make([]render.Cell, 80*30)}
		for y := range 20 {
			copy(whole.Cells[(y+2)*80+10:], f.Cells[y*60:(y+1)*60])
		}
		if err := pres.Present(whole); err != nil {
			t.Fatal(err)
		}
		tp.Chunks = append(tp.Chunks, tape.Chunk{At: when, Kind: 'o', Data: bytes.Clone(out.Bytes())})
		out.Reset()
	}
	return tp
}

func TestTimingIsReadFromTheBytes(t *testing.T) {
	scr, err := newScreen(options{cellW: 8, cellH: 16, contrast: 1})
	if err != nil {
		t.Fatal(err)
	}
	const card = 4
	frame := func(n int) time.Duration { return time.Second + time.Duration(n)*40*time.Millisecond } // 25 a second
	tp := film(t, card, 40, func(n int) (time.Duration, bool) {
		switch n {
		case card + 10, card + 11:
			return 0, false // dropped
		case card + 20:
			return frame(n) + 30*time.Millisecond, true
		}
		return frame(n), true
	})
	shows, term := watch(tp)
	if err := term.Check(); err != nil {
		t.Error(err)
	}
	got := clock(&reader{scr: scr}, shows, 25, card)
	if !got.found || got.box != (box{10, 2, 60, 20}) {
		t.Fatalf("the picture is at %+v", got.box)
	}
	near := func(what string, d, want time.Duration) {
		t.Helper()
		if (d - want).Abs() > time.Millisecond {
			t.Errorf("%s %v, want %v", what, d, want)
		}
	}
	if len(got.shown) != 38 || got.missed != 2 || got.back != 0 || got.half != 0 {
		t.Errorf("%d shown, %d missed, %d back, %d half", len(got.shown), got.missed, got.back, got.half)
	}
	near("zero", got.zero, time.Second)
	near("usual gap", quantile(got.gaps, 0.5), 40*time.Millisecond)
	near("longest gap", quantile(got.gaps, 1), 120*time.Millisecond)
	near("most late", quantile(got.lags, 1), 30*time.Millisecond)
	// While frame 20 is late, the viewer still sees the one before.
	if i := seen(shows, frame(card+20)+10*time.Millisecond); shows[i].frame != card+19 {
		t.Errorf("sees frame %d, want %d", shows[i].frame-card, 19)
	}
}
