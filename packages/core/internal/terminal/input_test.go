package terminal

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestInput(t *testing.T) {
	names := map[Key]string{Up: "up", Down: "down", Left: "left", Right: "right", Home: "home", End: "end", Escape: "esc", Answer: "ok"}
	tests := []struct{ name, in, want string }{
		{"letters", "q +", "'q' ' ' '+'"},
		{"ctrl-c", "\x03", "'\\x03'"},
		{"arrows", "\x1b[A\x1b[B\x1b[C\x1b[D", "up down right left"},
		{"arrows, application mode", "\x1bOA\x1bOD\x1bOH", "up left home"},
		{"shift and arrows", "\x1b[1;2A\x1b[1;5D", "shift-up left"},
		{"home, four ways", "\x1b[H\x1b[1~\x1b[7~\x1bOH", "home home home home"},
		{"an answer among keys", "a\x1b[0n\x1b[0nb", "'a' ok ok 'b'"},
		{"escape alone", "\x1b", "esc"},
		{"escape twice", "\x1b\x1b", "esc esc"},
		{"alt-q is not q", "\x1bq", ""},
		{"a late name has no space in it", "\x1bP>|ghostty 1.4.0\x1b\\j", "'j'"},
		{"a late colour", "\x1b]11;rgb:0000/0000/0000\x07k", "'k'"},
		{"late device attributes", "\x1b[?62;22;52c\x1b[>1;10;0c\x1b[?2026;2$y", ""},
		{"other keys", "\x1b[15~\x1b[3~\x1bOP", ""},
		{"utf-8", "é→", "'é' '→'"},
		{"cut utf-8", "\xe2q", "'q'"},
		{"a broken sequence", "\x1b[12\x03", "'\\x03'"},
	}
	for _, tt := range tests {
		for _, piece := range []int{1, 1000} { // all at once, and byte by byte
			var got []string
			in := NewInput(func(e Event) {
				s := names[e.Key]
				if e.Key == Rune {
					s = fmt.Sprintf("%q", e.Rune)
				}
				if e.Shift {
					s = "shift-" + s
				}
				got = append(got, s)
			})
			for s := tt.in; s != ""; {
				n := min(piece, len(s))
				in.Feed([]byte(s[:n]), time.Time{})
				s = s[n:]
			}
			in.Idle()
			if g := strings.Join(got, " "); g != tt.want {
				t.Errorf("%s: got %s, want %s", tt.name, g, tt.want)
			}
		}
	}
}
