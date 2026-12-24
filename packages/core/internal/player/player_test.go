//go:build go1.25

package player

import (
	"context"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jass/mojify/packages/core/internal/media"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/terminal"
)

func ms(s float64) float64 { return s * 1000 }

func TestPlaysEveryFrameAtItsTime(t *testing.T) {
	for _, rate := range []int{24, 60} {
		bubble(t, func(t *testing.T) {
			s := newShow(t, rate)
			s.start()
			s.wait(20 * time.Second)
			if s.err != nil {
				t.Fatal(s.err)
			}
			got := s.screen.history()
			if len(got) != 10*rate {
				t.Errorf("%d fps: %d pictures, want %d", rate, len(got), 10*rate)
			}
			first := got[0]
			for _, g := range got[1:] {
				off := g.at.Sub(first.at).Seconds() - float64(g.n)/float64(rate)
				if math.Abs(off) > 0.005 {
					t.Fatalf("%d fps: frame %d is %.1f ms off", rate, g.n, ms(off))
				}
			}
			if d := s.ended.Sub(first.at).Seconds(); math.Abs(d-10) > 0.05 {
				t.Errorf("%d fps: took %.2f s", rate, d)
			}
		})
	}
}

// TestStandingPicture: frames that change nothing aren't sent, and that must not hold up the ones after.
func TestStandingPicture(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		s.film.standsUntil = 7 * 24
		s.start()
		s.wait(20 * time.Second)
		got := s.screen.history()
		if len(got) != 1+3*24-1 {
			t.Errorf("%d pictures", len(got))
		}
		if m := s.metrics.Snapshot(); m.PresentedFrames != 240 || m.SkippedFrames != 0 {
			t.Errorf("%d presented, %d skipped", m.PresentedFrames, m.SkippedFrames)
		}
		if d := got[1].at.Sub(got[0].at).Seconds() - 7 - 1.0/24; math.Abs(d) > 0.01 {
			t.Errorf("moves on %.0f ms late", ms(d))
		}
	})
}

// inStep checks every picture shown after a moment against where the sound really was.
func (s *show) inStep(sound *fakeSound, from time.Time, limit float64) {
	s.t.Helper()
	rate := s.options.Info.Rate.Float()
	n, worst, sum := 0, 0.0, 0.0
	for _, g := range s.screen.history() {
		if g.at.Before(from) {
			continue
		}
		off := sound.at(g.at) - float64(g.n)/rate
		sum += off
		worst = max(worst, math.Abs(off))
		n++
	}
	if n < 20 {
		s.t.Errorf("only %d pictures to compare with the sound", n)
		return
	}
	s.t.Logf("%d pictures, behind the sound by %.1f ms on average, %.1f at worst", n, ms(sum/float64(n)), ms(worst))
	if worst > limit {
		s.t.Errorf("up to %.1f ms out of step", ms(worst))
	}
}

// start0 is when both the sound and the picture were there.
func (s *show) start0() time.Time {
	at := s.sounds[0].began
	if first := s.screen.history()[0].at; first.After(at) {
		return first
	}
	return at
}

func TestFollowsTheSound(t *testing.T) {
	for name, set := range map[string]func(*show){
		"normal":         func(s *show) {},
		"slow to start":  func(s *show) { s.soundStart = 1900 * time.Millisecond },
		"fast crystal":   func(s *show) { s.soundSpeed = 1.004 },
		"slow terminal":  func(s *show) { s.screen.speed = func() float64 { return 1e6 }; s.noise = 1 },
		"slow to decode": func(s *show) { s.film.open = 1200 * time.Millisecond },
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, func(t *testing.T) {
				s := newShow(t, 24).withSound()
				set(s)
				s.start()
				s.wait(20 * time.Second)
				if len(s.sounds) != 1 {
					t.Fatalf("%d sounds", len(s.sounds))
				}
				s.inStep(s.sounds[0], s.start0().Add(300*time.Millisecond), 0.05)
				if y := s.metrics.Snapshot().Sync; y.N == 0 || y.P95 > 50 {
					t.Errorf("its own measurement says %+v", y)
				}
			})
		})
	}
}

func TestStaysInStepAfterPauseAndSeek(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24).withSound()
		s.start()
		time.Sleep(2 * time.Second)
		s.screen.key(' ')
		time.Sleep(100 * time.Millisecond)
		standing := s.screen.now()
		time.Sleep(3 * time.Second)
		if g := s.screen.now(); g.n != standing.n {
			t.Errorf("moved on from %d to %d while paused", standing.n, g.n)
		}
		s.screen.key(' ')
		back := time.Now()
		time.Sleep(1500 * time.Millisecond)
		if len(s.sounds) != 2 || math.Abs(s.sounds[1].from-float64(standing.n)/24) > 0.05 {
			t.Fatalf("%d sounds, the last from %.2f, want one from frame %d", len(s.sounds), s.sounds[len(s.sounds)-1].from, standing.n)
		}
		s.inStep(s.sounds[1], back.Add(600*time.Millisecond), 0.05)

		s.screen.events <- terminal.Event{Key: terminal.Right, At: time.Now()}
		at := time.Now()
		s.wait(20 * time.Second)
		if len(s.sounds) != 3 {
			t.Fatalf("%d sounds, want another one after the seek", len(s.sounds))
		}
		if from := s.sounds[2].from; from < 7.5 || from > 9.01 {
			t.Errorf("sound starts at %.2f", from)
		}
		s.inStep(s.sounds[2], at.Add(900*time.Millisecond), 0.05)
	})
}

