//go:build go1.25

package player

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jass/mojify/packages/core/internal/media"
	"github.com/jass/mojify/packages/core/internal/playback"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/termcaps"
	"github.com/jass/mojify/packages/core/internal/terminal"
	"github.com/jass/mojify/packages/core/internal/vt"
)

// These tests run the whole player in a synctest bubble: the clock only moves when everybody waits,
// so they take no time and don't care how busy the machine is.

// The fake film's frames carry their number in their colours, coarse enough to survive the encoder's
// tolerance, and the fake terminal reads it back off its screen.
func numberColour(n int) (left, right [3]uint8) {
	digit := func(v int) uint8 { return uint8(v%8*32 + 16) }
	return [3]uint8{digit(n), digit(n / 8), digit(n / 64)}, [3]uint8{digit(n / 512), digit(n / 4096), 200}
}

type fakeFilm struct {
	ctx         context.Context
	o           media.PictureOptions
	open        time.Duration // before the first frame
	each        time.Duration // to decode one
	total       int
	breaks      int // frame at which it fails, 0 for never
	standsUntil int // all frames up to this one look the same
	n           int
	began       bool
}

func (f *fakeFilm) Complaint() string { return "" }
func (f *fakeFilm) Close()            {}
func (f *fakeFilm) Read(buf []byte) ([]byte, error) {
	wait := f.each
	if f.o.Hurry > 0 {
		wait /= time.Duration(3 * f.o.Hurry)
	}
	if !f.began {
		f.began = true
		wait += f.open
	}
	select {
	case <-time.After(wait):
	case <-f.ctx.Done():
		return nil, f.ctx.Err()
	}
	if f.breaks > 0 && f.n >= f.breaks {
		return nil, errors.New("invalid data")
	}
	if f.n >= f.total {
		return nil, io.EOF
	}
	size := f.o.Width * (f.o.Height + f.o.Far) * 3
	if cap(buf) < size {
		buf = make([]byte, size)
	}
	buf = buf[:size]
	left, right := numberColour(max(f.n, f.standsUntil))
	for i := 0; i < size; i += 3 {
		c := left
		if i/3%f.o.Width >= f.o.Width/2 {
			c = right
		}
		copy(buf[i:], c[:])
	}
	f.n++
	return buf, nil
}

// fakePainter copies pixels to cells. noise is the share of cells that are different in every frame,
// less when it is told to be calm.
type fakePainter struct {
	noise  float64
	calm   float64
	paints int
	resets int
}

func (p *fakePainter) SampleSize(g render.Grid) (int, int) { return g.Cols, g.Rows }
func (p *fakePainter) Reset()                              { p.resets++ }
func (p *fakePainter) Thrift(v float32)                    { p.calm = float64(v) }
func (p *fakePainter) Paint(f render.RGBFrame, g render.Grid) render.CharacterFrame {
	p.paints++
	out := render.CharacterFrame{Width: g.Cols, Height: g.Rows, Cells: make([]render.Cell, g.Cols*g.Rows)}
	noisy := int(float64(g.Rows) * p.noise * (1 - 0.7*p.calm))
	for y := 0; y < g.Rows; y++ {
		for x := 0; x < g.Cols; x++ {
			r, gr, b := f.RGBAt(x, y)
			if y > 0 && y <= noisy && x > 0 && x < g.Cols-1 {
				v := uint32(p.paints*7919+x*104729+y*1299709) * 2654435761
				r, gr, b = uint8(v>>24), uint8(v>>16), uint8(v>>8)
			}
			out.Cells[y*g.Cols+x] = render.Cell{Ch: ' ', HasBG: true, BR: r, BG: gr, BB: b}
		}
	}
	return out
}

// seen is a picture that came to stand on the fake terminal's screen.
type seen struct {
	at      time.Time
	n       int // number of the film's frame
	bytes   int
	caption string
	grid    render.Grid
	paused  bool
}

type fakeScreen struct {
	mu         sync.Mutex
	cols, rows int
	vt         *vt.Terminal
	events     chan terminal.Event
	speed      func() float64 // bytes a second, 0 for no limit
	answers    bool
	latency    time.Duration // one way
	cutNext    bool          // the next Write is cut short, as when the terminal is given back
	arriving   chan arrival
	aborted    chan struct{}
	once       sync.Once
	shown      []seen
	bytes      int
	problems   error
}

type arrival struct {
	at   time.Time
	data []byte
}

