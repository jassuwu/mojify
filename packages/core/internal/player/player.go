// Package player shows a film: it reads decoded frames, paints them, sends them to the terminal when
// they are due and follows the sound, the keys, the window and the terminal's speed.
//
// Everything happens in one loop. Decoding, sound and writing to the terminal run beside it and
// report to it, so nothing here needs a lock, and a stuck pipe or a dead program never blocks a key.
package player

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/jass/mojify/packages/core/internal/media"
	"github.com/jass/mojify/packages/core/internal/playback"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/terminal"
)

// Screen is where the film is shown and where keys come from; terminal.TTY is one.
type Screen interface {
	Events() <-chan terminal.Event
	Size() (cols, rows int)
	Write(p []byte) (int, error)
	Abort()        // makes a Write that waits return
	Watch(pid int) // a program to end if this one dies
}

// Sound is a film's sound, playing; media.Sound is one.
type Sound interface {
	Positions() <-chan media.Position
	Done() <-chan struct{}
	Err() error
	Play() // it waits for this
	Stop()
	PID() int
}

// Look is a way of painting that can be chosen while playing.
type Look struct {
	Name string
	New  func() (render.Painter, error)
	// Wants is how many columns it takes to make something out in it, 0 for any number.
	Wants int
}

// Options are all the player needs to know.
type Options struct {
	Path     string
	Info     media.Info
	Screen   Screen
	Features terminal.Features
	// CellAspect is a cell's height divided by its width.
	CellAspect float64
	Looks      []Look
	Look       int // the one to begin with
	Metrics    *playback.Metrics
	// Remote: the terminal is at the other end of a network.
	Remote bool

	At    float64 // seconds into the film to begin at
	Loop  bool    // begin again at the end
	Still bool    // a photo: it is shown until a key ends it
	Hints bool    // say at the start what the keys do
	// Smaller is what makes the terminal's text smaller, for the hints of a small window. The film gets
	// sharper by that more than by anything mojify can do.
	Smaller string
	// Behind is the colour that shows through a picture's clear parts.
	Behind [3]uint8

	Resized   <-chan os.Signal
	Continued <-chan os.Signal // the process had been stopped and runs again
	Suspend   func() error     // for ctrl-z: give the terminal back and stop until told to go on
	Retake    func() error     // take the terminal over again after somebody else stopped us
	// Crowded reports that something between us and the glass drops output, and what share gets through.
	Crowded <-chan float64
	// CellRoom is how many bytes for every cell of the window a frame may have, 0 for any number.
	CellRoom int

	Open      func(context.Context, media.PictureOptions) (Film, error)
	OpenSound func(ctx context.Context, at float64) (Sound, error) // nil: no sound
}

// Result is what there is to say afterwards.
type Result struct {
	Quit         bool // by a key
	Interrupted  bool // by ctrl-c
	SoundStarted bool
	Warnings     []string

	leaving []<-chan struct{}
}

// Wait returns when everything Play started is gone. It has been told to go already, so give
// the terminal back first.
func (r Result) Wait() {
	for _, gone := range r.leaving {
		<-gone
	}
}

// Optional abilities of painters.
type (
	// thrifty painters save bytes where eyes look least: 0 is their best, 1 is for a very slow line.
	thrifty interface{ Thrift(float32) }
	// poser painters have a way of drawing a picture that will stand for a while.
	poser interface {
		PaintStill(render.RGBFrame, render.Grid) render.CharacterFrame
	}
)

const (
	captionTime = 1500 * time.Millisecond
	hintTime    = 3 * time.Second
	standsLong  = 4                       // the same picture so many times in a row: painting it once more changes nothing
	soundWait   = 2500 * time.Millisecond // for a player that never says anything
	smallCols   = 20                      // a window with fewer cells has no use for blocks of them
	smallRows   = 10
	seekQuiet   = 200 * time.Millisecond // sound is opened again when no key was pressed for so long
	tolerance   = 2                      // of 255: can't be seen in a moving picture, saves a third
)