func TestSoundThatFails(t *testing.T) {
	for name, open := range map[string]func(*show) func() (Sound, error){
		"missing": func(*show) func() (Sound, error) {
			return func() (Sound, error) { return nil, errors.New("ffplay not found") }
		},
		"dies at once": func(*show) func() (Sound, error) {
			return func() (Sound, error) {
				f := newFakeSound(0, 1, time.Millisecond, -1)
				f.err = errors.New("no such device")
				return f, nil
			}
		},
		"never speaks": func(*show) func() (Sound, error) {
			return func() (Sound, error) { return newFakeSound(0, 1, time.Hour, 1), nil }
		},
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, func(t *testing.T) {
				s := newShow(t, 24)
				f := open(s)
				s.options.OpenSound = func(_ context.Context, _ float64) (Sound, error) {
					got, err := f()
					if g, ok := got.(*fakeSound); ok {
						s.sounds = append(s.sounds, g)
					}
					return got, err
				}
				s.start()
				s.wait(14 * time.Second)
				if got := len(s.screen.history()); got < 239 {
					t.Errorf("only %d pictures", got)
				}
				if want := name != "never speaks"; want != (len(s.result.Warnings) == 1) {
					t.Errorf("warnings %q", s.result.Warnings)
				}
				if s.result.SoundStarted {
					t.Error("says the sound started")
				}
			})
		})
	}
}

// TestSlowTerminals: whatever the line can take, the picture stays close to its time and the number
// of frames goes down instead.
func TestSlowTerminals(t *testing.T) {
	for _, c := range []struct {
		name     string
		speed    float64
		answers  bool
		latency  time.Duration
		rate     int
		minFPS   float64
		lateness float64
	}{
		{"half speed", 600e3, true, 0, 24, 11, 0.12},
		{"slow", 200e3, true, 0, 24, 6, 0.2},
		{"crawl", 40e3, true, 0, 24, 2, 0.8},
		{"slow at 60", 600e3, true, 0, 60, 11, 0.12},
		{"no answers", 600e3, false, 0, 24, 11, 0.12},
		{"ssh", 600e3, true, 40 * time.Millisecond, 24, 11, 0.2},
		{"far and fast", 0, true, 120 * time.Millisecond, 24, 23, 0.2},
	} {
		t.Run(c.name, func(t *testing.T) {
			bubble(t, func(t *testing.T) {
				s := newShow(t, c.rate)
				s.noise = 1 // about 35 KB a frame
				s.options.Remote = c.latency > 0
				s.screen.answers, s.screen.latency = c.answers, c.latency
				s.screen.speed = func() float64 { return c.speed }
				s.start()
				s.wait(30 * time.Second)
				got := s.screen.history()
				first := got[0].at
				var late []float64
				n := 0
				for _, g := range got {
					if g.at.Sub(first) > 3*time.Second {
						n++
						late = append(late, g.at.Sub(first).Seconds()-float64(g.n-got[0].n)/float64(c.rate))
					}
				}
				worst := 0.0
				for _, l := range late {
					worst = max(worst, l)
				}
				fps := float64(n) / 7
				m := s.metrics.Snapshot()
				t.Logf("%.1f fps, up to %.0f ms late (95%% %.0f), %+v, %d KB", fps, ms(worst), m.Late.P95, m.Level, s.screen.bytes/1024)
				if fps < c.minFPS {
					t.Errorf("%.1f fps", fps)
				}
				if worst > c.lateness {
					t.Errorf("up to %.0f ms late", ms(worst))
				}
			})
		})
	}
}

// A slow line costs detail and frames, but the film goes on filling the window, and says why it is
// coarse. Paused, there is time for all of it.
func TestSlowLineKeepsTheSize(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		s.noise = 1
		s.screen.speed = func() float64 { return 70e3 }
		s.start()
		time.Sleep(6 * time.Second)
		explained := 0
		for i, g := range s.screen.history() {
			if g.grid.Cols < 79 {
				t.Errorf("picture %d is %d cells wide", i, g.grid.Cols)
			}
			if strings.Contains(g.caption, "slow line") {
				explained++
			}
		}
		if l := s.metrics.Snapshot().Level; l.Block != 2 {
			t.Errorf("no blocks: %v", l)
		}
		if explained == 0 {
			t.Error("not a word about it")
		}
		if g := s.screen.now(); g.caption != "" {
			t.Errorf("still says %q", g.caption)
		}
		coarse := func() bool {
			s.screen.mu.Lock()
			defer s.screen.mu.Unlock()
			f := s.screen.vt.Frame()
			for y := 2; y+1 < f.Height-2; y += 2 {
				for x := 2; x+1 < f.Width-2; x += 2 {
					if f.Cells[y*f.Width+x] != f.Cells[y*f.Width+x+1] {
						return false
					}
				}
			}
			return true
		}
		if !coarse() {
			t.Error("the screen isn't made of blocks")
		}
		s.screen.key(' ')
		time.Sleep(time.Second)
		if coarse() {
			t.Error("still blocks when paused")
		}
		if g := s.screen.now(); !strings.Contains(g.caption, "paused") || strings.Contains(g.caption, "slow") {
			t.Errorf("paused it says %q", g.caption)
		}
		s.screen.key('q')
		s.wait(time.Second)
	})
}

