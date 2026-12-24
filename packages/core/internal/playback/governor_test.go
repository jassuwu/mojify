package playback

import (
	"testing"
	"time"
)

// line simulates a terminal that takes so many bytes a second, and a film whose frames at the best
// level are so many bytes. It returns the level after each second.
func line(g *Governor, rate float64, seconds int, speed func(s float64) float64, size float64) (levels []Level, changes int) {
	next, busyUntil := 0.0, 0.0
	for s := 0.0; s < float64(seconds); {
		l := g.Level()
		s = max(next, busyUntil)
		n := size * weight(l)
		took := n / speed(s)
		busyUntil = s + took
		g.Painted(4 * time.Millisecond)
		g.Drawn(int(n), time.Duration(took*float64(time.Second)), g.Level())
		if g.Decide(after(busyUntil)) {
			changes++
		}
		if int(busyUntil) > len(levels)-1 {
			levels = append(levels, g.Level())
		}
		next += float64(l.Every) / rate
		next = max(next, busyUntil)
	}
	return levels, changes
}

func overfull(g *Governor, l Level) bool {
	line, _ := g.load(l)
	return line > 1
}

func steady(v float64) func(float64) float64 { return func(float64) float64 { return v } }

func TestGovernorLeavesAFastTerminalAlone(t *testing.T) {
	g := NewGovernor(24)
	_, changes := line(g, 24, 20, steady(100e6), 250e3)
	if changes != 0 || g.Level() != (Level{1, 0, 1, 1}) {
		t.Errorf("%d changes, %+v", changes, g.Level())
	}
}

func TestGovernorFindsALevelThatFits(t *testing.T) {
	for _, rate := range []float64{24, 60} {
		for _, speed := range []float64{5e6, 2e6, 500e3, 100e3} {
			g := NewGovernor(rate)
			levels, changes := line(g, rate, 40, steady(speed), 200e3)
			l := g.Level()
			if used := 200e3 * weight(l) * rate / float64(l.Every); used > speed*tooMuch && l != g.ladder[len(g.ladder)-1] {
				t.Errorf("%v fps at %v B/s: %+v still sends %.0f B/s", rate, speed, l, used)
			}
			if first := levels[min(2, len(levels)-1)]; overfull(g, first) && first != g.ladder[len(g.ladder)-1] {
				t.Errorf("%v fps at %v B/s: too much after two seconds: %+v", rate, speed, first)
			}
			if changes > 12 {
				t.Errorf("%v fps at %v B/s: %d changes in 40 seconds", rate, speed, changes)
			}
			t.Logf("%v fps at %4.0f KB/s: %+v, %d changes", rate, speed/1000, l, changes)
		}
	}
}

func TestGovernorComesBack(t *testing.T) {
	g := NewGovernor(24)
	levels, _ := line(g, 24, 60, func(s float64) float64 {
		if s < 10 {
			return 300e3
		}
		return 50e6
	}, 200e3)
	if levels[8].Every == 1 {
		t.Errorf("not down on a slow line: %+v", levels[8])
	}
	if g.Level() != (Level{1, 0, 1, 1}) {
		t.Errorf("still at %+v after 50 good seconds", g.Level())
	}
}

func TestGovernorLowersARateTheMachineCantPaint(t *testing.T) {
	g := NewGovernor(60)
	for i := 0; i < 60; i++ {
		g.Painted(22 * time.Millisecond) // of 16.7
		g.Drawn(1000, time.Millisecond, g.Level())
		g.Decide(after(float64(i) / 60))
	}
	if l := g.Level(); l.Every != 2 || l.Coarse() || l.Calm != 0 {
		t.Errorf("%+v", l)
	}
}

// Tables to fill, fonts to load: the first frames of a film are slow and mean nothing.
func TestGovernorForgetsASlowStart(t *testing.T) {
	for _, rate := range []float64{24, 60} {
		g := NewGovernor(rate)
		s, painted, drawn := 0.0, []float64{0.1, 0.06, 0.04}, []float64{0.08, 0.05, 0.03}
		for i := 0; s < 1.5; i++ {
			paint, draw := 0.008, 0.004
			if i < len(painted) {
				paint, draw = painted[i], drawn[i]
			}
			l := g.Level()
			paint *= l.cells()
			g.Painted(time.Duration(paint * float64(time.Second)))
			g.Drawn(int(80e3*weight(l)), time.Duration(draw*float64(time.Second)), g.Level())
			s += max(float64(l.Every)/rate, paint, draw)
			if g.Decide(after(s)) {
				t.Logf("%v fps, %.2f s: %v, %s", rate, s, g.Level(), g.Why())
			}
		}
		if l := g.Level(); l.Every != 1 || l.Coarse() || l.Calm > 0.3 {
			t.Errorf("%v fps: still at %v after 1.5 s", rate, l)
		}
	}
}

