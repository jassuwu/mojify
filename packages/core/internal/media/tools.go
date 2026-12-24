package media

import (
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	"github.com/jass/mojify/packages/core/internal/install"
)

// address is how ffmpeg says which part of it is speaking: "[mov,mp4,m4a @ 0x7be6824000] ".
var address = regexp.MustCompile(`\[[^\]]* @ 0x[0-9a-f]+\] `)

// ToolError is a program that ran and failed. Said is the line that tells most about why, or empty.
type ToolError struct {
	Tool, Said string
	Err        error
}

func (e *ToolError) Error() string {
	if e.Said == "" {
		return fmt.Sprintf("%s didn't work: %v", e.Tool, e.Err)
	}
	return e.Tool + " says: " + e.Said
}
func (e *ToolError) Unwrap() error { return e.Err }

func formatToolFailure(tool string, err error, stderr string) error {
	if isMissingExecutable(err) {
		return missingToolError(tool)
	}
	lines := strings.Split(strings.TrimSpace(address.ReplaceAllString(stderr, "")), "\n")
	return &ToolError{Tool: tool, Said: strings.TrimSpace(lines[len(lines)-1]), Err: err}
}

// Failed says what is wrong with a program that was started here and has ended with err.
func Failed(cmd *exec.Cmd, err error) error {
	said := ""
	if t, ok := cmd.Stderr.(*tail); ok {
		said = t.String()
	}
	return formatToolFailure("ffmpeg", err, said)
}

// Complained reports whether a program that was started here said anything, however it ended.
func Complained(cmd *exec.Cmd) bool {
	t, ok := cmd.Stderr.(*tail)
	return ok && t.String() != ""
}

func formatToolStartError(tool string, err error) error {
	if isMissingExecutable(err) {
		return missingToolError(tool)
	}
	return err
}

// MissingError is a program that isn't there.
type MissingError struct{ Tool string }

func (e *MissingError) Error() string {
	return e.Tool + " isn't installed: " + install.How(e.Tool)
}

func missingToolError(tool string) error { return &MissingError{tool} }

func isMissingExecutable(err error) bool {
	var execErr *exec.Error
	return errors.As(err, &execErr)
}