func TestQuitsWithAStuckTerminal(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		s.noise = 1
		stuck := false
		s.screen.speed = func() float64 {
			if stuck {
				return 1
			}
			return 0
		}
		s.start()
		time.Sleep(time.Second)
		stuck = true
		time.Sleep(5 * time.Second)
		s.screen.key('q')
		asked := time.Now()
		<-s.done
		if d := s.ended.Sub(asked); d > 50*time.Millisecond {
			t.Errorf("took %v", d)
		}
		if !s.result.Quit || s.err != nil {
			t.Errorf("%+v, %v", s.result, s.err)
		}
		s.wait(time.Second)
	})
}

// ctrl-c isn't q: a shell loop has to end with it.
func TestControlCIsNotQ(t *testing.T) {
	for key, interrupted := range map[rune]bool{3: true, 'q': false} {
		bubble(t, func(t *testing.T) {
			s := newShow(t, 24)
			s.start()
			time.Sleep(time.Second)
			s.screen.key(key)
			s.wait(time.Second)
			if !s.result.Quit || s.result.Interrupted != interrupted || s.err != nil {
				t.Errorf("%q: %+v, %v", key, s.result, s.err)
			}
		})
	}
}

func TestLooksGoBothWays(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		third := s.options.Looks[2]
		third.Name = "third"
		s.options.Looks = append(s.options.Looks, third)
		s.start()
		time.Sleep(time.Second)
		for _, c := range []struct {
			key  rune
			want string
		}{{'r', "second"}, {'r', "third"}, {'R', "second"}, {'R', "first"}, {'R', "third"}, {'r', "first"}} {
			s.screen.key(c.key)
			time.Sleep(100 * time.Millisecond)
			if g := s.screen.now(); !strings.Contains(g.caption, c.want) {
				t.Errorf("%c shows %q, want %s", c.key, g.caption, c.want)
			}
		}
		s.screen.key('q')
		s.wait(time.Second)
	})
}

func TestAnswersThatStop(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		s.start()
		time.Sleep(2 * time.Second)
		s.screen.answers = false
		s.wait(20 * time.Second)
		late := 0
		for _, g := range s.screen.history() {
			if g.n > 24*8 {
				late++
			}
		}
		if late < 40 {
			t.Errorf("only %d pictures in the last two seconds", late)
		}
	})
}

func TestResizeWhilePlaying(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		winch := make(chan os.Signal, 1)
		s.options.Resized = winch
		s.start()
		time.Sleep(2 * time.Second)
		at := time.Now()
		for i := 1; i <= 20; i++ { // dragged
			s.screen.resize(80+i, 24+i)
			select {
			case winch <- nil:
			default:
			}
			time.Sleep(30 * time.Millisecond)
		}
		opened := len(s.opened)
		time.Sleep(time.Second)
		if n := len(s.opened) - 1; n < 1 || n > 4 {
			t.Errorf("%d decoders for one drag (%d while dragging)", n, opened-1)
		}
		last := s.opened[len(s.opened)-1]
		if last.Width != 100 {
			t.Errorf("decodes %d wide", last.Width)
		}
		if g := s.screen.now(); g.grid.Cols != 100 {
			t.Errorf("shows %+v", g.grid)
		}
		var prev time.Time
		start := s.screen.history()[0].at
		for _, g := range s.screen.history() {
			if early := float64(g.n)/24 - g.at.Sub(start).Seconds(); early > 0.01 {
				t.Errorf("frame %d came %.0f ms early", g.n, ms(early))
			}
			if g.at.After(at) && !prev.IsZero() && g.at.Sub(prev) > 100*time.Millisecond {
				t.Errorf("stood still for %v at %v, frame %d, %+v", g.at.Sub(prev), prev.Sub(at), g.n, g.grid)
			}
			prev = g.at
		}
		s.wait(20 * time.Second)
	})
}