type player struct {
	Options
	ctx    context.Context
	rate   float64
	result Result

	clock  playback.Clock
	gov    *playback.Governor
	level  playback.Level
	paused bool

	// The clock stands until the first picture is there and the sound can be heard.
	waitPicture bool
	soundDue    time.Time
	waitSound   time.Time // until when
	sound       Sound
	positions   <-chan media.Position
	heard       media.Position
	soundReady  bool // it waits to be played

	cols, rows int
	view       view
	wall       bool // somebody tries to get closer than closest
	grid       render.Grid
	block      int        // each of its cells is drawn by so many by so many of the window's
	area       media.Area // what is seen
	w, h       int        // and in how many samples
	cutout     cutout     // what is decoded for that
	look       int
	painter    render.Painter
	enc        *terminal.Encoder

	cur, next   *feed
	openTime    float64
	reopenFirst time.Time // when the oldest change not yet decoded for was made
	reopenAt    time.Time
	stuck       bool // there is nothing to decode for this view
	seekN       int  // frame to go to, -1 for none
	retries     int
	hurry       int
	behind      time.Time
	complained  bool
	returned    time.Time // from ctrl-z
	framed      time.Time // when a frame was last taken in its turn

	base     int // number of the film's own first frame, not 0 once it has begun again
	last     raw // the frame painted last; it may still be waiting for its time
	lastFeed *feed
	prev     raw // the one before
	prevFeed *feed
	shown    render.CharacterFrame
	enlarger *terminal.Enlarger
	onScreen size // of what was sent last
	after    int  // number of the frame on the screen
	fresh    bool // show the next frame at once, whatever the time
	redraw   bool // paint the last frame again
	recap    bool // draw the last painted frame again, with or without its caption

	caption      string
	captionUntil time.Time
	telling      bool      // the caption is the status line, with a clock that goes on
	noCloser     bool      // which says that zooming in is over
	quick        bool      // send the caption now, and the better picture after it
	hinted       bool      // the keys have been shown
	hinting      bool      // the caption is the keys
	asked        bool      // because somebody wanted to see them
	coarse       time.Time // since when the picture is worse than it could be
	excused      bool      // and has been explained

	buf       []byte
	cut       []byte
	ready     bool // buf holds a frame, to be sent when it is due
	readyInfo flight
	spent     float64 // seconds to paint and encode a frame, smoothed

	link    link
	out     chan []byte
	wrote   chan written
	writing bool
}

// size tells whether a frame has anything in common with the one before.
type size struct{ cols, rows, block int }

type written struct {
	n   int
	dur time.Duration
	at  time.Time
	err error
}

var (
	errQuit        = errors.New("quit")
	errInterrupted = errors.New("interrupted")
	errOver        = errors.New("over")
)

// Play shows the film until it ends, a key ends it or ctx does.
func Play(ctx context.Context, o Options) (Result, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // which also ends the programs
	p := &player{
		Options: o, ctx: ctx, rate: o.Info.Rate.Float(),
		view: view{1, 0.5, 0.5}, look: -1, after: -1, seekN: -1, openTime: 0.15,
		out: make(chan []byte), wrote: make(chan written, 1),
	}
	if p.rate <= 0 {
		p.Info.Rate = media.Rate{Num: 25, Den: 1}
		p.rate = 25
	}
	if p.CellAspect <= 0 {
		p.CellAspect = render.CellAspect
	}
	p.gov = playback.NewGovernor(p.rate)
	if o.Remote {
		p.gov.Careful()
	}
	p.level = p.gov.Level()
	p.cols, p.rows = o.Screen.Size()
	p.gov.Limit(p.cols * p.rows * p.CellRoom)
	p.enc = terminal.NewEncoder(o.Features, p.cols, p.rows)
	if err := p.setLook(o.Look); err != nil {
		return p.result, err
	}
	writer := make(chan struct{})
	go p.write(writer)
	err := p.loop()
	p.stopSound()
	for _, f := range []*feed{p.cur, p.next} {
		if f != nil {
			f.close()
			p.result.leaving = append(p.result.leaving, f.gone)
		}
	}
	p.Screen.Abort()
	close(p.out)
	p.result.leaving = append(p.result.leaving, writer) // it may be stuck until the terminal is let go
	switch err {
	case errQuit, errInterrupted:
		p.result.Quit, p.result.Interrupted = true, err == errInterrupted
		return p.result, nil
	case errOver:
		return p.result, nil
	default:
		return p.result, err
	}
}

func (p *player) write(done chan struct{}) {
	defer close(done)
	for b := range p.out {
		start := time.Now()
		_, err := p.Screen.Write(b)
		now := time.Now()
		p.wrote <- written{len(b), now.Sub(start), now, err}
	}
}

func (p *player) loop() error {
	now := time.Now()
	p.layout(now)
	p.waitPicture = true
	p.seekN = frameAt(max(0, p.At), p.rate)
	p.clock.Set(now, float64(p.seekN)/p.rate)
	p.paused = p.Still
	if p.OpenSound != nil {
		p.soundDue = now
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		now := time.Now()
		wake, err := p.step(now)
		if err != nil {
			return err
		}
		timer.Reset(max(0, wake.Sub(time.Now())))
		var soundDone <-chan struct{}
		if p.sound != nil {
			soundDone = p.sound.Done()
		}
		select {
		case <-p.ctx.Done():
			return nil
		case <-timer.C:
		case e, ok := <-p.Screen.Events():
			if !ok {
				return nil // the terminal is gone
			}
			if err := p.event(e); err != nil {
				return err
			}
		case <-p.Resized:
			p.resized(time.Now())
		case <-p.Continued:
			if p.Retake != nil && time.Since(p.returned) > 500*time.Millisecond { // else it was ctrl-z's own
				p.leave(p.Retake)
			}
		case share := <-p.Crowded:
			p.gov.Crowded(share)
			p.decide(time.Now())
		case r, ok := <-p.cur.more():
			p.cur.take(r, ok)
		case r, ok := <-p.next.more():
			p.next.take(r, ok)
		case w := <-p.wrote:
			if err := p.written(w); err != nil {
				return err
			}
		case pos, ok := <-p.positions:
			if !ok {
				p.positions = nil
				break
			}
			p.follow(pos)
		case <-soundDone:
			p.soundEnded()
		}
	}
}

