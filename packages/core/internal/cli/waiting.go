package cli

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	xterm "golang.org/x/term"

	"github.com/jass/mojify/packages/core/internal/exporter"
	"github.com/jass/mojify/packages/core/internal/vt"
)

// waiting tells somebody what they are waiting for: in one line that keeps changing and goes away at
// the end, or, in a log, in a line for every new thing.
type waiting struct {
	w     io.Writer
	width func() int // of the terminal, nil when it isn't one
	last  time.Time
	open  bool // the line is on the screen
}

func newWaiting(w io.Writer) *waiting {
	s := &waiting{w: w}
	if isTerminalWriter(w) {
		s.width = func() int {
			cols, _, err := xterm.GetSize(int(w.(*os.File).Fd()))
			if err != nil || cols <= 0 {
				return 80
			}
			return cols
		}
	}
	return s
}

// say begins with something new.
func (s *waiting) say(before, name, after string) {
	switch {
	case s.w == nil:
	case s.width == nil:
		fmt.Fprintln(s.w, before+name+after)
	default:
		// A line that reaches the edge would wrap, and then it couldn't be taken away any more.
		room := s.width() - 1
		name = shorten(name, room-columns(before)-columns(after))
		fmt.Fprint(s.w, clearLine+shorten(before+name+after, room))
		s.last, s.open = time.Now(), true
	}
}

// update says how far it is. A log doesn't need to know, and nobody reads faster than this.
func (s *waiting) update(before, name, after string) {
	if s.width != nil && time.Since(s.last) >= 100*time.Millisecond {
		s.say(before, name, after)
	}
}

func (s *waiting) clear() {
	if s.open {
		fmt.Fprint(s.w, clearLine)
		s.open = false
	}
}

const clearLine = "\x1b[2K\r"

// progress follows a download that comes in one file or in two, the picture and the sound.
type progress struct {
	total      int64 // of all files, 0 while nobody knows
	have, done int64 // of this file, and of those before it
}

const progressMark = "mojify "

// read takes a line of yt-dlp's, "mojify 1024 28594550 NA", and says whether it was one of these.
func (p *progress) read(line string) bool {
	numbers, ok := strings.CutPrefix(line, progressMark)
	if !ok {
		return false
	}
	var n [3]int64 // have, total, estimated total
	for i, field := range strings.Fields(numbers) {
		if v, err := strconv.ParseFloat(field, 64); err == nil && i < len(n) && v > 0 && v < 1<<60 {
			n[i] = int64(v)
		}
	}
	if n[0] < p.have {
		p.done += p.have
	}
	p.have = n[0]
	if all := max(n[1], n[2]); all > 0 {
		p.total = max(p.total, p.done+all)
	}
	return true
}

func (p *progress) String() string {
	have := p.done + p.have
	if p.total <= 0 {
		return ": " + exporter.FileSize(have)
	}
	return fmt.Sprintf(": %d%% of %s", min(100, have*100/p.total), exporter.FileSize(p.total))
}

// printable takes out what a title from somewhere on the internet has no business doing to a terminal.
func printable(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, s))
}

func columns(s string) (n int) {
	for _, r := range s {
		n += vt.RuneWidth(r)
	}
	return n
}

// shorten cuts a text to so many columns and shows that it did.
func shorten(s string, room int) string {
	if columns(s) <= room {
		return s
	}
	if room < 1 {
		return ""
	}
	n := 0
	for i, r := range s {
		if n += vt.RuneWidth(r); n > room-1 {
			return strings.TrimRight(s[:i], " ") + "…"
		}
	}
	return s
}