func TestPausedKeysStillWork(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		s.start()
		time.Sleep(3 * time.Second)
		s.screen.key(' ')
		time.Sleep(100 * time.Millisecond)
		g := s.screen.now()
		if !strings.Contains(g.caption, "paused") || !strings.Contains(g.caption, "0:02 / 0:10") {
			t.Errorf("caption %q", g.caption)
		}
		time.Sleep(2 * time.Second)
		if g := s.screen.now(); g.caption != "" {
			t.Errorf("caption still there: %q", g.caption)
		}
		s.screen.events <- terminal.Event{Key: terminal.Left, At: time.Now()}
		time.Sleep(300 * time.Millisecond)
		if g := s.screen.now(); g.n != 0 {
			t.Errorf("went back to %d", g.n)
		}
		s.screen.events <- terminal.Event{Key: terminal.Right, At: time.Now()}
		time.Sleep(300 * time.Millisecond)
		if g := s.screen.now(); g.n != 5*24 {
			t.Errorf("went to %d", g.n)
		}
		s.screen.key('+')
		s.screen.key('+')
		time.Sleep(500 * time.Millisecond)
		o := s.opened[len(s.opened)-1]
		if math.Abs(o.Area.W-1.5/1.5625) > 0.02 || math.Round(o.At*24) != 5*24 {
			t.Errorf("zoomed: %+v at %v", o.Area, o.At)
		}
		if g := s.screen.now(); g.n != 5*24 || !strings.Contains(g.caption, "1.6x") {
			t.Errorf("shows %d, %q", g.n, g.caption)
		}
		s.screen.key('r')
		time.Sleep(50 * time.Millisecond)
		if g := s.screen.now(); !strings.Contains(g.caption, "second") {
			t.Errorf("caption %q", g.caption)
		}
		s.screen.key(' ')
		at := time.Now()
		time.Sleep(time.Second)
		if g := s.screen.now(); math.Abs(float64(g.n-5*24)-24) > 3 {
			t.Errorf("a second after going on it shows %d (%v)", g.n, time.Since(at))
		}
		s.wait(20 * time.Second)
	})
}

// TestHeldKeys: a key held down sends thirty presses a second. That must not start thirty decoders,
// and the picture has to follow while it is held.
func TestHeldKeys(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24).withSound()
		s.options.Info.DurationSeconds = 600
		s.film.total = 600 * 24
		s.soundLen = 600
		s.start()
		time.Sleep(2 * time.Second)
		before := len(s.opened)
		from := time.Now()
		for i := 0; i < 60; i++ {
			s.screen.events <- terminal.Event{Key: terminal.Right, At: time.Now()}
			time.Sleep(33 * time.Millisecond)
		}
		time.Sleep(time.Second)
		if n := len(s.opened) - before; n > 25 {
			t.Errorf("%d decoders in two seconds", n)
		}
		if n := len(s.sounds); n != 2 {
			t.Errorf("%d sounds", n)
		}
		stops := 0
		for _, g := range s.screen.history() {
			if g.at.After(from) && g.n%(5*24) < 48 && g.at.Sub(from) < 2*time.Second && g.n > 5*24 {
				stops++
			}
		}
		if stops < 8 {
			t.Errorf("%d pictures on the way", stops)
		}
		if g := s.screen.now(); g.n < 60*5*24 || g.n > (60*5+4)*24 {
			t.Errorf("ended up at %d", g.n)
		}
		s.screen.key('q')
		s.wait(time.Second)
	})
}

func TestEndings(t *testing.T) {
	t.Run("sooner than it said", func(t *testing.T) {
		bubble(t, func(t *testing.T) {
			s := newShow(t, 24)
			s.film.total = 100
			s.start()
			time.Sleep(time.Second)
			s.screen.events <- terminal.Event{Key: terminal.Right, At: time.Now()}
			time.Sleep(time.Second)
			if g := s.screen.now(); g.n < 60 || g.n > 99 {
				t.Errorf("shows %d", g.n)
			}
			s.wait(6 * time.Second)
		})
	})
	t.Run("nothing in it", func(t *testing.T) {
		bubble(t, func(t *testing.T) {
			s := newShow(t, 24)
			s.film.total = 0
			s.start()
			s.wait(3 * time.Second)
			if s.err == nil {
				t.Error("no error")
			}
		})
	})
	t.Run("breaks", func(t *testing.T) {
		bubble(t, func(t *testing.T) {
			s := newShow(t, 24)
			s.film.breaks = 48
			s.start()
			s.wait(5 * time.Second)
			if s.err != nil || len(s.result.Warnings) != 1 || !strings.Contains(s.result.Warnings[0], "0:02") {
				t.Errorf("%v, %q", s.err, s.result.Warnings)
			}
		})
	})
	t.Run("music goes on", func(t *testing.T) {
		bubble(t, func(t *testing.T) {
			s := newShow(t, 24).withSound()
			s.film.total = 48
			s.start()
			s.wait(20 * time.Second)
			if d := s.ended.Sub(s.sounds[0].began); d < 9900*time.Millisecond || d > 11*time.Second {
				t.Errorf("over after %v", d)
			}
		})
	})
}

func TestDecoderTooSlow(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		s.film.each = 70 * time.Millisecond // of 42
		s.start()
		s.wait(20 * time.Second)
		if o := s.opened[len(s.opened)-1]; o.Hurry == 0 {
			t.Error("never hurried")
		}
		if y := s.metrics.Snapshot(); y.Late.P95 > 1500 {
			t.Errorf("%+v", y.Late)
		}
	})
}

func TestSuspend(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24).withSound()
		s.options.Suspend = func() error { time.Sleep(time.Minute); return nil }
		s.start()
		time.Sleep(2 * time.Second)
		s.screen.key(26)
		at := time.Now()
		time.Sleep(61 * time.Second)
		s.inStepSince(at.Add(60*time.Second + 600*time.Millisecond))
		s.wait(20 * time.Second)
	})
}