// step does everything that is due and returns when there will be something to do again.
func (p *player) step(now time.Time) (wake time.Time, err error) {
	if wake = now.Add(time.Second); p.Still {
		wake = now.Add(time.Hour)
	}
	at := func(t time.Time) {
		if !t.IsZero() && t.Before(wake) {
			wake = t
		}
	}

	if !p.waitSound.IsZero() && !now.Before(p.waitSound) {
		p.waitSound = time.Time{} // never mind, then without
	}
	if !p.soundDue.IsZero() && !now.Before(p.soundDue) {
		p.openSound(now)
	}
	if p.soundReady && !p.paused {
		p.soundReady = false
		p.sound.Play()
		p.waitSound = now.Add(soundWait)
	}
	p.clock.Run(now, p.moving())

	if err := p.feeds(now); err != nil {
		return wake, err
	}
	if !p.captionUntil.IsZero() && !now.Before(p.captionUntil) {
		p.show("", time.Time{})
	}
	if p.telling {
		if line := p.status(now); line != p.caption {
			p.caption, p.recap = line, true
		}
		if p.clock.Running() {
			_, part := math.Modf(p.place(now) + 0.001)
			at(now.Add(time.Duration((1 - part) * float64(time.Second))))
		}
	}
	if !p.excused && !p.coarse.IsZero() && p.caption == "" && !p.paused {
		if due := p.coarse.Add(time.Second); now.Before(due) { // it may be just the start
			at(due)
		} else {
			p.excused = true
			p.say(now)
		}
	}

	p.link.expire(now)
	if !p.ready && p.canSend(now) {
		p.produce(now)
		now = time.Now()
	}
	if p.ready {
		if due := p.due(now); now.Before(due) {
			at(due)
		} else if !p.send(now) {
			at(now) // nothing will wake us for the next one
		}
	} else if !p.writing && !p.Still && p.link.wantsPing(now) {
		p.link.pinged = now
		p.buf = append(p.buf[:0], terminal.AreYouThere...)
		p.readyInfo = flight{sent: now}
		p.link.sent(p.readyInfo)
		p.hand()
	}
	over, end := p.over(now)
	if over {
		return wake, errOver
	}
	at(end)

	at(p.waitSound)
	at(p.soundDue)
	at(p.reopenAt)
	at(p.captionUntil)
	if first := p.link.first(); now.Before(first) {
		at(first)
	}
	if len(p.link.flights) > 0 && !p.link.flights[0].written.IsZero() {
		at(p.link.flights[0].written.Add(answerLimit))
	}
	if soon := now.Add(200 * time.Microsecond); wake.Before(soon) {
		wake = soon // something is due that has to wait for something else
	}
	return wake, nil
}

// moving reports whether the film should be running.
func (p *player) moving() bool {
	return !p.paused && !p.waitPicture && p.soundDue.IsZero() && !p.soundReady && p.waitSound.IsZero()
}

// position is how long the film has been playing, in seconds.
func (p *player) position(now time.Time) float64 { return p.clock.Now(now) }

// place is where in the film that is. The two part ways when a film begins again.
func (p *player) place(now time.Time) float64 {
	return max(0, p.position(now)-float64(p.base)/p.rate)
}

func (p *player) lead() float64 {
	if p.Remote {
		return 0
	}
	return p.link.lead()
}

func (p *player) interval() float64 { return float64(p.level.Every) / p.rate }

func (p *player) canSend(now time.Time) bool { return !p.writing && p.link.room(now, p.interval()) }

// --- the picture ---

// layout works out the grid and what to decode for the present window, view, painter and level.
func (p *player) layout(now time.Time) {
	scale, block := p.level.Scale, p.level.Block
	if p.paused {
		scale, block = 1, 1
	}
	if p.cols < smallCols || p.rows < smallRows {
		block = 1
	}
	p.view = p.view.within(p.closest())
	grid, area := p.view.layout(p.Info.Width, p.Info.Height, p.cols/block, p.rows/block, p.CellAspect, scale)
	if grid != p.grid {
		p.painter.Reset()
		if p.Metrics != nil {
			p.Metrics.RecordGrid(grid.Cols, grid.Rows)
		}
	}
	p.grid, p.area = grid, area
	if block != p.block {
		p.block, p.enlarger = block, terminal.NewEnlarger(block, p.Features.Draws)
		p.enc.SetBlock(block)
	}
	p.w, p.h = sampleSize(p.painter, grid, area, p.Info.Width, p.Info.Height)
	p.cutout = around(area, p.w, p.h)
	p.stuck = false
	p.refresh(now)
}

func (p *player) fits(f *feed) bool {
	if f == nil {
		return false
	}
	o := f.options
	return p.cutout == cutout{o.Area, o.Width, o.Height, o.Far} && o.Hurry == p.hurry
}

func (p *player) closest() float64 {
	return closest(p.Info.Width, p.Info.Height, p.cols, p.rows, p.CellAspect)
}

