package playback

import "time"

// Clock says where the film is, in seconds. It runs on the machine's own time and is nudged towards the
// sound when there is any. Every method takes the present, so it can be tested without waiting.
type Clock struct {
	pos     float64
	at      time.Time
	running bool
	strays  int
}

// Now is the position at time t.
func (c *Clock) Now(t time.Time) float64 {
	if !c.running || t.Before(c.at) {
		return c.pos
	}
	return c.pos + t.Sub(c.at).Seconds()
}

// Set jumps.
func (c *Clock) Set(t time.Time, pos float64) { c.pos, c.at, c.strays = pos, t, 0 }

// Run lets the clock run or stands it still.
func (c *Clock) Run(t time.Time, on bool) {
	if on != c.running {
		c.Set(t, c.Now(t))
		c.running = on
	}
}

func (c *Clock) Running() bool { return c.running }

const (
	followGain = 0.12 // of the difference, per report. Thirty a second settle it in a third of a second
	strayLimit = 0.1  // seconds; a report further off than this is an error, or a jump if it stays
)

// Follow takes a report of where the sound was at time t and returns how far the clock was off.
// Small differences are smoothed away, because reports are rounded and arrive unevenly. A large one
// has to be reported three times in a row: right after a pause the player says nonsense once.
func (c *Clock) Follow(t time.Time, heard float64) (off float64) {
	off = heard - c.Now(t)
	if off > strayLimit || off < -strayLimit {
		if c.strays++; c.strays >= 3 {
			c.Set(t, heard)
		}
		return off
	}
	c.strays = 0
	c.pos += off * followGain
	return off
}