// Once in a while a busy machine leaves everybody waiting. That says nothing about the terminal.
func TestGovernorForgivesAHiccup(t *testing.T) {
	g := NewGovernor(24)
	s := 0.0
	for i := 0; i < 24*20; i++ {
		busy := 0.012
		if i%40 == 30 {
			busy = 0.3
		}
		g.Painted(10 * time.Millisecond)
		g.Drawn(60e3, time.Duration(busy*float64(time.Second)), g.Level())
		s += max(1.0/24, busy)
		if g.Decide(after(s)) {
			t.Errorf("%.1f s: %v, %s", s, g.Level(), g.Why())
		}
	}
}

func TestGovernorKeepsFramesUnderTheLimit(t *testing.T) {
	g := NewGovernor(24)
	g.Limit(90e3)
	line(g, 24, 10, steady(50e6), 140e3)
	if l := g.Level(); l.Every != 1 || l.Coarse() || 140e3*weight(l) > 90e3 {
		t.Errorf("%v on a fast line with room for 90 KB a frame of 140", l)
	}
}

// After a step down, frames of the old level are still on their way.
func TestGovernorKnowsWhichFramesAreOld(t *testing.T) {
	g := NewGovernor(60)
	old, s := g.Level(), 0.0
	draw := func(l Level) {
		s += 0.06
		g.Drawn(int(200e3*weight(l)), time.Duration(60*weight(l)*float64(time.Millisecond)), l)
		g.Decide(after(s))
	}
	for g.Level() == old {
		draw(old)
	}
	first := g.at
	for range 3 {
		draw(old)
	}
	for range 5 {
		draw(g.Level())
	}
	if g.at > first {
		t.Errorf("one step was enough, but it went on to %v: %s", g.Level(), g.Why())
	}
}

// The status line blames the line, so it had better be that.
func TestGovernorKnowsWhoIsSlow(t *testing.T) {
	slow, busy := NewGovernor(24), NewGovernor(24)
	line(slow, 24, 5, steady(200e3), 150e3)
	for i := 0; i < 60; i++ {
		busy.Painted(200 * time.Millisecond)
		busy.Drawn(1000, time.Millisecond, busy.Level())
		busy.Decide(after(float64(i) / 5))
	}
	if !slow.Level().Coarse() || !slow.SlowLine() {
		t.Errorf("200 KB a second: %v, slow line %v", slow.Level(), slow.SlowLine())
	}
	if !busy.Level().Coarse() || busy.SlowLine() {
		t.Errorf("a fifth of a second to paint: %v, slow line %v", busy.Level(), busy.SlowLine())
	}
}

func TestGovernorListensToTheMultiplexer(t *testing.T) {
	g := NewGovernor(24)
	for i := 0; i < 24; i++ {
		g.Drawn(200e3, time.Millisecond, g.Level()) // tmux answers at once, whatever happens behind it
		g.Decide(after(float64(i) / 24))
	}
	before := g.at
	g.Crowded(0.4)
	g.Decide(after(1.5))
	if before != 0 || g.at < 2 || g.at > 4 {
		t.Errorf("from %d to %d", before, g.at)
	}
}

func TestGovernorGivesUpPictureBeforeRate(t *testing.T) {
	for _, rate := range []float64{12, 24, 25, 30, 50, 60} {
		g := NewGovernor(rate)
		for i, l := range g.ladder {
			fps := rate / float64(l.Every)
			if fps < 24 && fps < rate && l.Calm < 1 {
				t.Errorf("%v fps: %v, before the colours gave way", rate, l)
			}
			if fps < 11.5 && fps < rate && l.Block < 2 {
				t.Errorf("%v fps: %v, before there were blocks", rate, l)
			}
			if l.Scale < 1 && (l.Block < 2 || i < len(g.ladder)-2) {
				t.Errorf("%v fps: %v, and the size is the last to go", rate, l)
			}
			perSecond := func(l Level) float64 { return weight(l) / float64(l.Every) }
			if i > 0 && perSecond(l) >= perSecond(g.ladder[i-1]) {
				t.Errorf("%v fps: %v sends no less than %v", rate, l, g.ladder[i-1])
			}
		}
	}
}