// refresh asks for a decoder that delivers what is wanted now. Keys and window edges come in bursts,
// so it waits for a short silence, but not for long.
func (p *player) refresh(now time.Time) {
	if p.cur == nil || p.stuck || p.seekN >= 0 || p.fits(p.next) || p.next == nil && p.fits(p.cur) {
		p.reopenAt, p.reopenFirst = time.Time{}, time.Time{}
		return
	}
	if p.reopenFirst.IsZero() {
		p.reopenFirst = now
	}
	p.reopenAt = now.Add(120 * time.Millisecond)
	if limit := p.reopenFirst.Add(350 * time.Millisecond); p.reopenAt.After(limit) {
		p.reopenAt = limit
	}
}

func (p *player) open(n int) *feed {
	n = max(0, n)
	at := max(0, n-p.base)
	if p.Still {
		at = 0
	}
	return startFeed(p.ctx, p.Open, media.PictureOptions{
		Path: p.Path, Info: p.Info, At: float64(at) / p.rate,
		Area: p.cutout.near, Width: p.cutout.width, Height: p.cutout.height, Far: p.cutout.far,
		Behind: p.Behind, Hurry: p.hurry,
	}, n, p.base, p.goesRound())
}

// goesRound: a film with sound is started again as a whole instead, so that the two stay together.
func (p *player) goesRound() bool { return p.Loop && !p.Still && p.OpenSound == nil }

func (f *feed) opening(now time.Time) bool {
	return f != nil && f.got == 0 && !f.ended && now.Sub(f.opened) < 3*time.Second
}

// feeds opens decoders and changes over to them.
func (p *player) feeds(now time.Time) error {
	// Seeking. The last target wins, but a decoder that has been started may show its first frame, or
	// holding a key down would show nothing at all.
	if p.seekN >= 0 && !p.cur.seekingStill(now, p.fresh) {
		p.next.close()
		p.next = nil
		p.cur.close()
		p.cur = p.open(p.seekN)
		p.after, p.fresh, p.seekN = p.seekN-1, true, -1
		p.reopenAt, p.reopenFirst = time.Time{}, time.Time{}
		p.behind = time.Time{}
	}
	if p.next != nil {
		switch {
		case len(p.next.queue) > 0:
			q := p.next.queue[0].n
			if !p.clock.Running() || q <= p.after+p.level.Every || p.cur.dry(p.after) {
				p.openTime += (now.Sub(p.next.opened).Seconds() - p.openTime) * 0.5
				p.cur.close()
				p.cur, p.next = p.next, nil
				p.behind = time.Time{}
				if !p.clock.Running() && !p.waitPicture {
					p.fresh = true
				}
				p.refresh(now)
			}
		case p.next.ended: // past the end, or broken; what we have will do
			p.next, p.stuck = nil, true
		}
	}
	if !p.reopenAt.IsZero() && !now.Before(p.reopenAt) && p.next == nil && !p.fresh && p.seekN < 0 {
		n := p.after
		if p.clock.Running() {
			n = max(n+1, frameAt(p.position(now)+p.openTime, p.rate)+1)
		}
		p.next = p.open(n)
		p.reopenAt, p.reopenFirst = time.Time{}, time.Time{}
	}
	if p.cur.ended && len(p.cur.queue) == 0 {
		return p.ran(now)
	}
	return nil
}

// dry reports whether nothing after frame n will come from this decoder any more.
func (f *feed) dry(n int) bool {
	return f.ended && (len(f.queue) == 0 || f.queue[len(f.queue)-1].n <= n)
}

// seekingStill reports whether a decoder opened for a seek hasn't had its chance yet.
func (f *feed) seekingStill(now time.Time, fresh bool) bool {
	return f != nil && fresh && (f.opening(now) || len(f.queue) > 0)
}

// ran handles a decoder that has nothing more to give.
func (p *player) ran(now time.Time) error {
	if why := p.cur.err; p.cur.got > 0 && !p.complained {
		p.complained = true
		at := float64(p.cur.newest()+1) / p.rate
		early := at < p.Info.DurationSeconds-0.5
		if why == nil && early && p.cur.complaint != "" {
			why = &media.ToolError{Tool: "ffmpeg", Said: p.cur.complaint}
		}
		if why != nil && (early || p.Info.DurationSeconds <= 0) {
			p.warn("the picture stops at %s. %v", clockText(at), why)
		}
	}
	if p.cur.got > 0 || !p.fresh {
		return nil
	}
	if p.shown.Cells == nil && p.cur.first == 0 {
		if p.cur.err != nil {
			return p.cur.err
		}
		return errors.New("there is no picture in this file")
	}
	// Nothing here: the file ends earlier than it said.
	if p.retries < 6 && p.cur.first > 0 {
		p.retries++
		back := int(p.rate * math.Pow(2, float64(p.retries-1)))
		if p.retries == 6 {
			back = p.cur.first
		}
		p.fresh = false
		p.goTo(now, float64(max(0, p.cur.first-back))/p.rate)
		return nil
	}
	p.fresh, p.waitPicture = false, false
	return nil
}

