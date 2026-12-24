package terminal

import (
	"strconv"

	"github.com/jass/mojify/packages/core/internal/render"
)

type byteStringWriter interface {
	WriteString(string) (int, error)
	WriteByte(byte) error
	WriteRune(rune) (int, error)
}

// Pen writes cells and remembers the terminal's current colours, so each change is sent only once.
// The zero Pen matches a terminal that has just been reset.
type Pen struct {
	fg, bg       [4]uint8 // red, green, blue and 0, or a palette number, two zeros and 1
	hasFG, hasBG bool
	bold         bool
}

// Write sends one cell. Covered cells (Cont) send nothing: the wide character before them did.
func (p *Pen) Write(b byteStringWriter, cell render.Cell) {
	if cell.Cont {
		return
	}
	p.style(b, cell)
	if cell.Ch == 0 {
		_ = b.WriteByte(' ')
		return
	}
	_, _ = b.WriteRune(cell.Ch)
}

func (p *Pen) style(b byteStringWriter, cell render.Cell) {
	fg, bg := [4]uint8{cell.R, cell.G, cell.B}, [4]uint8{cell.BR, cell.BG, cell.BB}
	if cell.Indexed {
		fg, bg = [4]uint8{cell.FI, 0, 0, 1}, [4]uint8{cell.BI, 0, 0, 1}
	}
	fgChange := cell.HasColor != p.hasFG || cell.HasColor && fg != p.fg
	bgChange := cell.HasBG != p.hasBG || cell.HasBG && bg != p.bg
	boldChange := cell.Bold != p.bold
	if !fgChange && !bgChange && !boldChange {
		return
	}

	var buf [48]byte
	out := append(buf[:0], "\x1b["...)
	sep := false
	add := func(s string) {
		if sep {
			out = append(out, ';')
		}
		out = append(out, s...)
		sep = true
	}
	number := func(v uint8) { out = strconv.AppendUint(out, uint64(v), 10) }
	// base is 30 for the foreground and 40 for the background.
	colour := func(base uint8, c [4]uint8) {
		add("")
		switch {
		case c[3] == 0:
			number(base + 8)
			out = append(out, ";2"...)
			for _, v := range c[:3] {
				out = append(out, ';')
				number(v)
			}
		case c[0] < 8:
			number(base + c[0])
		case c[0] < 16:
			number(base + 60 + c[0] - 8)
		default:
			number(base + 8)
			out = append(out, ";5;"...)
			number(c[0])
		}
	}
	if boldChange {
		if cell.Bold {
			add("1")
		} else {
			add("22")
		}
		p.bold = cell.Bold
	}
	if fgChange {
		// The Linux console makes 90 to 97 out of 30 to 37 and bold, and stays bold afterwards.
		if p.hasFG && bright(p.fg) && !(cell.HasColor && bright(fg)) && !cell.Bold {
			add("22")
		}
		if cell.HasColor {
			colour(30, fg)
		} else {
			add("39")
		}
		p.hasFG, p.fg = cell.HasColor, fg
	}
	if bgChange {
		if cell.HasBG {
			colour(40, bg)
		} else {
			add("49")
		}
		p.hasBG, p.bg = cell.HasBG, bg
	}
	out = append(out, 'm')
	_, _ = b.WriteString(string(out))
}

// bright reports whether c is one of the palette's second eight.
func bright(c [4]uint8) bool { return c[3] == 1 && c[0] >= 8 && c[0] < 16 }
