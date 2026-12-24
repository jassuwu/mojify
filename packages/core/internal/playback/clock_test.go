package playback

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

var start = time.Unix(1000, 0)

func after(s float64) time.Time { return start.Add(time.Duration(s * float64(time.Second))) }

func TestClockRunsAndStands(t *testing.T) {
	var c Clock
	c.Set(start, 5)
	if got := c.Now(after(3)); got != 5 {
		t.Errorf("standing: %v", got)
	}
	c.Run(after(3), true)
	c.Run(after(4), false)
	if got := c.Now(after(9)); got != 6 {
		t.Errorf("after running one second: %v", got)
	}
}

// TestClockFollowsSound feeds it what ffplay really sends: rounded to a hundredth, a few milliseconds
// late, now and then much later, and with a device that runs a little fast.
func TestClockFollowsSound(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	var c Clock
	c.Set(start, 0)
	c.Run(start, true)
	sound := func(s float64) float64 { return 0.35 + 1.0005*s } // it was a third of a second ahead
	worst := 0.0
	for s := 0.0; s < 60; s += 0.033 {
		late := r.Float64() * 0.006
		if r.Intn(40) == 0 {
			late = 0.05
		}
		if s < 30 || s > 30.1 { // and one hole
			c.Follow(after(s+late), math.Round(sound(s)*100)/100)
		}
		if s > 1 {
			worst = max(worst, math.Abs(c.Now(after(s))-sound(s)))
		}
	}
	if worst > 0.015 {
		t.Errorf("up to %.0f ms off", worst*1000)
	}
	t.Logf("within %.1f ms", worst*1000)
}

func TestClockIgnoresOneWildReport(t *testing.T) {
	var c Clock
	c.Set(start, 10)
	c.Run(start, true)
	c.Follow(after(0.1), 99)
	if got := c.Now(after(0.1)); math.Abs(got-10.1) > 1e-6 {
		t.Errorf("jumped to %v", got)
	}
	for i := 0; i < 3; i++ {
		c.Follow(after(0.2+float64(i)*0.03), 50.2+float64(i)*0.03)
	}
	if got := c.Now(after(1)); math.Abs(got-51) > 0.01 {
		t.Errorf("didn't believe three in a row: %v", got)
	}
}
