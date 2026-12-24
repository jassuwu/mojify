package terminal

import "errors"

// ErrAborted is what Write returns when Abort or Stop cut it short.
var ErrAborted = errors.New("terminal output aborted")

const (
	enterFilm = EnterAltScreen + HideCursor + disableWrap + clearScreen
	leaveFilm = EndSynchronizedUpdate + Reset + enableWrap + ShowCursor + ExitAltScreen
)
