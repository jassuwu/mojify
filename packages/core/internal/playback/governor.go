package playback

import (
	"fmt"
	"math"
	"math/bits"
	"time"
)

// Level is how much of the film is sent.
type Level struct {
	Every int     // one frame in so many
	Calm  float64 // 0 to 1: how much a cell may differ before it is sent again
	Scale float64 // share of the window's width and height
	Block int     // a character is drawn by so many by so many cells
}

func (l Level) String() string {
	s := fmt.Sprintf("1 frame in %d, calm %.1f, size %.0f%%", l.Every, l.Calm, l.Scale*100)
	if l.Block > 1 {
		s += fmt.Sprintf(", blocks of %d", l.Block)
	}
	return s
}

// Coarse levels can be seen to be worse: the picture is blocky or small.
func (l Level) Coarse() bool { return l.Block > 1 || l.Scale < 1 }

// cells is the share of the window's cells that are painted, each with colours of its own.
func (l Level) cells() float64 { return l.Scale * l.Scale / float64(l.Block*l.Block) }

// Governor finds the best level the terminal can keep up with. Every frame tells it how many bytes
// were sent and how long the terminal took to draw them; from that it knows what each level would
// cost. It goes down as soon as the terminal falls behind and comes back carefully.
type Governor struct {
	frame  float64 // seconds between the film's frames
	ladder []Level
	at     int
	level  Level // the ladder's, or a little better
	last   Level // that fills the window

	sent     float64 // bytes and seconds of the last few frames: together the terminal's speed
	busy     float64
	most     float64 // bytes a frame may have, 0 for any number
	crowded  bool
	share    float64
	bytes    float64 // a frame's size, had it been sent at the best level
	paint    float64 // seconds to paint a frame, at full size
	samples  int     // since the last change
	slow     uint8   // which of the last frames took too long, the newest in the lowest bit
	painting float64 // seconds the frame on its way took to paint
	painted  int     // since the painter was new
	drawn    int

	changed  time.Time
	easy     time.Time // since when a better level looks affordable
	rose     time.Time
	patience time.Duration
	why      string
	line     bool // it's the terminal, or the way there, that is slow
}

const (
	tooMuch = 0.9 // share of the time between frames that may be spent before going down
	aimFor  = 0.7 // and what to come down to, since a frame can be twice the size of the last

	// The same for the last level that fills the window, and for those that don't. A frame too few is
	// better than a small one.
	lastTooMuch  = 1.3
	lastAimFor   = 1.0
	smallTooMuch = 1.1
	smallAimFor  = 0.85

	paintTooMuch = 0.95 // painting takes about the same time for every frame
	paintAimFor  = 0.8

	fullTooMuch = 0.95 // here the time doesn't matter, only whether it fits
	fullAimFor  = 0.8
)

// NewGovernor makes one for a film of the given frame rate.
func NewGovernor(rate float64) *Governor {
	if rate <= 0 {
		rate = 25
	}
	// The first step back up comes soon: whatever the start was slow with is over by then.
	g := &Governor{frame: 1 / rate, patience: 600 * time.Millisecond}
	add := func(every int, calm, scale float64, block int) {
		g.ladder = append(g.ladder, Level{every, calm, scale, block})
	}
	// Colours a little off are seen less than a film that stutters, so the picture gives way first,
	// then the rate, evenly, then the picture again, and the size last. Blocks of 2 cost less than three
	// quarters of the size, and faces keep their eyes. In blocks of 3 they don't: they cost as much as
	// blocks of 2 at three quarters of the size, which look better.
	add(1, 0, 1, 1)
	add(1, 0.3, 1, 1)
	every := 1
	if rate > 36 { // half of 60 is still fluid
		every = 2
		add(every, 0.3, 1, 1)
	}
	add(every, 0.6, 1, 1)
	add(every, 1, 1, 1)
	for rate/float64(every+1) >= 11.5 {
		every++
		add(every, 1, 1, 1)
	}
	add(every, 1, 1, 2) // below 12 a second it's a slide show, so a coarser picture comes before that
	for rate/float64(every+1) >= 7.4 {
		every++
		add(every, 1, 1, 2)
	}
	g.last = g.ladder[len(g.ladder)-1]
	add(every, 1, 0.75, 2)
	add(every, 1, 0.55, 2)
	g.level = g.ladder[0]
	return g
}

// Level is the current one.
func (g *Governor) Level() Level { return g.level }

// Why says what the last change was about, for --stats.
func (g *Governor) Why() string { return g.why }