// TestStoppedByOthers: a stop signal from outside gives no warning. The film goes on where it was.
func TestStoppedByOthers(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		continued := make(chan os.Signal, 1)
		took := 0
		s.options.Continued = continued
		s.options.Retake = func() error { took++; return nil }
		s.start()
		time.Sleep(2 * time.Second)
		before := s.screen.now().n
		s.screen.cutNext = true
		time.Sleep(40 * time.Millisecond)
		continued <- nil
		time.Sleep(200 * time.Millisecond)
		if n := s.screen.now().n; took != 1 || n < before || n > before+6 {
			t.Errorf("retaken %d times, went from %d to %d", took, before, n)
		}
		s.wait(20 * time.Second)
		if n := s.screen.now().n; n != 239 {
			t.Errorf("ended on frame %d", n)
		}
	})
}

func (s *show) inStepSince(at time.Time) {
	s.t.Helper()
	time.Sleep(time.Second)
	s.inStep(s.sounds[len(s.sounds)-1], at, 0.05)
}

func TestLayout(t *testing.T) {
	for _, c := range []struct {
		name             string
		w, h, cols, rows int
		aspect, zoom     float64
		grid             [2]int
		area             media.Area
	}{
		{"wide film", 1920, 1080, 200, 56, 2, 1, [2]int{199, 56}, media.Area{W: 1, H: 1}},
		{"tall film", 1080, 1920, 200, 56, 2, 1, [2]int{63, 56}, media.Area{W: 1, H: 1}},
		{"narrow window", 1920, 1080, 80, 60, 2, 1, [2]int{80, 23}, media.Area{W: 1, H: 1}},
		{"zoom fills the window first", 1080, 1920, 200, 56, 2, 2, [2]int{126, 56}, media.Area{X: 0, Y: 0.25, W: 1, H: 0.5}},
		{"taller cells", 1920, 1080, 200, 80, 2.25, 1, [2]int{200, 50}, media.Area{W: 1, H: 1}},
		{"tiny window", 1920, 1080, 3, 1, 2, 1, [2]int{3, 1}, media.Area{W: 1, H: 1}},
	} {
		grid, area := view{c.zoom, 0.5, 0.5}.layout(c.w, c.h, c.cols, c.rows, c.aspect, 1)
		if grid.Cols != c.grid[0] || grid.Rows != c.grid[1] {
			t.Errorf("%s: %+v, want %v", c.name, grid, c.grid)
		}
		for _, d := range []float64{area.X - c.area.X, area.Y - c.area.Y, area.W - c.area.W, area.H - c.area.H} {
			if math.Abs(d) > 0.01 {
				t.Errorf("%s: %+v, want %+v", c.name, area, c.area)
				break
			}
		}
	}
}

// A film that goes round has no gap where it begins again, and time in it starts over.
func TestGoesRound(t *testing.T) {
	for name, room := range map[string]int{"from memory": roundsMemory, "too large for that": 1000} {
		t.Run(name, func(t *testing.T) {
			defer func(before int) { roundsMemory = before }(roundsMemory)
			roundsMemory = room
			bubble(t, func(t *testing.T) {
				s := newShow(t, 24)
				s.film.total = 48
				s.options.Info.DurationSeconds = 2
				s.options.Loop = true
				s.start()
				time.Sleep(7*time.Second + 500*time.Millisecond)
				got := s.screen.history()
				for i, g := range got {
					if g.n != i%48 {
						t.Fatalf("picture %d is number %d of the film", i, g.n)
					}
					if off := g.at.Sub(got[0].at).Seconds() - float64(i)/24; math.Abs(off) > 0.005 {
						t.Fatalf("picture %d is %.1f ms off", i, ms(off))
					}
				}
				if n := len(got); n < 24*7 {
					t.Errorf("only %d pictures", n)
				}
				if n := len(s.opened); room > 1000 && n != 1 || room == 1000 && n < 4 {
					t.Errorf("opened %d times", n)
				}
				s.screen.key(' ') // 7.4 s in is 1.4 s into its fourth round
				time.Sleep(100 * time.Millisecond)
				if g := s.screen.now(); !strings.Contains(g.caption, "0:01 / 0:02") {
					t.Errorf("says %q", g.caption)
				}
				s.screen.key('+')
				time.Sleep(time.Second)
				if g := s.screen.now(); g.n < 30 || g.n > 40 {
					t.Errorf("zoomed in on number %d", g.n)
				}
				s.screen.key('q')
				s.wait(time.Second)
			})
		})
	}
}

func TestLoopWithSound(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24).withSound()
		s.options.Loop = true
		s.start()
		time.Sleep(25 * time.Second)
		if len(s.sounds) != 3 {
			t.Fatalf("%d sounds", len(s.sounds))
		}
		s.inStep(s.sounds[2], s.sounds[2].began.Add(300*time.Millisecond), 0.05)
		s.screen.key('q')
		s.wait(time.Second)
	})
}