// produce paints the next frame, if there is one to paint.
func (p *player) produce(now time.Time) {
	switch {
	case p.fresh && len(p.cur.queue) > 0:
		r := p.cur.queue[0]
		p.cur.queue = append(p.cur.queue[:0], p.cur.queue[1:]...)
		p.fresh, p.redraw, p.retries = false, false, 0
		p.painter.Reset()
		p.use(p.cur, r)
		p.after = r.n
		if p.Metrics != nil {
			p.Metrics.RecordPassed(1)
		}
		if p.Hints && !p.hinted {
			p.hint(now, false)
		}
		p.paint(now, true)
		p.readyInfo.film = true
		if p.waitPicture && p.seekN < 0 {
			p.waitPicture = false
			if !p.heard.At.IsZero() { // the sound was first: catch up
				p.clock.Set(now, p.heard.Seconds+now.Sub(p.heard.At).Seconds())
			}
		}
	case p.quick && p.shown.Cells != nil: // on a slow line the better picture can take seconds
		p.encode(now, true)
		p.quick, p.readyInfo.mute = false, true
	case p.redraw && p.last.frame.Data != nil:
		p.redraw = false
		p.paint(now, true)
	case p.clock.Running() && p.frame(now):
	case p.recap && p.shown.Cells != nil:
		p.encode(now, true)
	}
}

// frame paints the film's next frame, a little ahead of its time.
func (p *player) frame(now time.Time) bool {
	if p.Metrics != nil {
		defer func(from int) { p.Metrics.RecordPassed(p.after - from) }(p.after)
	}
	at := (p.position(now)+p.lead()+p.spent)*p.rate + 1e-6
	r, dropped, ok := p.cur.next(at, p.after, p.level.Every)
	for ok && r.standing >= standsLong && dropped == 0 {
		if p.Metrics != nil {
			p.Metrics.RecordPresented(0, 0)
		}
		p.after = r.n
		p.cur.recycle(r)
		r, dropped, ok = p.cur.next(at, p.after, p.level.Every)
	}
	if p.Metrics != nil {
		p.Metrics.RecordSkipped(dropped)
	}
	p.starving(now, at)
	if !ok {
		return false
	}
	if !p.cur.ended && at-float64(r.n) > math.Max(2*float64(p.level.Every), 0.1*p.rate) && now.Sub(p.framed) < 100*time.Millisecond {
		// Far behind, and the decoder is running after the film. Showing every frame it passes would
		// look like fast forward, and cost it time.
		p.after = r.n
		p.cur.recycle(r)
		if p.Metrics != nil {
			p.Metrics.RecordSkipped(1)
		}
		return false
	}
	p.framed = now
	p.use(p.cur, r)
	p.after = r.n
	p.redraw = false
	p.paint(now, false)
	p.readyInfo.film = true
	return true
}

// starving notices a decoder that can't keep up, and lets the next one leave out work.
func (p *player) starving(now time.Time, at float64) {
	if p.cur.ended || float64(p.cur.newest()) > at-0.3*p.rate {
		p.behind = time.Time{}
		return
	}
	if p.behind.IsZero() {
		p.behind = now
	}
	if now.Sub(p.behind) > 1500*time.Millisecond && p.hurry < 2 && p.next == nil {
		p.hurry++
		p.behind = time.Time{}
		p.next = p.open(frameAt(p.position(now)+p.openTime, p.rate) + 1)
	}
}

func (p *player) use(f *feed, r raw) {
	if p.prevFeed != nil {
		p.prevFeed.recycle(p.prev)
	}
	p.prev, p.prevFeed = p.last, p.lastFeed
	p.last, p.lastFeed = r, f
	p.base = r.base
}

// unpaint takes back a frame that hasn't been sent: the window it was painted for is gone. Whoever
// calls it has to make the encoder start afresh.
func (p *player) unpaint() {
	if !p.ready {
		return
	}
	p.ready = false
	if p.readyInfo.redraw || p.prevFeed == nil {
		return
	}
	if p.lastFeed == p.cur {
		p.cur.queue = append([]raw{p.last}, p.cur.queue...)
	}
	p.last, p.lastFeed, p.prev, p.prevFeed = p.prev, p.prevFeed, raw{}, nil
	p.after, p.base = p.last.n, p.last.base
}

// paint turns the last raw frame into bytes. extra frames are sent at once.
func (p *player) paint(now time.Time, extra bool) {
	f := p.last.seen(p.cut, p.area, p.w, p.h)
	if &f.Data[0] != &p.last.frame.Data[0] {
		p.cut = f.Data
	}
	calm := p.level.Calm
	if p.paused {
		calm = 0
	}
	if t, ok := p.painter.(thrifty); ok {
		t.Thrift(float32(min(1, 1.8*calm)))
	}
	if s, ok := p.painter.(poser); ok && p.paused {
		p.shown = s.PaintStill(f, p.grid)
		p.painter.Reset()
	} else {
		if p.paused {
			// A painter that remembers lets cells be a little wrong rather than move. Nothing moves now.
			p.painter.Reset()
		}
		p.shown = p.painter.Paint(f, p.grid)
	}
	if p.block > 1 {
		p.shown = p.enlarger.Enlarge(p.shown)
	}
	if p.Metrics != nil {
		p.Metrics.RecordRendered(time.Since(now))
	}
	p.encode(now, extra)
	took := time.Since(now)
	p.gov.Painted(took)
	if p.spent == 0 {
		p.spent = took.Seconds()
	}
	p.spent += (took.Seconds() - p.spent) * 0.1
}

