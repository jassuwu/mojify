package exporter

import (
	"fmt"
	"math"
	"testing"

	"github.com/jass/mojify/packages/core/internal/render"
)

func TestResolveLayoutDefaultsWidthFPSAndAlignsToCells(t *testing.T) {
	layout, err := ResolveLayout(InputInfo{Width: 1920, Height: 1080, FPS: 30}, Options{Recipe: render.MustRecipeByName("blocks")})
	if err != nil {
		t.Fatalf("ResolveLayout returned error: %v", err)
	}

	if layout.OutputWidth != 1280 {
		t.Fatalf("OutputWidth = %d, want 1280", layout.OutputWidth)
	}
	if layout.OutputHeight != 720 {
		t.Fatalf("OutputHeight = %d, want 720", layout.OutputHeight)
	}
	if layout.Grid.Cols != 160 || layout.Grid.Rows != 90 {
		t.Fatalf("Grid = %dx%d, want 160x90", layout.Grid.Cols, layout.Grid.Rows)
	}
	if layout.FPS != 30 {
		t.Fatalf("FPS = %v, want 30", layout.FPS)
	}
}

func TestResolveLayoutUsesRequestedWidthAndFPSOverride(t *testing.T) {
	layout, err := ResolveLayout(InputInfo{Width: 640, Height: 480}, Options{Width: 321, FPS: 12.5, Recipe: render.MustRecipeByName("blocks")})
	if err != nil {
		t.Fatalf("ResolveLayout returned error: %v", err)
	}

	if layout.OutputWidth != 328 {
		t.Fatalf("OutputWidth = %d, want 328", layout.OutputWidth)
	}
	if layout.OutputHeight != 248 {
		t.Fatalf("OutputHeight = %d, want 248", layout.OutputHeight)
	}
	if layout.Grid.Cols != 41 || layout.Grid.Rows != 31 {
		t.Fatalf("Grid = %dx%d, want 41x31", layout.Grid.Cols, layout.Grid.Rows)
	}
	if layout.FPS != 12.5 {
		t.Fatalf("FPS = %v, want 12.5", layout.FPS)
	}
}

func TestResolveLayoutDefaultsFPSWhenSourceFPSMissing(t *testing.T) {
	layout, err := ResolveLayout(InputInfo{Width: 320, Height: 240}, Options{Recipe: render.MustRecipeByName("blocks")})
	if err != nil {
		t.Fatalf("ResolveLayout returned error: %v", err)
	}

	if layout.FPS != 24 {
		t.Fatalf("FPS = %v, want 24", layout.FPS)
	}
}

func TestResolveLayoutRejectsInvalidInputDimensions(t *testing.T) {
	if _, err := ResolveLayout(InputInfo{Width: 0, Height: 240}, Options{Recipe: render.MustRecipeByName("blocks")}); err == nil {
		t.Fatal("ResolveLayout returned nil error for zero input width")
	}
	if _, err := ResolveLayout(InputInfo{Width: 320, Height: -1}, Options{Recipe: render.MustRecipeByName("blocks")}); err == nil {
		t.Fatal("ResolveLayout returned nil error for negative input height")
	}
}

func TestResolveLayoutRejectsInvalidOverrides(t *testing.T) {
	if _, err := ResolveLayout(InputInfo{Width: 320, Height: 240}, Options{Width: -1}); err == nil {
		t.Fatal("ResolveLayout returned nil error for negative requested width")
	}
	if _, err := ResolveLayout(InputInfo{Width: 320, Height: 240}, Options{FPS: -1}); err == nil {
		t.Fatal("ResolveLayout returned nil error for negative requested FPS")
	}
}

func TestResolveLayoutUsesWidthAsColumnsForTextOutput(t *testing.T) {
	layout, err := ResolveLayout(InputInfo{Width: 1920, Height: 1080, FPS: 24}, Options{
		Width: 80,
		Format: OutputFormat{
			Extension:   ".txt",
			Family:      OutputFamilyText,
			Text:        true,
			SingleFrame: true,
		},
	})
	if err != nil {
		t.Fatalf("ResolveLayout returned error: %v", err)
	}
	if layout.Grid.Cols != 80 {
		t.Fatalf("Grid.Cols = %d, want 80", layout.Grid.Cols)
	}
	if layout.OutputWidth != 80*ExportCellWidth {
		t.Fatalf("OutputWidth = %d, want %d", layout.OutputWidth, 80*ExportCellWidth)
	}
}

// painted is a recipe with a painter.
var painted = render.Recipe{Name: "painted", Painter: "painted"}

func TestResolveLayoutUsesTerminalCellsForPainters(t *testing.T) {
	video, err := ResolveLayout(InputInfo{Width: 1920, Height: 1080, FPS: 24}, Options{Recipe: painted})
	if err != nil {
		t.Fatal(err)
	}
	if video.Grid != (render.Grid{Cols: 160, Rows: 45}) || video.OutputWidth != 1280 || video.OutputHeight != 720 {
		t.Fatalf("video layout = %+v, want 160x45 cells in 1280x720", video)
	}
	text, err := ResolveLayout(InputInfo{Width: 1600, Height: 800, FPS: 24}, Options{Width: 80, Format: OutputFormat{Extension: ".ansi", Text: true}})
	if err != nil {
		t.Fatal(err)
	}
	if text.Grid != (render.Grid{Cols: 80, Rows: 20}) {
		t.Fatalf("text grid = %+v, want 80x20 so it isn't twice as tall in a terminal", text.Grid)
	}
}