func TestBeginsWhereAsked(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		s.options.At = 6.5
		s.start()
		s.wait(20 * time.Second)
		got := s.screen.history()
		if got[0].n != 156 || len(got) != 240-156 {
			t.Errorf("%d pictures from number %d", len(got), got[0].n)
		}
	})
}

// A photo stays until a key ends it, and as long as nothing happens nothing is done.
func TestPhoto(t *testing.T) {
	photo := func(t *testing.T) *show {
		s := newShow(t, 25)
		s.film.total = 1
		s.options.Info.DurationSeconds, s.options.Info.Still, s.options.Still = 0, true, true
		return s
	}
	bubble(t, func(t *testing.T) {
		s := photo(t)
		s.start()
		time.Sleep(2 * time.Second)
		sent := s.screen.bytes
		time.Sleep(time.Hour - time.Minute)
		if s.screen.bytes != sent || len(s.opened) != 1 {
			t.Errorf("%d bytes and %d decoders later", s.screen.bytes-sent, len(s.opened))
		}
		s.screen.key('+')
		time.Sleep(time.Second)
		if g := s.screen.now(); !strings.Contains(g.caption, "1.2x") || strings.Contains(g.caption, "0:0") || strings.Contains(g.caption, "paused") {
			t.Errorf("says %q", g.caption)
		}
		s.screen.key('r')
		time.Sleep(time.Second)
		if g := s.screen.now(); !strings.Contains(g.caption, "second") {
			t.Errorf("says %q", g.caption)
		}
		s.screen.events <- terminal.Event{Key: terminal.Left, At: time.Now()}
		time.Sleep(time.Second)
		select {
		case <-s.done:
			t.Error("moving around ended it")
		default:
		}
		s.screen.key('x')
		s.wait(time.Second)
		if !s.result.Quit {
			t.Error("any other key should end it")
		}
	})
	bubble(t, func(t *testing.T) { // into a file: nobody there to press a key
		s := photo(t)
		s.options.Screen = noKeys{s.screen}
		s.start()
		s.wait(5 * time.Second)
		if n := len(s.screen.history()); n != 1 {
			t.Errorf("%d pictures", n)
		}
	})
}

type noKeys struct{ *fakeScreen }

func (noKeys) Events() <-chan terminal.Event { return nil }

func TestHints(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		s.options.Hints = true
		s.start()
		time.Sleep(500 * time.Millisecond)
		if g := s.screen.now(); !strings.Contains(g.caption, "space pause") || !strings.Contains(g.caption, "q quit") {
			t.Errorf("begins with %q", g.caption)
		}
		time.Sleep(3 * time.Second)
		if g := s.screen.now(); g.caption != "" {
			t.Errorf("still says %q", g.caption)
		}
		s.screen.key('?')
		time.Sleep(100 * time.Millisecond)
		if g := s.screen.now(); !strings.Contains(g.caption, "q quit") {
			t.Errorf("? says %q", g.caption)
		}
		s.screen.key('x') // any key puts it away
		time.Sleep(100 * time.Millisecond)
		if g := s.screen.now(); g.caption != "" {
			t.Errorf("still says %q", g.caption)
		}
		s.screen.key('q')
		s.wait(time.Second)
	})
}

// Who asks for the keys while they are still up from the beginning gets to read them.
func TestAskingForTheKeysAtTheBeginning(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		s.options.Hints = true
		s.start()
		time.Sleep(2500 * time.Millisecond)
		s.screen.key('?')
		for range 2 { // also after the three seconds they'd have had without
			time.Sleep(1200 * time.Millisecond)
			if g := s.screen.now(); !strings.Contains(g.caption, "q quit") {
				t.Errorf("? says %q", g.caption)
			}
		}
		s.screen.key('?')
		time.Sleep(100 * time.Millisecond)
		if g := s.screen.now(); g.caption != "" {
			t.Errorf("asked again it still says %q", g.caption)
		}
		s.screen.key('q')
		s.wait(time.Second)
	})
}

// The clock in the status line goes on as long as the film does.
func TestTheClockGoesOn(t *testing.T) {
	for name, stands := range map[string]int{"a film": 0, "a standing picture": 200} {
		t.Run(name, func(t *testing.T) {
			bubble(t, func(t *testing.T) {
				s := newShow(t, 24)
				s.film.standsUntil = stands
				s.start()
				time.Sleep(2500 * time.Millisecond)
				began := time.Now()
				s.screen.key('+')
				time.Sleep(1400 * time.Millisecond)
				said := map[string]bool{}
				for _, g := range s.screen.history() {
					if at, _, ok := strings.Cut(g.caption, " / "); ok && !g.at.Before(began) {
						said[at] = true
					}
				}
				if !said["0:02"] || !said["0:03"] || len(said) != 2 {
					t.Errorf("the clock said %v", said)
				}
				time.Sleep(time.Second)
				if g := s.screen.now(); g.caption != "" {
					t.Errorf("still says %q", g.caption)
				}
				s.screen.key('q')
				s.wait(time.Second)
			})
		})
	}
}

