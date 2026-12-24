package render

// Painter turns decoded frames into character frames, in order. Unlike Renderer it may remember what
// it drew before, so one Painter belongs to one run of video and frames must arrive in sequence.
type Painter interface {
	// SampleSize is the size, in pixels, Paint wants frames for this grid to be decoded at: the whole
	// picture squeezed into exactly that size. 0, 0 means any size will do.
	SampleSize(grid Grid) (width, height int)
	// Paint draws the next frame. The cells it returns belong to the caller.
	Paint(frame RGBFrame, grid Grid) CharacterFrame
	// Reset forgets earlier frames. Call it after a seek or when the grid changes.
	Reset()
}
