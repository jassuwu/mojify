package terminal

const (
	EnterAltScreen          = "\x1b[?1049h"
	ExitAltScreen           = "\x1b[?1049l"
	HideCursor              = "\x1b[?25l"
	ShowCursor              = "\x1b[?25h"
	BeginSynchronizedUpdate = "\x1b[?2026h"
	EndSynchronizedUpdate   = "\x1b[?2026l"
	Reset                   = "\x1b[0m"

	// Without wrapping, a row that is suddenly too long for a shrinking window stays on its line
	// instead of pushing the rest of the picture down.
	disableWrap = "\x1b[?7l"
	enableWrap  = "\x1b[?7h"

	clearScreen = "\x1b[m\x1b[H\x1b[2J"

	// AreYouThere asks for the status report every terminal since the VT100 answers with CSI 0 n. The
	// answer comes once everything before it has been read, so it says how far the terminal has got.
	AreYouThere = "\x1b[5n"
)
