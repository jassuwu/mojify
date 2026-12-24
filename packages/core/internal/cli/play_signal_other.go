//go:build !(darwin || linux || freebsd || netbsd || openbsd || dragonfly)

package cli

import "os"

type playSignals struct{ resized, continued chan os.Signal }

func watchSignals(end func()) *playSignals { return &playSignals{} }
func (s *playSignals) stop()               {}