func (p *player) encode(now time.Time, extra bool) {
	calm := p.level.Calm
	if extra {
		calm = 1 // all of the screen changes: something coarse now is better than something fine later
	}
	if p.paused && !p.quick {
		p.enc.SetTolerance(0)
	} else {
		if _, ok := p.painter.(thrifty); ok && !extra {
			calm *= calm // the painter knows better what can go, so it saves first
		}
		p.enc.SetTolerance(tolerance + int(math.Round(14*calm)))
	}
	var over []terminal.Text
	if p.caption != "" {
		over = append(over, terminal.Text{Row: p.rows - 1, S: p.caption})
	}
	p.recap = false
	p.buf = p.enc.Encode(p.buf[:0], p.shown, over...)
	p.ready = true
	sent := size{p.shown.Width, p.shown.Height, p.block}
	p.readyInfo = flight{n: len(p.buf), pts: float64(p.after) / p.rate, level: p.level, redraw: extra, whole: sent != p.onScreen}
	p.onScreen = sent
}

// due is when the painted frame has to leave.
func (p *player) due(now time.Time) time.Time {
	if p.readyInfo.redraw || !p.clock.Running() {
		return now
	}
	return now.Add(time.Duration((p.readyInfo.pts - p.lead() - p.position(now)) * float64(time.Second)))
}

// send hands over the painted frame. It returns false if the screen shows just that already.
func (p *player) send(now time.Time) bool {
	p.ready = false
	if len(p.buf) == 0 {
		if p.readyInfo.film && p.Metrics != nil {
			p.Metrics.RecordPresented(0, 0)
		}
		return false
	}
	p.readyInfo.sent = now
	if p.link.asking(now) && !p.readyInfo.mute {
		p.buf = append(p.buf, terminal.AreYouThere...)
		p.link.sent(p.readyInfo)
	}
	p.hand()
	return true
}

func (p *player) hand() {
	p.writing = true
	p.out <- p.buf
}

func (p *player) written(w written) error {
	p.writing = false
	if w.err != nil {
		if errors.Is(w.err, terminal.ErrAborted) {
			return nil
		}
		return fmt.Errorf("can't write to the terminal: %w", w.err)
	}
	p.link.wrote(w.at)
	f := p.readyInfo
	if f.n == 0 {
		return nil
	}
	if p.Metrics != nil && f.film {
		p.Metrics.RecordPresented(w.n, w.dur)
	}
	if !p.link.heard || p.link.silent { // the pipe is all there is to measure
		if p.link.delay == 0 {
			p.link.delay = w.dur.Seconds()
		}
		p.link.delay += (w.dur.Seconds() - p.link.delay) * 0.1
		p.drawn(f, w.dur, w.at)
	}
	return nil
}

// drawn notes that a frame is on the screen.
func (p *player) drawn(f flight, busy time.Duration, now time.Time) {
	if f.film && f.redraw && f.whole {
		before := p.level
		if p.gov.First(now, f.n, busy); p.gov.Level() != before {
			p.levelled(now)
		}
	}
	if f.redraw || !p.clock.Running() {
		return
	}
	if !f.whole {
		p.gov.Drawn(f.n, busy, f.level)
	}
	if p.Metrics != nil {
		seen := now.Add(-time.Duration(p.link.base / 2 * float64(time.Second)))
		p.Metrics.RecordShown(time.Duration((p.position(seen) - f.pts) * float64(time.Second)))
		if p.sound != nil && !p.heard.At.IsZero() {
			p.Metrics.RecordSync(time.Duration((p.heard.Seconds-f.pts)*float64(time.Second)) + seen.Sub(p.heard.At))
		}
		p.Metrics.RecordTerminal(time.Duration(p.link.delay*float64(time.Second)), p.link.heard && !p.link.silent, p.level)
	}
	p.decide(now)
}

func (p *player) decide(now time.Time) {
	if p.gov.Decide(now) {
		p.levelled(now)
	}
}

// levelled follows the governor to another level.
func (p *player) levelled(now time.Time) {
	before := p.level
	p.level = p.gov.Level()
	if p.Metrics != nil {
		p.Metrics.RecordMove(p.position(now), p.level, p.gov.Why())
	}
	if p.level.Scale != before.Scale || p.level.Block != before.Block {
		p.layout(now)
	}
	if !p.level.Coarse() {
		p.coarse = time.Time{}
	} else if p.coarse.IsZero() {
		p.coarse = now
	}
}

// --- the end ---

func (p *player) over(now time.Time) (bool, time.Time) {
	if p.Still { // without a keyboard nobody could end it
		return p.Screen.Events() == nil && p.shown.Cells != nil && !p.ready && !p.writing, time.Time{}
	}
	if p.paused || p.fresh || p.waitPicture || p.next != nil || p.seekN >= 0 || p.ready || !p.cur.dry(p.after) {
		return false, time.Time{}
	}
	end := float64(p.after+1) / p.rate
	if p.sound != nil && p.positions != nil { // let the music end, but don't wait for a player that hangs
		end = max(end, p.Info.DurationSeconds+1)
	}
	left := end - p.position(now)
	if left <= 0 && p.Loop && p.after > 0 {
		p.goTo(now, 0)
		p.caption, p.captionUntil, p.telling, p.hinting = "", time.Time{}, false, false
		return false, now
	}
	if left <= 0 {
		return true, time.Time{}
	}
	if !p.clock.Running() {
		return false, time.Time{}
	}
	return false, now.Add(time.Duration(left * float64(time.Second)))
}

