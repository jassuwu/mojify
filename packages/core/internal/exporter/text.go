package exporter

import (
	"fmt"
	"strings"

	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/terminal"
)

const ansiReset = "\x1b[0m"

func SerializeTextFrame(frame render.CharacterFrame, format OutputFormat) (string, error) {
	if err := validateTextFrame(frame); err != nil {
		return "", err
	}

	switch format.Extension {
	case ".txt":
		return serializePlainTextFrame(frame), nil
	case ".ansi":
		return serializeANSITextFrame(frame), nil
	default:
		return "", fmt.Errorf("unsupported text format %q", format.Extension)
	}
}

func validateTextFrame(frame render.CharacterFrame) error {
	if frame.Width <= 0 || frame.Height <= 0 {
		return fmt.Errorf("invalid character frame: width=%d height=%d cells=%d", frame.Width, frame.Height, len(frame.Cells))
	}
	if len(frame.Cells) != frame.Width*frame.Height {
		return fmt.Errorf("invalid character frame: width=%d height=%d cells=%d", frame.Width, frame.Height, len(frame.Cells))
	}
	return nil
}

func serializePlainTextFrame(frame render.CharacterFrame) string {
	var b strings.Builder
	for row := 0; row < frame.Height; row++ {
		for col := 0; col < frame.Width; col++ {
			if cell := frame.Cells[row*frame.Width+col]; !cell.Cont {
				b.WriteRune(textCellRune(cell))
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func serializeANSITextFrame(frame render.CharacterFrame) string {
	var b strings.Builder
	coloured := false
	for _, cell := range frame.Cells {
		coloured = coloured || cell.HasBG
	}
	var pen terminal.Pen
	for row := 0; row < frame.Height; row++ {
		for col := 0; col < frame.Width; col++ {
			pen.Write(&b, frame.Cells[row*frame.Width+col])
		}
		// A line feed with a background set would smear it across the rest of the screen.
		if coloured || row == frame.Height-1 {
			b.WriteString(ansiReset)
			pen = terminal.Pen{}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func textCellRune(cell render.Cell) rune {
	if cell.Ch == 0 {
		return ' '
	}
	return cell.Ch
}
