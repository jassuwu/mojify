//go:build !darwin && !linux

// Package pty runs a program in a terminal that is us.
package pty

import (
	"errors"
	"os"
	"os/exec"
)

// Size is a terminal's size in cells, and in pixels for programs that ask.
type Size struct{ Cols, Rows, Width, Height int }

var errNone = errors.New("only macos and linux have the terminals this needs")

func Start(*exec.Cmd, Size) (*os.File, error) { return nil, errNone }

func Resize(*os.File, Size) error { return errNone }
