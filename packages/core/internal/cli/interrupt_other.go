//go:build !(darwin || linux || freebsd || netbsd || openbsd || dragonfly)

package cli

import "os"

// DieOf ends the program the way a signal would have.
func DieOf(os.Signal, bool) { os.Exit(130) }
