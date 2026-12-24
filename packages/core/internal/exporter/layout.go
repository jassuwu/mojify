package exporter

import (
	"fmt"
	"math"
	"time"

	"github.com/jass/mojify/packages/core/internal/render"
)

const ExportCellWidth = 8
const ExportCellHeight = 8
const DefaultExportMaxWidth = 1280

// A gif has to be small enough to send, so it gets fewer frames unless somebody asks for more, and
// characters as small as the look can bear. A film held upright would make it three times as large, so
// that one is made less wide.
const (
	mostGIFRate   = 15
	mostGIFHeight = 864
)

// mostGrownHeight is how high a small picture gets at most when it is made larger for its characters.
const mostGrownHeight = 1920

// defaultTextCols is for text exports when there is no terminal to fit them to.
const defaultTextCols = 80

// Recipes with a painter are exported as a terminal shows them, in cells twice as high as wide, and so
// is all text. The older recipes keep the square cells of the export font they were made for.
const terminalCellHeight = 16

// enough is how many columns a look needs before a face is a face, and how wide its characters have to be
// for somebody to see in a gif what they are.
func enough(recipe render.Recipe) (cols, narrow int) {
	if recipe.Painter == "" {
		return 120, ExportCellWidth
	}
	return 120, 6 // letters can still be read
}

func cellSize(options Options, width int) (w, h int) {
	recipe := recipeOrDefault(options.Recipe)
	if recipe.Painter == "" && !options.Format.Text {
		return ExportCellWidth, ExportCellHeight
	}
	if cols, narrow := enough(recipe); options.Format.Extension == ".gif" && width < cols*ExportCellWidth {
		return narrow, narrow * 2
	}
	return ExportCellWidth, terminalCellHeight
}

// defaultWidth is how many pixels wide an export gets when nobody says. It goes by the characters: there
// have to be enough of them, however small the film is.
func defaultWidth(input InputInfo, options Options) int {
	upright := func(height int) int { return height * input.Width / input.Height }
	cols, narrow := enough(recipeOrDefault(options.Recipe))
	if options.Format.Extension == ".gif" {
		return max(1, min(cols*narrow, upright(mostGIFHeight)))
	}
	width := min(input.Width, DefaultExportMaxWidth)
	return max(width, min(cols*ExportCellWidth, upright(mostGrownHeight)))
}

// mostWidth is as far as --width goes: 8192 pixels for what moves, which takes two gigabytes of memory
// and which players know as 8K, 16384 for a single picture, as wide or as high, and 2000 columns of text.
func mostWidth(input InputInfo, options Options) int {
	if options.Format.Text {
		return 2000
	}
	most := 16384
	if options.Format.TimeBased {
		most = 8192
	}
	if input.Height > input.Width {
		most = most * input.Width / input.Height
	}
	return max(1, most/ExportCellWidth) * ExportCellWidth
}

// gifRate is the most frames a second that a gif gets of a film: every one, every second, every third…
// so that they stay evenly apart.
func gifRate(film float64) float64 {
	n := math.Ceil(film/mostGIFRate - 0.01)
	return film / max(1, n)
}

type Options struct {
	Width               int
	FPS                 float64
	Bitrate             string
	Overwrite           bool
	ProgressInteractive bool
	ProgressClock       func() time.Time
	Stats               bool
	AllStats            bool
	Workers             int
	MetricsClock        func() time.Time
	InputLabel          string
	HasAt               bool
	AtSeconds           float64
	HasDuration         bool
	DurationSeconds     float64
	TextCols            int // the terminal's width, for text exports that don't ask for one
	Format              OutputFormat
	Recipe              render.Recipe
}

type InputInfo struct {
	Width  int
	Height int
	FPS    float64
}

type Layout struct {
	OutputWidth  int
	OutputHeight int
	CellWidth    int
	CellHeight   int
	Grid         render.Grid
	FPS          float64
}

func ResolveLayout(input InputInfo, options Options) (Layout, error) {
	if input.Width <= 0 {
		return Layout{}, fmt.Errorf("input width must be positive, got %d", input.Width)
	}
	if input.Height <= 0 {
		return Layout{}, fmt.Errorf("input height must be positive, got %d", input.Height)
	}
	if options.Width < 0 {
		return Layout{}, fmt.Errorf("export width must be non-negative, got %d", options.Width)
	}
	if options.FPS < 0 {
		return Layout{}, fmt.Errorf("export FPS must be non-negative, got %v", options.FPS)
	}

	if most := mostWidth(input, options); options.Width > most {
		return Layout{}, fmt.Errorf("--width %d is too wide. a %s can be up to %d here", options.Width, options.Format.Extension, most)
	}

	fps := input.FPS
	if fps <= 0 {
		fps = 24
	}
	if options.FPS > 0 {
		fps = options.FPS
	}

	if options.Format.Text {
		cols := options.Width
		if cols == 0 {
			cols = options.TextCols
		}
		if cols <= 0 {
			cols = defaultTextCols
		}
		_, cellH := cellSize(options, 0)
		outputWidth := cols * ExportCellWidth
		derivedRows := int(math.Round(float64(cols*ExportCellWidth) * float64(input.Height) / float64(input.Width*cellH)))
		rows := max(derivedRows, 1)
		return Layout{
			OutputWidth:  outputWidth,
			OutputHeight: rows * cellH,
			CellWidth:    ExportCellWidth,
			CellHeight:   cellH,
			Grid: render.Grid{
				Cols: cols,
				Rows: rows,
			},
			FPS: fps,
		}, nil
	}

	width := options.Width
	if width == 0 {
		width = defaultWidth(input, options)
	}
	cellW, cellH := cellSize(options, width)
	outputWidth := alignUp(width, cellW)
	derivedHeight := int(math.Round(float64(outputWidth) * float64(input.Height) / float64(input.Width)))
	outputHeight := alignUp(max(derivedHeight, 1), cellH)
	if cellH != ExportCellHeight {
		// Rounding up to whole tall cells would stretch the picture; take the nearest row instead.
		outputHeight = max(1, (derivedHeight+cellH/2)/cellH) * cellH
	}

	return Layout{
		OutputWidth:  outputWidth,
		OutputHeight: outputHeight,
		CellWidth:    cellW,
		CellHeight:   cellH,
		Grid: render.Grid{
			Cols: outputWidth / cellW,
			Rows: outputHeight / cellH,
		},
		FPS: fps,
	}, nil
}

func alignUp(value int, multiple int) int {
	if value <= 0 {
		return multiple
	}
	remainder := value % multiple
	if remainder == 0 {
		return value
	}
	return value + multiple - remainder
}
