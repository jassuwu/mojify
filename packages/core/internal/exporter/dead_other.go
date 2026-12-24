//go:build !(darwin || linux || freebsd || netbsd || openbsd || dragonfly)

package exporter

// isDead can't tell here, so nothing is.
func isDead(int) bool { return false }