func (p *player) warn(format string, args ...any) {
	p.result.Warnings = append(p.result.Warnings, fmt.Sprintf(format, args...))
}

// --- the sound ---

// openSound gets the sound ready where the film stands.
func (p *player) openSound(now time.Time) {
	p.soundDue = time.Time{}
	if p.OpenSound == nil || p.sound != nil {
		return
	}
	s, err := p.OpenSound(p.ctx, max(0, p.position(now)))
	if err != nil {
		p.warn("no sound. %v", err)
		p.OpenSound = nil
		return
	}
	p.sound, p.positions, p.heard = s, s.Positions(), media.Position{}
	p.soundReady = true
	p.Screen.Watch(s.PID())
}

func (p *player) follow(pos media.Position) {
	if p.paused {
		return
	}
	p.result.SoundStarted = true
	if !p.waitSound.IsZero() || p.heard.At.IsZero() || p.waitPicture {
		p.waitSound = time.Time{}
		p.heard = pos
		if p.waitPicture {
			return
		}
		p.clock.Set(pos.At, pos.Seconds)
		p.clock.Run(pos.At, p.moving())
		return
	}
	if off := p.clock.Follow(pos.At, pos.Seconds); math.Abs(off) < 0.5 {
		p.heard = pos
	}
}

func (p *player) soundEnded() {
	if err := p.sound.Err(); err != nil {
		if p.result.SoundStarted {
			p.warn("the sound stopped. %v", err)
		} else {
			p.warn("no sound. %v", err)
			p.OpenSound = nil // don't try again after every seek
		}
	}
	p.sound, p.positions, p.soundReady = nil, nil, false
	p.waitSound = time.Time{}
	p.Screen.Watch(0)
}

func (p *player) stopSound() {
	if p.sound != nil {
		p.sound.Stop()
		p.sound, p.positions, p.soundReady = nil, nil, false
		p.Screen.Watch(0)
	}
	p.waitSound, p.heard = time.Time{}, media.Position{}
}

// --- the keys ---

func (p *player) event(e terminal.Event) error {
	now := time.Now()
	if e.Key == terminal.Answer {
		if f, busy, ok := p.link.answered(e.At); ok && f.n > 0 {
			p.drawn(f, busy, e.At)
		}
		return nil
	}
	if p.hinting {
		asked := p.asked
		p.show("", time.Time{})
		if e.Key == terminal.Rune && e.Rune == '?' && asked { // else they were there by themselves, and stay
			return nil
		}
	}
	pan := func(dx, dy float64) {
		p.view = p.view.panned(dx, dy, p.area, p.grid)
		p.changedView(now)
	}
	if p.Still && !p.stillKey(e) {
		return errQuit
	}
	switch e.Key {
	case terminal.Escape:
		return errQuit
	case terminal.Home:
		p.goTo(now, 0)
	case terminal.Left, terminal.Right, terminal.Up, terminal.Down:
		dx := map[terminal.Key]float64{terminal.Left: -1, terminal.Right: 1}[e.Key]
		dy := map[terminal.Key]float64{terminal.Up: 1, terminal.Down: -1}[e.Key]
		if e.Shift || p.Still {
			pan(dx, -dy)
			return nil
		}
		p.goTo(now, p.place(now)+5*dx+30*dy)
	case terminal.Rune:
		switch e.Rune {
		case 'q', 'Q':
			return errQuit
		case 3: // ctrl-c
			return errInterrupted
		case ' ':
			p.pause(now, !p.paused)
		case '+', '=':
			p.wall = p.view.zoom >= 0.99*p.closest()
			if !p.wall {
				p.view = p.view.zoomed(zoomStep, p.area)
			}
			p.changedView(now)
			p.wall = false
		case '-', '_':
			p.view = p.view.zoomed(1/zoomStep, p.area)
			p.changedView(now)
		case '0':
			p.view = view{1, 0.5, 0.5}
			p.changedView(now)
		case 'h':
			pan(-1, 0)
		case 'j':
			pan(0, 1)
		case 'k':
			pan(0, -1)
		case 'l':
			pan(1, 0)
		case 'r':
			p.nextLook(now, 1)
		case 'R':
			p.nextLook(now, len(p.Looks)-1)
		case '?':
			p.hint(now, true)
		case 12: // ctrl-l
			p.enc.Invalidate()
			p.redraw = true
		case 26: // ctrl-z
			if p.Suspend != nil {
				p.leave(p.Suspend)
			}
		}
	}
	return nil
}

// stillKey reports whether a key does something to a photo. All others put it away.
func (p *player) stillKey(e terminal.Event) bool {
	switch e.Key {
	case terminal.Left, terminal.Right, terminal.Up, terminal.Down:
		return true
	case terminal.Rune:
		return strings.ContainsRune("+=-_0hjklrR?\x03\x0c\x1a", e.Rune)
	}
	return false
}