func newFakeScreen(cols, rows int) *fakeScreen {
	s := &fakeScreen{
		cols: cols, rows: rows, vt: vt.New(cols, rows), answers: true,
		events: make(chan terminal.Event, 64), arriving: make(chan arrival, 1000), aborted: make(chan struct{}),
	}
	go s.draw()
	return s
}

func (s *fakeScreen) Events() <-chan terminal.Event { return s.events }
func (s *fakeScreen) Watch(int)                     {}
func (s *fakeScreen) Abort()                        { s.once.Do(func() { close(s.aborted) }) }
func (s *fakeScreen) Size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cols, s.rows
}

func (s *fakeScreen) Write(p []byte) (int, error) {
	if s.cutNext {
		s.cutNext = false
		return 0, terminal.ErrAborted
	}
	if s.speed != nil {
		if v := s.speed(); v > 0 {
			select {
			case <-time.After(time.Duration(float64(len(p)) / v * float64(time.Second))):
			case <-s.aborted:
				return 0, terminal.ErrAborted
			}
		}
	}
	select {
	case <-s.aborted:
		return 0, terminal.ErrAborted
	case s.arriving <- arrival{time.Now().Add(s.latency), bytes.Clone(p)}:
	}
	return len(p), nil
}

func (s *fakeScreen) draw() {
	for a := range s.arriving {
		time.Sleep(time.Until(a.at))
		s.mu.Lock()
		_, _ = s.vt.Write(a.data)
		s.bytes += len(a.data)
		if len(a.data) > 20 {
			s.look(len(a.data))
		}
		s.mu.Unlock()
		if s.answers && bytes.Contains(a.data, []byte(terminal.AreYouThere)) {
			go func() {
				time.Sleep(s.latency)
				s.events <- terminal.Event{Key: terminal.Answer, At: time.Now()}
			}()
		}
	}
}

func (s *fakeScreen) look(n int) {
	f := s.vt.Frame()
	isBlack := func(c render.Cell) bool { return !c.HasBG || c.BR|c.BG|c.BB == 0 }
	x0, x1, y0, y1 := f.Width, -1, f.Height, -1
	for y := 0; y < f.Height-1; y++ { // the last row may hold the caption
		for x := 0; x < f.Width; x++ {
			if !isBlack(f.Cells[y*f.Width+x]) {
				x0, x1, y0, y1 = min(x0, x), max(x1, x), min(y0, y), max(y1, y)
			}
		}
	}
	if x1 < 0 {
		return
	}
	l, r := f.Cells[y0*f.Width+x0], f.Cells[y0*f.Width+x1]
	undigit := func(v uint8) int { return int(v) / 32 }
	got := seen{at: time.Now(), bytes: n, grid: render.Grid{Cols: x1 - x0 + 1, Rows: y1 - y0 + 1}}
	got.n = undigit(l.BR) + 8*undigit(l.BG) + 64*undigit(l.BB) + 512*undigit(r.BR) + 4096*undigit(r.BG)
	last := f.Cells[(f.Height-1)*f.Width:]
	for _, c := range last {
		if c.Ch != ' ' && c.Ch != 0 || got.caption != "" {
			got.caption += string(c.Ch)
		}
	}
	got.caption = strings.Trim(got.caption, " \x00")
	if k := len(s.shown); k > 0 && s.shown[k-1].n == got.n && s.shown[k-1].caption == got.caption && s.shown[k-1].grid == got.grid {
		return
	}
	s.shown = append(s.shown, got)
}

func (s *fakeScreen) resize(cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cols, s.rows = cols, rows
	s.vt.Resize(cols, rows)
}

func (s *fakeScreen) history() []seen {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]seen(nil), s.shown...)
}

func (s *fakeScreen) now() seen {
	h := s.history()
	if len(h) == 0 {
		return seen{n: -1}
	}
	return h[len(h)-1]
}

func (s *fakeScreen) key(r rune) { s.events <- terminal.Event{Rune: r, At: time.Now()} }

// fakeSound runs on its own crystal and reports the way ffplay does, with a wild value at times.
type fakeSound struct {
	mu        sync.Mutex
	from      float64
	speed     float64
	began     time.Time // when it became audible
	pos       float64   // at that moment
	positions chan media.Position
	begin     chan struct{}
	done      chan struct{}
	stop      chan struct{}
	once      sync.Once
	err       error
}

