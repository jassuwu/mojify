package player

import (
	"context"
	"errors"
	"io"
	"math"
	"time"

	"github.com/jass/mojify/packages/core/internal/media"
	"github.com/jass/mojify/packages/core/internal/render"
)

// Film is a run of raw frames; media.Picture is one.
type Film interface {
	Read(buf []byte) ([]byte, error)
	Complaint() string
	Close()
}

// raw is a decoded frame. Frame n belongs at n divided by the rate.
type raw struct {
	n     int
	frame render.RGBFrame
	area  media.Area
	far   render.RGBFrame // all of the picture, coarse, if the frame isn't that itself
	// base is the number of the film's own first frame. It isn't 0 once a film has begun again.
	base int
	// standing: so many frames before this one were the same picture.
	standing int
}

// feed is one decoder and the frames it has ready.
type feed struct {
	options media.PictureOptions
	first   int // number of its first frame
	opened  time.Time

	in        chan raw // closed at the end
	free      chan []byte
	err       error  // why it ended, valid once in is closed
	complaint string // what it said although it ended well, likewise
	cancel    context.CancelFunc
	gone      chan struct{}

	queue []raw
	got   int
	ended bool
}

const (
	feedMemory = 64 << 20
	maxQueue   = 10
)

// startFeed starts a decoder whose first frame is number first. base is the number the film itself
// began with, and round makes it begin again whenever it is over.
func startFeed(ctx context.Context, open opener, o media.PictureOptions, first, base int, round bool) *feed {
	ctx, cancel := context.WithCancel(ctx)
	buffers := min(maxQueue+3, max(5, feedMemory/(o.Width*(o.Height+o.Far)*3+1)))
	f := &feed{
		options: o, first: first, opened: time.Now(), cancel: cancel,
		in: make(chan raw), free: make(chan []byte, buffers), gone: make(chan struct{}),
	}
	for i := 0; i < buffers; i++ {
		f.free <- nil
	}
	go f.run(ctx, open, base, round)
	return f
}

func (f *feed) run(ctx context.Context, open opener, base int, round bool) {
	defer close(f.gone)
	defer close(f.in)
	var film interface {
		Read(buf []byte) (picture []byte, again bool, err error)
		Complaint() string
		Close()
	}
	var goesRound *rounds
	if round {
		r, err := startRounds(ctx, open, f.options)
		if err != nil {
			f.err = err
			return
		}
		film, goesRound = r, r
	} else {
		one, err := open(ctx, f.options)
		if err != nil {
			f.err = err
			return
		}
		film = once{one}
	}
	defer film.Close()
	for n := f.first; ; n++ {
		var buf []byte
		select {
		case <-ctx.Done():
			return
		case buf = <-f.free:
		}
		buf, again, err := film.Read(buf)
		if err != nil {
			if !errors.Is(err, io.EOF) && ctx.Err() == nil {
				f.err = err
			} else if f.complaint = film.Complaint(); f.complaint != "" && n == f.first {
				f.err = errors.New(f.complaint) // it said it was fine, but there was nothing
			}
			return
		}
		o, near := f.options, f.options.Width*f.options.Height*3
		r := raw{n: n, frame: render.NewRGBFrame(o.Width, o.Height, buf[:near]), area: o.Area}
		if o.Far > 0 {
			r.far = render.NewRGBFrame(o.Width, o.Far, buf[near:])
		}
		if again {
			base = n
		}
		if r.base = base; goesRound != nil {
			r.standing = goesRound.standing
		}
		select {
		case <-ctx.Done():
			return
		case f.in <- r:
		}
	}
}

// more is where the next frame comes from, or nil if there is no need for one.
func (f *feed) more() <-chan raw {
	if f == nil || f.ended || len(f.queue) >= maxQueue {
		return nil
	}
	return f.in
}

func (f *feed) take(r raw, ok bool) {
	if !ok {
		f.ended = true
		return
	}
	f.got++
	f.queue = append(f.queue, r)
}

// newest is the number of the last frame decoded so far.
func (f *feed) newest() int { return f.first + f.got - 1 }

func (f *feed) recycle(r raw) {
	select {
	case f.free <- r.frame.Data:
	default:
	}
}

// next takes the frame to show at position at (in frames, with a fraction), giving back those that are
// too late. every leaves out all but one frame in so many. It returns a frame from the future when the
// present one is already on the screen; after is that one's number.
func (f *feed) next(at float64, after, every int) (r raw, dropped int, ok bool) {
	pick := -1
	for i, q := range f.queue {
		if q.n <= after || q.n%every != 0 {
			continue
		}
		if pick >= 0 && float64(q.n) > at {
			break
		}
		pick = i
		if float64(q.n) > at {
			break
		}
	}
	// What can never be shown goes, even if there is nothing to show yet.
	keep := pick
	if pick < 0 {
		for keep = 0; keep < len(f.queue) && (f.queue[keep].n <= after || f.queue[keep].n%every != 0); keep++ {
		}
	}
	for i := 0; i < keep; i++ {
		if q := f.queue[i]; q.n > after && q.n%every == 0 {
			dropped++
		}
		f.recycle(f.queue[i])
	}
	if pick >= 0 {
		r, ok = f.queue[pick], true
		keep++
	}
	f.queue = append(f.queue[:0], f.queue[keep:]...)
	return r, dropped, ok
}

func (f *feed) close() {
	if f != nil {
		f.cancel()
	}
}

// frameAt is the number of the frame on screen at a time.
func frameAt(seconds, rate float64) int { return int(math.Floor(seconds*rate + 1e-6)) }
