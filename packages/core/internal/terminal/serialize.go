package terminal

import (
	"fmt"

	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/termcaps"
)

// SerializeFrame is one frame as bytes for an empty 24-bit terminal of exactly its size.
func SerializeFrame(frame render.CharacterFrame) string {
	e := NewEncoder(Features{Colors: termcaps.TrueColor}, frame.Width, frame.Height)
	return string(e.Encode(nil, frame))
}

// SerializeFramePatch is what has to be sent to get from one frame to the next, for measuring.
// Playing a film takes an Encoder, which remembers.
func SerializeFramePatch(previous, current render.CharacterFrame) (string, error) {
	if previous.Width != current.Width || previous.Height != current.Height {
		return "", fmt.Errorf("frames differ in size: %dx%d and %dx%d", previous.Width, previous.Height, current.Width, current.Height)
	}
	e := NewEncoder(Features{Colors: termcaps.TrueColor}, current.Width, current.Height)
	e.Encode(nil, previous)
	return string(e.Encode(nil, current)), nil
}
