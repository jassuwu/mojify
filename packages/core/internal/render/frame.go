package render

type RGBFrame struct {
	Width  int
	Height int
	Data   []byte
}

// Cell is one character cell of the terminal.
type Cell struct {
	Ch       rune
	HasColor bool
	R, G, B  uint8

	// HasBG paints the cell behind the character. Without it the terminal's own background shows.
	HasBG      bool
	BR, BG, BB uint8

	// Indexed asks for the colours by their number in the terminal's palette, FI in front and BI
	// behind, instead of by value. R, G, B and BR, BG, BB then say what those numbers are expected to
	// look like, for exports and the lab. HasColor and HasBG still say whether there is a colour at all.
	Indexed bool
	FI, BI  uint8

	// Bold asks for the heavy weight of the font.
	Bold bool

	// Wide marks a character two columns wide, such as an emoji. The cell to its right must have
	// Cont set: it is covered, holds nothing and is never written.
	Wide bool
	Cont bool
}

type CharacterFrame struct {
	Width  int
	Height int
	Cells  []Cell
}

func NewRGBFrame(width int, height int, data []byte) RGBFrame {
	return RGBFrame{Width: width, Height: height, Data: data}
}

func (f RGBFrame) RGBAt(x int, y int) (uint8, uint8, uint8) {
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if x >= f.Width {
		x = f.Width - 1
	}
	if y >= f.Height {
		y = f.Height - 1
	}
	offset := (y*f.Width + x) * 3
	return f.Data[offset], f.Data[offset+1], f.Data[offset+2]
}
