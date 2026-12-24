package fonts

import (
	_ "embed"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
)

//go:embed Mx437_IBM_BIOS.ttf
var mx437IBMBIOS []byte

//go:embed JetBrainsMonoNL-Regular.ttf
var jetBrainsMono []byte

var (
	mx437Once sync.Once
	mx437Font *opentype.Font
	mx437Err  error
)

func DefaultFace() (font.Face, error) {
	mx437Once.Do(func() {
		mx437Font, mx437Err = opentype.Parse(mx437IBMBIOS)
	})
	if mx437Err != nil {
		return nil, mx437Err
	}
	return opentype.NewFace(mx437Font, &opentype.FaceOptions{
		Size:    8,
		DPI:     72,
		Hinting: font.HintingFull,
	})
}

// LettersTTF is the font file for recipes drawn by a painter. Their cells are 8x16, half of which the
// 8x8 letters of the default font leave empty, and they count on a letter having the size and the
// ink it has in a terminal's font.
func LettersTTF() []byte { return jetBrainsMono }

// DefaultTTF is the bundled export font's file.
func DefaultTTF() []byte { return mx437IBMBIOS }