// However small the film and whatever the look, there are enough characters to know a face.
func TestDefaultSizeGoesByCharacters(t *testing.T) {
	gif, video := OutputFormat{Extension: ".gif", TimeBased: true}, OutputFormat{Extension: ".mp4", TimeBased: true}
	film := InputInfo{Width: 1920, Height: 816, FPS: 24}
	small := InputInfo{Width: 320, Height: 180, FPS: 24}
	upright := InputInfo{Width: 1080, Height: 1920, FPS: 30}
	for _, c := range []struct {
		name          string
		input         InputInfo
		format        OutputFormat
		recipe        render.Recipe
		asked         int
		width, height int
		grid          render.Grid
	}{
		{"a gif", film, gif, render.Recipe{}, 0, 960, 408, render.Grid{Cols: 120, Rows: 51}},
		{"a gif of a small film", small, gif, render.Recipe{}, 0, 960, 544, render.Grid{Cols: 120, Rows: 68}},
		{"a gif of an upright film", upright, gif, render.Recipe{}, 0, 488, 872, render.Grid{Cols: 61, Rows: 109}},
		{"a wide gif", film, gif, render.Recipe{}, 1280, 1280, 544, render.Grid{Cols: 160, Rows: 68}},
		{"a painted gif", film, gif, painted, 0, 720, 312, render.Grid{Cols: 120, Rows: 26}},

		{"a video", film, video, render.Recipe{}, 0, 1280, 544, render.Grid{Cols: 160, Rows: 68}},
		{"a video of a small film", small, video, render.Recipe{}, 0, 960, 544, render.Grid{Cols: 120, Rows: 68}},
		{"a small video", small, video, render.Recipe{}, 320, 320, 184, render.Grid{Cols: 40, Rows: 23}},
		{"a video of an upright film", upright, video, render.Recipe{}, 0, 1080, 1920, render.Grid{Cols: 135, Rows: 240}},
		{"a small and very high picture", InputInfo{Width: 100, Height: 2000}, OutputFormat{Extension: ".png"}, render.Recipe{}, 0, 104, 2080, render.Grid{Cols: 13, Rows: 260}},
	} {
		l, err := ResolveLayout(c.input, Options{Format: c.format, Recipe: c.recipe, Width: c.asked})
		if err != nil {
			t.Fatal(err)
		}
		if l.OutputWidth != c.width || l.OutputHeight != c.height || l.Grid != c.grid {
			t.Errorf("%s: %+v", c.name, l)
		}
		if l.CellWidth*l.Grid.Cols != l.OutputWidth || l.CellHeight*l.Grid.Rows != l.OutputHeight {
			t.Errorf("%s: the cells don't fill the picture: %+v", c.name, l)
		}
	}
}

func TestWidthHasAnEnd(t *testing.T) {
	flat, upright := InputInfo{Width: 1920, Height: 1080}, InputInfo{Width: 1080, Height: 1920}
	for _, c := range []struct {
		input  InputInfo
		output string
		most   int
	}{
		{flat, "x.gif", 8192}, {flat, "x.mp4", 8192}, {upright, "x.mp4", 4608}, {flat, "x.png", 16384}, {upright, "x.jpg", 9216}, {flat, "x.txt", 2000},
	} {
		format, err := ResolveOutputFormat(c.output)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ResolveLayout(c.input, Options{Format: format, Width: c.most}); err != nil {
			t.Errorf("%s: %v", c.output, err)
		}
		_, err = ResolveLayout(c.input, Options{Format: format, Width: 100000})
		if want := fmt.Sprintf("--width 100000 is too wide. a %s can be up to %d here", format.Extension, c.most); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %s", c.output, err, want)
		}
	}
}

// Frames that are evenly apart in the film stay so in the gif.
func TestGIFRate(t *testing.T) {
	for film, want := range map[float64]float64{24: 12, 25: 12.5, 30: 15, 60: 15, 50: 12.5, 10: 10, 15: 15, 12: 12, 100: 100. / 7} {
		if got := gifRate(film); math.Abs(got-want) > 1e-9 {
			t.Errorf("%v frames a second become %v, want %v", film, got, want)
		}
	}
}

// Text is for a terminal, whatever it is made of, and there cells are twice as high as wide.
func TestTextFitsATerminal(t *testing.T) {
	text := OutputFormat{Extension: ".ansi", Text: true}
	film := InputInfo{Width: 1920, Height: 816}
	for _, c := range []struct {
		options Options
		want    render.Grid
	}{
		{Options{}, render.Grid{Cols: 80, Rows: 17}},
		{Options{TextCols: 160}, render.Grid{Cols: 160, Rows: 34}},
		{Options{TextCols: 160, Width: 100}, render.Grid{Cols: 100, Rows: 21}},
		{Options{Width: 160, Recipe: render.MustRecipeByName("blocks")}, render.Grid{Cols: 160, Rows: 34}},
	} {
		c.options.Format = text
		if l, err := ResolveLayout(film, c.options); err != nil || l.Grid != c.want {
			t.Errorf("%+v: %+v %v, want %+v", c.options, l.Grid, err, c.want)
		}
	}
}