// A film that stands still is drawn as well as it can be, which takes a slow line a while. That it stands
// still is said before.
func TestPausedIsSaidFirst(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		s.noise = 1
		s.screen.speed = func() float64 { return 20e3 }
		s.start()
		time.Sleep(6 * time.Second)
		pressed := time.Now()
		s.screen.key(' ')
		time.Sleep(6 * time.Second)
		var said, sharp time.Duration
		for _, g := range s.screen.history() {
			if g.at.Before(pressed) {
				continue
			}
			if said == 0 && strings.Contains(g.caption, "paused") {
				said = g.at.Sub(pressed)
			}
			if g.bytes > 20e3 {
				sharp = g.at.Sub(pressed)
			}
		}
		if said == 0 || said > 500*time.Millisecond || sharp < 2*said {
			t.Errorf("said so after %v, sharp after %v", said, sharp)
		}
		s.screen.key('q')
		s.wait(time.Second)
	})
}

// In a small window it also says how to get a sharper film, until the window has the columns.
func TestSmallWindowIsToldSo(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		s.options.Hints, s.options.Smaller = true, "⌘−"
		winch := make(chan os.Signal, 1)
		s.options.Resized = winch
		s.start()
		time.Sleep(500 * time.Millisecond)
		if g := s.screen.now(); !strings.Contains(g.caption, "⌘− sharper") || !strings.Contains(g.caption, "r look") {
			t.Errorf("at 80 columns: %q", g.caption)
		}
		grow := func(cols, rows int) seen {
			s.screen.resize(cols, rows)
			winch <- nil
			time.Sleep(300 * time.Millisecond)
			return s.screen.now()
		}
		if g := grow(20, 8); g.caption != "q quit" {
			t.Errorf("at 20 columns: %q", g.caption)
		}
		if g := grow(200, 56); strings.Contains(g.caption, "sharper") || !strings.Contains(g.caption, "r look") {
			t.Errorf("at 200 columns: %q", g.caption)
		}
		time.Sleep(3 * time.Second)
		if g := s.screen.now(); g.caption != "" {
			t.Errorf("still says %q", g.caption)
		}
		s.screen.key('q')
		s.wait(time.Second)
	})
}

// A look that takes more columns than there are says so whenever its name is shown.
func TestLookThatWantsAWideWindow(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		s.options.Smaller = "⌘−"
		s.options.Looks[2].Wants = 160
		s.start()
		time.Sleep(500 * time.Millisecond)
		s.screen.key('+')
		time.Sleep(100 * time.Millisecond)
		if g := s.screen.now(); !strings.Contains(g.caption, "first") || strings.Contains(g.caption, "sharper") {
			t.Errorf("the first look says %q", g.caption)
		}
		s.screen.key('r')
		time.Sleep(100 * time.Millisecond)
		if g := s.screen.now(); !strings.Contains(g.caption, "second  ⌘− sharper") {
			t.Errorf("the wide one says %q", g.caption)
		}
		s.screen.key('q')
		s.wait(time.Second)
	})
}

func TestHintLine(t *testing.T) {
	tips := []tip{{"space", "pause", 5}, {"←→", "seek", 3}, {"+", "zoom", 2}, {"r", "look", 1}, {"q", "quit", 6}}
	ascii := func(r rune) bool { return r < 127 }
	for _, c := range []struct {
		cols  int
		draws func(rune) bool
		want  string
	}{
		{120, nil, " space pause · ←→ seek · + zoom · r look · q quit "},
		{120, ascii, " space pause  arrows seek  + zoom  r look  q quit "},
		{49, nil, " space pause · ←→ seek · + zoom · q quit "},
		{40, nil, " space pause · ←→ seek · q quit "},
		{24, nil, " space pause · q quit "},
		{8, nil, " q quit "},
		{7, nil, ""},
		{1, nil, ""},
	} {
		if got := hintLine(tips, c.cols, c.draws); got != c.want {
			t.Errorf("%d columns: %q, want %q", c.cols, got, c.want)
		}
	}
}

// painting is a film's frame with a colour of its own in every place, and none of them black.
func painting(o media.PictureOptions) raw {
	fill := func(w, h int, a media.Area) render.RGBFrame {
		f := render.NewRGBFrame(w, h, make([]byte, w*h*3))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				f.Data[(y*w+x)*3] = uint8(40 + 200*(a.X+(float64(x)+0.5)/float64(w)*a.W))
				f.Data[(y*w+x)*3+1] = uint8(40 + 200*(a.Y+(float64(y)+0.5)/float64(h)*a.H))
				f.Data[(y*w+x)*3+2] = 100
			}
		}
		return f
	}
	r := raw{area: o.Area, frame: fill(o.Width, o.Height, whole(o.Area))}
	if o.Far > 0 {
		r.far = fill(o.Width, o.Far, media.Area{W: 1, H: 1})
	}
	return r
}