// SlowLine reports whether the way to the terminal made the level what it is, and not the painter.
func (g *Governor) SlowLine() bool { return g.line }

// weight is a level's bytes per frame relative to the best one, as measured on the lab's clips.
func weight(l Level) float64 {
	calm := 1.0
	switch {
	case l.Calm > 0.8:
		calm = 0.22
	case l.Calm > 0.5:
		calm = 0.37
	case l.Calm > 0:
		calm = 0.6
	}
	if l.Block > 1 {
		calm *= 0.46 * 4 // a quarter of the colours, but as many characters
	}
	return calm * l.cells() * math.Pow(float64(l.Every), 0.3) // more has changed after a longer gap
}

// load is the share of the time between frames that a level would keep the terminal and us busy.
func (g *Governor) load(l Level) (line, paint float64) {
	d := g.frame * float64(l.Every)
	return g.bytes * weight(l) * g.perByte() / d, g.paint * l.cells() / d
}

// full is the share of the room for a frame that one of this level takes.
func (g *Governor) full(l Level) float64 {
	if g.most <= 0 {
		return 0
	}
	return g.bytes * weight(l) / g.most
}

// Limit sets how many bytes a frame may have, for whoever has to hold all of it at once.
func (g *Governor) Limit(bytes int) { g.most = float64(bytes) }

func (g *Governor) behind() bool {
	line, paint := g.load(g.Level())
	most, _ := g.room(g.level)
	return line > most || paint > paintTooMuch || g.full(g.level) > fullTooMuch
}

// room is how busy a level may keep the line, and how busy it may be expected to when it is chosen.
func (g *Governor) room(l Level) (most, aim float64) {
	switch {
	case l == g.last:
		return lastTooMuch, lastAimFor
	case l.Scale < 1:
		return smallTooMuch, smallAimFor
	}
	return tooMuch, aimFor
}

func (g *Governor) fits(l Level) bool {
	line, paint := g.load(l)
	_, aim := g.room(l)
	return line <= aim && paint <= paintAimFor && g.full(l) <= fullAimFor
}

// early is for how many frames better news counts for more. Whatever is new is slow at first: a
// painter fills its tables, a terminal its fonts. Without this the first frame is remembered for a second.
const early = 12

// weigh is the share the n-th measurement gets in the average.
func weigh(n int, better bool) float64 {
	switch {
	case n == 0:
		return 1
	case n < early && better:
		return 0.5
	}
	return 0.15
}

// Painted reports how long a frame took to make.
func (g *Governor) Painted(d time.Duration) {
	v := d.Seconds() / g.Level().cells()
	g.paint += (v - g.paint) * weigh(g.painted, v < g.paint)
	g.painted++
	g.painting = max(g.painting, d.Seconds())
}

// Repainted says that another painter is at work from now on.
func (g *Governor) Repainted() { g.painted, g.samples = 0, 0 }

// Drawn reports that the terminal has drawn a frame of n bytes, and for how long that kept it busy. l
// is the level it was sent at: after a change there are still frames of the old one on their way, and
// taken for new ones they would look like the change hadn't helped.
// Pictures that were drawn from scratch don't belong here: they say nothing about the film.
func (g *Governor) Drawn(n int, busy time.Duration, l Level) {
	v := float64(n) / weight(l)
	if l == g.level {
		g.bytes += (v - g.bytes) * weigh(g.samples, false)
		g.samples++
	}
	// Bytes and time are averaged apart, so that large frames count for more. A small one is mostly
	// waiting for somebody to wake up.
	share := weigh(g.drawn, busy.Seconds()*g.sent < g.busy*float64(n))
	g.sent += (float64(n) - g.sent) * share
	g.busy += (busy.Seconds() - g.busy) * share
	g.drawn++
	if l != g.level {
		return
	}
	g.slow <<= 1
	most, _ := g.room(g.level)
	if max(busy.Seconds(), g.painting) > most*g.frame*float64(g.level.Every) || g.most > 0 && float64(n) > fullTooMuch*g.most {
		g.slow |= 1
	}
	g.painting = 0
}

// trouble reports whether two of the last three frames took too long. An average alone would let one
// hiccup of a busy machine cost the picture seconds of detail.
func (g *Governor) trouble() bool { return bits.OnesCount8(g.slow&7) >= 2 }

// perByte is how many seconds the terminal needs for a byte.
func (g *Governor) perByte() float64 {
	if g.sent < 256 {
		return 0 // too little to tell
	}
	return g.busy / g.sent
}