func newFakeSound(at, speed float64, startup time.Duration, length float64) *fakeSound {
	s := &fakeSound{from: at, pos: at, speed: speed, positions: make(chan media.Position, 16), begin: make(chan struct{}), done: make(chan struct{}), stop: make(chan struct{})}
	go func() {
		defer close(s.done)
		defer close(s.positions)
		select {
		case <-s.begin:
		case <-s.stop:
			return
		}
		select {
		case <-time.After(startup):
		case <-s.stop:
			return
		}
		s.mu.Lock()
		s.began = time.Now()
		s.mu.Unlock()
		for n := 0; ; {
			select {
			case <-time.After(33 * time.Millisecond):
			case <-s.stop:
				return
			}
			at := s.at(time.Now())
			if at > length {
				return
			}
			if n++; n%50 == 49 {
				at += 7
			}
			select {
			case s.positions <- media.Position{Seconds: math.Round(at*100) / 100, At: time.Now()}:
			default:
			}
		}
	}()
	return s
}

func (s *fakeSound) at(t time.Time) float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.began.IsZero() {
		return s.pos
	}
	return s.pos + t.Sub(s.began).Seconds()*s.speed
}

func (s *fakeSound) Positions() <-chan media.Position { return s.positions }
func (s *fakeSound) Done() <-chan struct{}            { return s.done }
func (s *fakeSound) Err() error                       { return s.err }
func (s *fakeSound) PID() int                         { return 1 }
func (s *fakeSound) Stop()                            { s.once.Do(func() { close(s.stop) }) }
func (s *fakeSound) Play()                            { close(s.begin) }

// show is a film being played in a bubble.
type show struct {
	t       *testing.T
	screen  *fakeScreen
	metrics *playback.Metrics
	options Options
	film    fakeFilm
	opened  []media.PictureOptions
	sounds  []*fakeSound
	noise   float64

	soundStart time.Duration
	soundSpeed float64
	soundLen   float64

	cancel context.CancelFunc
	done   chan struct{}
	result Result
	err    error
	ended  time.Time
}

// newShow sets up ten seconds of film at the given rate in a window of 80 by 24.
func newShow(t *testing.T, rate int) *show {
	s := &show{t: t, screen: newFakeScreen(80, 24), metrics: playback.NewMetrics(0, 0), done: make(chan struct{})}
	s.film = fakeFilm{open: 90 * time.Millisecond, each: 2 * time.Millisecond, total: 10 * rate}
	s.soundStart, s.soundSpeed, s.soundLen = 250*time.Millisecond, 1.0003, 10
	s.options = Options{
		Path:    "film",
		Info:    media.Info{Width: 640, Height: 360, Rate: media.Rate{Num: rate, Den: 1}, DurationSeconds: 10},
		Screen:  s.screen,
		Metrics: s.metrics,
		Features: terminal.Features{Colors: termcaps.TrueColor, Sync: true, REP: true,
			Draws: func(rune) bool { return true }},
		CellAspect: 2,
		Looks: []Look{
			{Name: "first", New: func() (render.Painter, error) { return &fakePainter{noise: s.noise}, nil }},
			{Name: "broken", New: func() (render.Painter, error) { return nil, errors.New("not here") }},
			{Name: "second", New: func() (render.Painter, error) { return &fakePainter{noise: s.noise}, nil }},
		},
		Open: func(ctx context.Context, o media.PictureOptions) (Film, error) {
			f := s.film
			f.ctx, f.o, f.n = ctx, o, int(math.Round(o.At*float64(rate)))
			s.opened = append(s.opened, o)
			return &f, nil
		},
	}
	return s
}

func (s *show) withSound() *show {
	s.options.OpenSound = func(ctx context.Context, at float64) (Sound, error) {
		f := newFakeSound(at, s.soundSpeed, s.soundStart, s.soundLen)
		s.sounds = append(s.sounds, f)
		return f, nil
	}
	return s
}

func (s *show) start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.metrics.Start(time.Now())
	go func() {
		defer close(s.done)
		s.result, s.err = Play(ctx, s.options)
		s.ended = time.Now()
		s.result.Wait()
		s.metrics.Finish(s.ended)
	}()
}

func (s *show) wait(limit time.Duration) {
	s.t.Helper()
	select {
	case <-s.done:
	case <-time.After(limit):
		s.t.Errorf("still playing after %v", limit)
		s.cancel()
		<-s.done
	}
	time.Sleep(time.Second) // let the last bytes arrive
	close(s.screen.arriving)
	for _, f := range s.sounds {
		f.Stop()
	}
	if err := s.screen.vt.Check(); err != nil {
		s.t.Error(err)
	}
}

func bubble(t *testing.T, f func(t *testing.T)) {
	t.Helper()
	synctest.Test(t, f)
}