// Whatever was decoded last, and wherever the view goes from there: every place shows the right part of
// the film, or near enough, at once.
func TestSeesSomethingEverywhere(t *testing.T) {
	const cols, rows = 100, 30
	lay := func(v view) (media.Area, cutout) {
		grid, a := v.layout(1920, 1080, cols, rows, 2, 1)
		return a, around(a, grid.Cols*4, grid.Rows*8)
	}
	_, all := lay(view{1, 0.5, 0.5})
	if all.far != 0 {
		t.Error("the whole picture is decoded twice")
	}
	views := []view{{1, 0.5, 0.5}, {1.25, 0.5, 0.5}, {2, 0.5, 0.5}, {2, 0.3, 0.5}, {2, 0, 0}, {2, 1, 1}, {4, 0.9, 0.2}, {4, 0.1, 0.9}, {8, 0.5, 0.5}}
	for _, from := range views {
		_, c := lay(from)
		r := painting(media.PictureOptions{Area: c.near, Width: c.width, Height: c.height, Far: c.far})
		for _, to := range views {
			grid, a := to.layout(1920, 1080, cols, rows, 2, 1)
			w, h := grid.Cols*4, grid.Rows*8
			got, want := r.seen(nil, a, w, h), painting(media.PictureOptions{Area: a, Width: w, Height: h}).frame
			worst := 0
			for i := range want.Data {
				d := int(got.Data[i]) - int(want.Data[i])
				worst = max(worst, d, -d)
			}
			limit := 4
			if from == to {
				limit = 1
			}
			if worst > limit {
				t.Errorf("from %v to %v it is off by %d", from, to, worst)
			}
		}
	}
}

// Steps within the margin only take a copy: what is seen is what a new decoder would give.
func TestSmallStepsAreExact(t *testing.T) {
	v := view{3, 0.4, 0.6}
	grid, a := v.layout(1920, 1080, 100, 30, 2, 1)
	c := around(a, grid.Cols*4, grid.Rows*8)
	r := painting(media.PictureOptions{Area: c.near, Width: c.width, Height: c.height, Far: c.far})
	r.far = render.RGBFrame{}
	for _, step := range [][2]float64{{1, 0}, {1, 0}, {-1, 1}, {-1, 1}, {-1, -1}, {-1, -1}, {0, -1}} {
		v = v.panned(step[0], step[1], a, grid)
		_, a = v.layout(1920, 1080, 100, 30, 2, 1)
		x := (a.X - c.near.X) / c.near.W * float64(c.width)
		y := (a.Y - c.near.Y) / c.near.H * float64(c.height)
		if math.Abs(x-math.Round(x)) > 0.001 || math.Abs(y-math.Round(y)) > 0.001 {
			t.Fatalf("lands between samples: %v %v", x, y)
		}
		got := r.seen(nil, a, grid.Cols*4, grid.Rows*8)
		at := (int(math.Round(y))*c.width + int(math.Round(x))) * 3
		if string(got.Data[:3]) != string(r.frame.Data[at:at+3]) {
			t.Error("not a copy")
		}
	}
}

func TestNeverBlackWhileMoving(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24)
		s.options.Info.Width, s.options.Info.Height = 1920, 1080
		s.film.open = 400 * time.Millisecond
		s.start()
		time.Sleep(2 * time.Second)
		for i := 0; i < 4; i++ {
			s.screen.key('+')
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(time.Second)
		from := time.Now()
		for _, k := range "llllllllllllhhhhjjjjjjkkkk-----" {
			s.screen.key(k)
			time.Sleep(40 * time.Millisecond)
		}
		for _, g := range s.screen.history() {
			if g.at.After(from) && (g.grid.Cols != 80 || g.grid.Rows < 22) {
				t.Fatalf("%v in, only %v shows something", g.at.Sub(from), g.grid)
			}
		}
		s.screen.key('q')
		s.wait(time.Second)
	})
}

func TestStopsAtOnePixelPerDot(t *testing.T) {
	bubble(t, func(t *testing.T) {
		s := newShow(t, 24) // 640 wide in 80 columns: 160 dots, so 4 times
		s.start()
		time.Sleep(time.Second)
		for i := 0; i < 30; i++ {
			s.screen.key('+')
			time.Sleep(33 * time.Millisecond)
		}
		time.Sleep(time.Second)
		if g := s.screen.now(); !strings.Contains(g.caption, "4x, no closer") {
			t.Errorf("says %q", g.caption)
		}
		if o := s.opened[len(s.opened)-1]; math.Abs(o.Area.W-1.5/4) > 0.01 {
			t.Errorf("decodes %+v", o.Area)
		}
		s.screen.key('q')
		s.wait(time.Second)
	})
}

func BenchmarkSeen(b *testing.B) {
	from := view{2, 0.5, 0.5}
	grid, a := from.layout(1920, 1080, 200, 56, 2, 1)
	w, h := grid.Cols*4, grid.Rows*8
	c := around(a, w, h)
	r := painting(media.PictureOptions{Area: c.near, Width: c.width, Height: c.height, Far: c.far})
	for name, v := range map[string]view{"copied": from.panned(1, 0, a, grid), "put together": {1.6, 0.5, 0.5}} {
		b.Run(name, func(b *testing.B) {
			_, to := v.layout(1920, 1080, 200, 56, 2, 1)
			var dst []byte
			for range b.N {
				dst = r.seen(dst, to, w, h).Data
			}
		})
	}
}