func (p *player) changedView(now time.Time) {
	p.layout(now)
	if !p.clock.Running() || p.interval() > 0.1 { // the next frame is too far off to wait for
		p.redraw = true
	}
	p.say(now)
}

func (p *player) goTo(now time.Time, seconds float64) {
	if d := p.Info.DurationSeconds; d > 0 {
		if p.goesRound() && seconds >= d {
			seconds = math.Mod(seconds, d)
		} else if !p.goesRound() {
			seconds = min(seconds, d-1)
		}
	}
	p.seekN, p.base = frameAt(max(0, seconds), p.rate), 0
	p.stopSound()
	p.waitPicture = true
	p.clock.Run(now, false)
	p.clock.Set(now, float64(p.seekN)/p.rate)
	if p.OpenSound != nil {
		p.soundDue = now.Add(seekQuiet)
	}
	p.say(now)
}

func (p *player) pause(now time.Time, on bool) {
	if on == p.paused {
		return
	}
	p.clock.Run(now, false)
	p.paused = on
	if on && p.sound != nil && !p.soundReady {
		p.stopSound()
		p.soundDue = now.Add(seekQuiet) // have the rest ready
	}
	p.clock.Run(now, p.moving())
	p.quick = on
	if on {
		p.redraw = true // as well as it can be drawn
	}
	if p.level.Coarse() {
		p.layout(now)
	}
	p.say(now)
}

func (p *player) setLook(i int) error {
	if len(p.Looks) == 0 {
		return errors.New("nothing to paint with")
	}
	painter, err := p.Looks[i].New()
	if err != nil {
		return err
	}
	p.look, p.painter = i, painter
	p.gov.Repainted()
	return nil
}

// nextLook goes by steps through the looks, past those that this terminal can't show.
func (p *player) nextLook(now time.Time, step int) {
	for i := 1; i < len(p.Looks); i++ {
		if p.setLook((p.look+i*step)%len(p.Looks)) == nil {
			break
		}
	}
	p.changedView(now)
	p.redraw = true
}

func (p *player) resized(now time.Time) {
	cols, rows := p.Screen.Size()
	if cols == p.cols && rows == p.rows {
		return
	}
	p.cols, p.rows = cols, rows
	p.gov.Limit(cols * rows * p.CellRoom)
	p.enc.Resize(cols, rows)
	p.unpaint()
	p.layout(now)
	p.redraw = true
	if p.hinting { // other keys may fit now, or matter
		until, asked := p.captionUntil, p.asked
		p.show("", time.Time{})
		if p.hint(now, asked); p.hinting {
			p.captionUntil = until
		}
	}
}

// leave does something for which the film has to stand still and the screen isn't ours.
func (p *player) leave(do func() error) {
	now := time.Now()
	paused := p.paused
	p.pause(now, true)
	p.quick = false
	p.unpaint()
	if p.seekN < 0 && !p.waitPicture { // time spent asleep doesn't count
		p.clock.Set(now, float64(p.after)/p.rate)
	}
	_ = do()
	now = time.Now()
	p.returned = now
	p.link = link{}
	p.resized(now)
	p.enc.Invalidate()
	p.pause(now, paused)
	p.redraw = true
}

// say puts the status line at the bottom for a moment.
func (p *player) say(now time.Time) {
	p.noCloser = p.wall
	p.show(p.status(now), now.Add(captionTime))
	p.telling = true
}

func (p *player) status(now time.Time) string {
	var parts []string
	if !p.Still {
		at := clockText(p.place(now))
		if d := p.Info.DurationSeconds; d > 0 {
			at = clockText(min(p.place(now), d)) + " / " + clockText(d)
		}
		parts = append(parts, at)
	}
	parts = append(parts, p.Looks[p.look].Name)
	if p.Smaller != "" && p.cols < p.Looks[p.look].Wants {
		parts = append(parts, p.Smaller+" sharper")
	}
	if zoom := strings.TrimSuffix(fmt.Sprintf("%.1f", p.view.zoom), ".0") + "x"; p.noCloser {
		parts = append(parts, zoom+", no closer")
	} else if p.view.zoom != 1 {
		parts = append(parts, zoom)
	}
	if p.level.Every > 1 {
		parts = append(parts, fmt.Sprintf("%.0f fps", p.rate/float64(p.level.Every)))
	}
	if p.paused && !p.Still {
		parts = append(parts, "paused")
	} else if p.level.Coarse() {
		if p.gov.SlowLine() {
			parts = append(parts, "slow line")
		} else {
			parts = append(parts, "slow machine")
		}
	}
	return " " + strings.Join(parts, "  ") + " "
}

func (p *player) show(line string, until time.Time) {
	p.caption, p.captionUntil, p.recap = line, until, true
	p.telling, p.hinting, p.asked = false, false, false
}

// hint says what the keys do.
func (p *player) hint(now time.Time, asked bool) {
	p.hinted = true
	if line := hintLine(p.hints(), p.cols, p.Features.Draws); line != "" {
		p.show(line, now.Add(hintTime))
		p.hinting, p.asked = true, asked
	}
}

func clockText(seconds float64) string {
	s := int(max(0, seconds) + 0.001)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
