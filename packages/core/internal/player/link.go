package player

import (
	"math"
	"time"

	"github.com/jass/mojify/packages/core/internal/playback"
)

// link is what is on its way to the terminal and what the terminal said about it. Every frame ends
// with a question that any terminal answers once it has got that far.
type link struct {
	flights []flight
	heard   bool // it has answered at least once
	drew    bool // and to a frame
	silent  bool // it doesn't answer (any more)
	losses  int
	deaf    time.Time // answers up to here belong to questions given up on

	base    float64   // seconds a question takes there and back when nothing else is going on
	pings   []float64 // the last few
	delay   float64   // seconds from sending a frame to its being drawn, smoothed
	prevAck time.Time
	pinged  time.Time
}

type flight struct {
	n       int // bytes; 0 for a bare question
	pts     float64
	level   playback.Level
	sent    time.Time
	written time.Time
	redraw  bool // sent at once, not when a frame is due
	whole   bool // another size than the picture before, so all of it was drawn
	film    bool // a frame of the film that wasn't on the screen before
	mute    bool // it asks nothing, so nobody waits for its answer
}

const (
	answerLimit = 1500 * time.Millisecond
	maxLosses   = 3
)

// asking reports whether the next frame should carry a question.
func (l *link) asking(now time.Time) bool { return !l.silent && !now.Before(l.deaf) }

// room reports whether another frame may be sent: two are drawn or on their way, no more, plus what
// fits on a long line. interval is the time between frames.
func (l *link) room(now time.Time, interval float64) bool {
	if l.silent {
		return true // then only the pipe itself holds us back
	}
	if !l.drew && len(l.flights) > 0 {
		return !now.Before(l.first())
	}
	if !l.heard {
		return true
	}
	frames := 0
	for _, f := range l.flights {
		if f.n > 0 {
			frames++
		}
	}
	return frames < 2+min(30, int(l.base/interval))
}

// first is until when to wait for the answer to the very first frame, which says how large the second
// may be. A terminal that hasn't said a thing yet may be one that never does; it gets a moment, once.
func (l *link) first() time.Time {
	if l.drew || l.silent || l.losses > 0 {
		return time.Time{}
	}
	for _, f := range l.flights {
		if f.n > 0 && !f.written.IsZero() {
			if l.heard {
				return f.written.Add(time.Second)
			}
			return f.written.Add(150 * time.Millisecond)
		}
	}
	return time.Time{}
}

func (l *link) sent(f flight) { l.flights = append(l.flights, f) }

func (l *link) wrote(now time.Time) {
	if n := len(l.flights); n > 0 && l.flights[n-1].written.IsZero() {
		l.flights[n-1].written = now
	}
}

// answered matches an answer to the oldest question. busy is how long that frame kept the terminal busy.
func (l *link) answered(now time.Time) (f flight, busy time.Duration, ok bool) {
	if now.Before(l.deaf) || len(l.flights) == 0 {
		return f, 0, false
	}
	f = l.flights[0]
	l.flights = append(l.flights[:0], l.flights[1:]...)
	l.heard, l.silent, l.losses = true, false, 0
	trip := now.Sub(f.sent).Seconds()
	if f.n == 0 {
		if l.pings = append(l.pings, trip); len(l.pings) > 4 {
			l.pings = l.pings[1:]
		}
		l.base = trip
		for _, p := range l.pings {
			l.base = min(l.base, p)
		}
	} else {
		l.drew = true
		l.base = min(l.base, trip)
		if l.delay == 0 {
			l.delay = trip
		}
		l.delay += (trip - l.delay) * 0.1
	}
	began := f.sent.Add(time.Duration(l.base * float64(time.Second)))
	if l.prevAck.After(began) {
		began = l.prevAck
	}
	l.prevAck = now
	return f, max(0, now.Sub(began)), true
}

// expire gives up on questions nobody answered.
func (l *link) expire(now time.Time) {
	if len(l.flights) == 0 || l.flights[0].written.IsZero() || now.Sub(l.flights[0].written) < answerLimit {
		return
	}
	l.flights = l.flights[:0]
	l.deaf = now.Add(300 * time.Millisecond)
	if l.losses++; l.losses >= maxLosses {
		l.silent = true
	}
}

// wantsPing reports whether it is time for a bare question: to know the line's own delay, or to find
// out whether a terminal that fell silent is back.
func (l *link) wantsPing(now time.Time) bool {
	every := 3 * time.Second
	if len(l.pings) < 2 && !l.silent {
		every = 200 * time.Millisecond
	}
	return len(l.flights) == 0 && !now.Before(l.deaf) && now.Sub(l.pinged) >= every && (l.heard || !l.silent)
}

// lead is how long before its time a frame has to leave, in seconds.
func (l *link) lead() float64 { return math.Max(0, math.Min(l.delay-0.002, 0.06)) }
