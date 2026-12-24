package vt

// XtermPalette is the 256 colours most terminals start from. The first sixteen are the user's to
// change, and most themes do; the cube and the greys are the same everywhere.
func XtermPalette() (p [256][3]uint8) {
	copy(p[:], [][3]uint8{
		{0, 0, 0}, {205, 0, 0}, {0, 205, 0}, {205, 205, 0}, {0, 0, 238}, {205, 0, 205}, {0, 205, 205}, {229, 229, 229},
		{127, 127, 127}, {255, 0, 0}, {0, 255, 0}, {255, 255, 0}, {92, 92, 255}, {255, 0, 255}, {0, 255, 255}, {255, 255, 255},
	})
	level := func(i int) uint8 {
		if i == 0 {
			return 0
		}
		return uint8(55 + 40*i)
	}
	for i := 0; i < 216; i++ {
		p[16+i] = [3]uint8{level(i / 36), level(i / 6 % 6), level(i % 6)}
	}
	for i := 0; i < 24; i++ {
		g := uint8(8 + 10*i)
		p[232+i] = [3]uint8{g, g, g}
	}
	return p
}
