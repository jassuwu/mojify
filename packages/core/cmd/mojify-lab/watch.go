package main

import (
	"math"
	"slices"
	"time"

	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/vt"
	"github.com/jass/mojify/packages/core/internal/vt/tape"
)

// showing is something the terminal put on its screen, until the next one.
type showing struct {
	at     time.Duration
	screen render.CharacterFrame
	bytes  int // sent since the showing before
	frame  int // number on the clock, or -1
	whole  bool
}

// watch plays a tape to a terminal and lists what a viewer gets to see. Synchronized updates appear when
// they end. Anything else appears as it is written, half done or not; those are gathered for up to 8 ms,
// about one refresh of a fast display.
func watch(tp *tape.Tape) ([]showing, *vt.Terminal) {
	const refresh = 8 * time.Millisecond
	term := vt.New(tp.Width, tp.Height)
	var shows []showing
	var at time.Duration
	var before int64
	add := func(f render.CharacterFrame, whole bool) {
		s := showing{at: at, screen: f, bytes: int(term.Offset() - before), frame: -1, whole: whole}
		before = term.Offset()
		if n := len(shows) - 1; !whole && n >= 0 && !shows[n].whole && at-shows[n].at < refresh {
			s.at, s.bytes = shows[n].at, s.bytes+shows[n].bytes
			shows[n] = s
			return
		}
		shows = append(shows, s)
	}
	term.OnFrame = func(f render.CharacterFrame) { add(f, true) }
	for _, c := range tp.Chunks {
		if c.Kind != 'o' {
			continue
		}
		at = c.At
		_, _ = term.Write(c.Data)
		if term.Synchronized() {
			continue
		}
		if f := term.Frame(); len(shows) == 0 || !slices.EqualFunc(f.Cells, shows[len(shows)-1].screen.Cells, vt.SameLook) {
			add(f, false)
		}
	}
	term.Finish()
	return shows, term
}

// timing is how the film's frames arrived.
type timing struct {
	box    box
	found  bool
	zero   time.Duration // when the film's frame 0 was due
	first  time.Duration // when anything of the picture was first seen
	fps    float64
	card   int
	shown  []int           // indexes into the showings of the first sight of each frame
	gaps   []time.Duration // between those
	lags   []time.Duration // how late each came
	bytes  []int           // sent for each
	missed int             // frames never seen
	back   int             // times the film went backwards
	half   int             // showings whose clock couldn't be read
	others int             // showings with no new frame: status lines, repairs, redraws
}

// clock reads the frame numbers off the showings. Then it judges them by the clock on the wall.
func clock(r *reader, shows []showing, fps float64, card int) timing {
	t := timing{fps: fps, card: card}
	start := 0
	for i, s := range shows {
		if t.box, t.found = r.find(s.screen); t.found {
			start, t.first = i, s.at
			break
		}
	}
	if !t.found {
		return t
	}
	last, unread := -1, 0
	var sent int
	for i := start; i < len(shows); i++ {
		s := &shows[i]
		grey, w, h := r.see(t.box.cut(s.screen))
		s.frame = readClock(grey, w, h)
		sent += s.bytes
		switch {
		case s.frame < 0:
			unread++ // counts only if the film goes on: at the end the screen is given back
			continue
		case s.frame == last:
			t.others++
			continue
		case s.frame < last:
			t.back++
			continue
		}
		t.half += unread
		unread = 0
		if s.frame > card {
			t.bytes = append(t.bytes, sent)
			if n := len(t.shown); n > 0 && last >= card {
				t.gaps = append(t.gaps, s.at-shows[t.shown[n-1]].at)
				t.missed += s.frame - last - 1
			}
		}
		sent = 0
		if s.frame >= card {
			t.shown = append(t.shown, i)
		}
		last = s.frame
	}
	// Nobody says when frame 0 was due. The best tenth of the frames is taken to be on time.
	var due []time.Duration
	for _, i := range t.shown {
		due = append(due, shows[i].at-t.after(shows[i].frame))
	}
	if len(due) == 0 {
		return t
	}
	t.zero = quantile(due, 0.1)
	for _, d := range due {
		t.lags = append(t.lags, d-t.zero)
	}
	return t
}

// after is how long after frame 0 a frame is due.
func (t *timing) after(frame int) time.Duration {
	return time.Duration(float64(frame) / t.fps * float64(time.Second))
}

// middle is the time halfway through a frame, when a viewer should be looking at it.
func (t *timing) middle(frame int) time.Duration {
	return t.zero + time.Duration((float64(frame)+0.5)/t.fps*float64(time.Second))
}

// seen is the showing on the screen at a time, or -1 before the first.
func seen(shows []showing, at time.Duration) int {
	i, _ := slices.BinarySearchFunc(shows, at, func(s showing, at time.Duration) int {
		if s.at <= at {
			return -1
		}
		return 1
	})
	return i - 1
}

func quantile[T ~int | ~int64](v []T, q float64) T {
	if len(v) == 0 {
		return 0
	}
	s := slices.Sorted(slices.Values(v))
	return s[int(math.Round(q*float64(len(s)-1)))]
}