// First reports the picture the film begins with. If that took the terminal very long, the second
// shouldn't be just as large: on a slow line the two together are seconds. But this one frame may
// have been unlucky, with everything still starting up, so it doesn't decide more than that.
func (g *Governor) First(now time.Time, n int, busy time.Duration) {
	if g.samples > 0 || g.at > 0 || busy.Seconds() < 5*g.frame {
		return
	}
	for g.at < len(g.ladder)-1 && g.ladder[g.at].Calm < 0.6 {
		g.at++
	}
	g.why, g.line = fmt.Sprintf("the first picture took %.0f ms", busy.Seconds()*1000), true
	g.changed, g.level = now, g.ladder[g.at]
}

// Crowded reports that somebody between here and the glass is throwing output away and lets only this
// share of it through. The terminal's answers don't tell, because it isn't the terminal that gives them.
func (g *Governor) Crowded(share float64) { g.share, g.crowded = share, true }

// Careful starts a step down, for a line that is likely to be slow.
func (g *Governor) Careful() { g.at = 1; g.level = g.ladder[1] }

// Decide moves to a better or a worse level if it is time to, and reports whether it did.
func (g *Governor) Decide(now time.Time) bool {
	if g.changed.IsZero() {
		g.changed = now
	}
	settled := g.samples >= 3 && now.Sub(g.changed) >= 200*time.Millisecond
	line, _ := g.load(g.Level())
	hopeless := g.samples >= 2 && line > 2.5 || line > 8 // on a very slow line three frames are seconds
	if (settled && g.trouble() || hopeless) && g.behind() && g.at < len(g.ladder)-1 {
		_, paint := g.load(g.Level())
		g.line = line > tooMuch || paint <= paintTooMuch
		g.why = fmt.Sprintf("too slow: terminal %.0f%%, painting %.0f%% of the time there is", line*100, paint*100)
		if full := g.full(g.level); full > fullTooMuch && line <= tooMuch && paint <= paintTooMuch {
			g.why = fmt.Sprintf("too large: frames of %.0f KB, room for %.0f", full*g.most/1000, g.most/1000)
		}
		g.regret(now)
		g.at++
		for g.at < len(g.ladder)-1 && !g.fits(g.ladder[g.at]) {
			g.at++
		}
		g.moved(now)
		return true
	}
	if g.crowded {
		g.crowded = false
		g.easy = time.Time{}
		if g.at < len(g.ladder)-1 && now.Sub(g.changed) >= 500*time.Millisecond {
			g.regret(now)
			g.patience = max(g.patience, 5*time.Second)
			g.why, g.line = fmt.Sprintf("only %.0f%% got through", g.share*100), true
			perSecond := func(l Level) float64 { return weight(l) / float64(l.Every) }
			fine := 0.9 * g.share * perSecond(g.Level())
			for g.at++; g.at < len(g.ladder)-1 && perSecond(g.ladder[g.at]) > fine; g.at++ {
			}
			g.moved(now)
			g.level = g.ladder[g.at]
			return true
		}
	}
	best := g.at
	for best > 0 && settled && g.fits(g.ladder[best-1]) {
		best--
	}
	if best == g.at && settled && best > 0 && line < 0.4 {
		// It should be too much, but there is so much room here that the guess may be wrong.
		if more, paint := g.load(g.ladder[best-1]); more < 1 && paint < paintAimFor && g.full(g.ladder[best-1]) < fullTooMuch {
			best--
		}
	}
	if best == g.at {
		g.easy = time.Time{}
		return false
	}
	if g.easy.IsZero() {
		g.easy = now
	}
	if now.Sub(g.easy) < g.patience {
		return false
	}
	g.at = best
	g.why = fmt.Sprintf("room: terminal %.0f%%", line*100)
	g.moved(now)
	g.rose, g.patience = now, max(g.patience, 2*time.Second)
	return true
}

// regret waits longer before the next try if the last one was too hopeful.
func (g *Governor) regret(now time.Time) {
	if !g.rose.IsZero() && now.Sub(g.rose) < 5*time.Second {
		g.patience = min(2*g.patience, time.Minute)
	}
}

func (g *Governor) moved(now time.Time) {
	g.level = g.ladder[g.at]
	for _, calm := range []float64{0, 0.3, 0.6} { // where painting is what takes the time, calm buys nothing
		better := g.level
		better.Calm = calm
		if line, _ := g.load(better); calm < g.level.Calm && line < 0.35 && g.full(better) < fullAimFor {
			g.level = better
			break
		}
	}
	g.changed, g.easy, g.samples, g.slow = now, time.Time{}, 0, 0
}
