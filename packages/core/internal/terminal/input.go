package terminal

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Key is something typed, or something the terminal said: both arrive on the same wire.
type Key uint8

const (
	Rune Key = iota // a character, control characters included: ctrl-c is 3
	Up
	Down
	Left
	Right
	Home
	End
	Escape
	// Answer is the reply to AreYouThere.
	Answer
)

// Event is one key press or answer.
type Event struct {
	Key   Key
	Rune  rune
	Shift bool
	At    time.Time
}

// Input splits what a terminal sends into events, byte by byte. Everything that is neither a key nor
// an answer it knows is dropped: late replies to a probe must not end up as key presses.
type Input struct {
	emit func(Event)
	held []byte
	at   time.Time
}

// NewInput makes a parser that hands events to emit.
func NewInput(emit func(Event)) *Input { return &Input{emit: emit} }

const maxHeld = 4096

// Feed takes bytes as they arrive.
func (in *Input) Feed(p []byte, at time.Time) {
	in.at = at
	for _, b := range p {
		in.feed(b)
	}
}

// Waiting reports whether a sequence has begun and not ended. If nothing follows for a moment, call
// Idle: a lone escape is the escape key.
func (in *Input) Waiting() bool { return len(in.held) > 0 }

// Idle gives up on an unfinished sequence.
func (in *Input) Idle() {
	if len(in.held) == 1 && in.held[0] == 0x1B {
		in.key(Escape, false)
	}
	in.held = in.held[:0]
}

func (in *Input) key(k Key, shift bool) { in.emit(Event{Key: k, Shift: shift, At: in.at}) }

func (in *Input) feed(b byte) {
	h := in.held
	if len(h) == 0 {
		switch {
		case b == 0x1B || b >= 0x80:
			in.held = append(h, b)
		default:
			in.emit(Event{Rune: rune(b), At: in.at})
		}
		return
	}
	if len(h) >= maxHeld {
		in.held = h[:0]
		return
	}
	if h[0] != 0x1B { // utf-8
		if b < 0x80 || b >= 0xC0 { // cut short
			in.held = h[:0]
			in.feed(b)
			return
		}
		h = append(h, b)
		in.held = h
		if utf8.FullRune(h) {
			r, _ := utf8.DecodeRune(h)
			in.held = h[:0]
			in.emit(Event{Rune: r, At: in.at})
		}
		return
	}
	if len(h) == 1 {
		switch b {
		case '[', 'O', 'P', ']', '_', '^', 'X':
			in.held = append(h, b)
		case 0x1B: // escape, then something new
			in.key(Escape, false)
		default: // alt and a key: not one of ours
			in.held = h[:0]
		}
		return
	}
	switch h[1] {
	case '[':
		switch {
		case b >= 0x40 && b <= 0x7E:
			in.held = h[:0]
			in.csi(string(h[2:]), b)
		case b >= 0x20:
			in.held = append(h, b)
		default:
			in.held = h[:0]
			in.feed(b)
		}
	case 'O':
		in.held = h[:0]
		in.csi("", b)
	default: // a string, up to BEL or ESC \
		last := h[len(h)-1]
		if b == 0x07 || b == '\\' && last == 0x1B && len(h) > 2 {
			in.held = h[:0]
			return
		}
		in.held = append(h, b)
	}
}

func (in *Input) csi(params string, final byte) {
	first, mod, _ := strings.Cut(params, ";")
	mod, _, _ = strings.Cut(mod, ":")
	shift := mod == "2" || mod == "4" || mod == "6"
	switch final {
	case 'A':
		in.key(Up, shift)
	case 'B':
		in.key(Down, shift)
	case 'C':
		in.key(Right, shift)
	case 'D':
		in.key(Left, shift)
	case 'H':
		in.key(Home, shift)
	case 'F':
		in.key(End, shift)
	case '~':
		switch first {
		case "1", "7":
			in.key(Home, shift)
		case "4", "8":
			in.key(End, shift)
		}
	case 'n':
		if params == "0" || params == "3" { // ready, or "malfunction", which is an answer too
			in.key(Answer, false)
		}
	}
}
