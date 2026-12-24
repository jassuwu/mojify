package terminal

import (
	"io"

	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/termcaps"
)

// Presenter writes frames one after the other to a terminal of exactly their size, for tools that want
// to see or count the player's output without its pacing. What it sends is exact: the player itself
// lets differences stay that nobody sees (Encoder.SetTolerance), so it sends a little less.
type Presenter struct {
	Out io.Writer

	enc  *Encoder
	w, h int
	buf  []byte
}

// Start takes over the screen, as a player would.
func (p *Presenter) Start() error {
	_, err := io.WriteString(p.Out, EnterAltScreen+HideCursor)
	return err
}

// Present writes what makes the terminal show the frame.
func (p *Presenter) Present(frame render.CharacterFrame) error {
	switch {
	case p.enc == nil:
		p.enc = NewEncoder(Features{Colors: termcaps.TrueColor, Sync: true}, frame.Width, frame.Height)
	case frame.Width != p.w || frame.Height != p.h:
		p.enc.Resize(frame.Width, frame.Height)
	}
	p.w, p.h = frame.Width, frame.Height
	p.buf = p.enc.Encode(p.buf[:0], frame)
	if len(p.buf) == 0 {
		return nil
	}
	if _, err := p.Out.Write(p.buf); err != nil {
		p.enc.Invalidate()
		return err
	}
	return nil
}
