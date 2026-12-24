package player

import (
	"bytes"
	"context"
	"math"

	"github.com/jass/mojify/packages/core/internal/media"
)

type opener func(context.Context, media.PictureOptions) (Film, error)

// rounds is a film that begins again when it is over. What fits into memory is only decoded once; for
// the rest the next decoder is started a little before the present one is through.
type rounds struct {
	ctx  context.Context
	open opener
	o    media.PictureOptions

	film, ahead Film
	n           int // pictures read in this round
	nearly      int // from this one on the next round has to be got ready

	kept     [][]byte // this round's pictures so far; one that stays is there several times
	room     int      // bytes left for more of them
	whole    bool     // kept is all there is
	last     []byte
	standing int // how many times in a row the same picture has come
}

var roundsMemory = 96 << 20 // bytes; a variable for the tests

func startRounds(ctx context.Context, open opener, o media.PictureOptions) (*rounds, error) {
	film, err := open(ctx, o)
	if err != nil {
		return nil, err
	}
	r := &rounds{ctx: ctx, open: open, o: o, film: film}
	r.begin()
	return r, nil
}

func (r *rounds) begin() {
	rate := r.o.Info.Rate.Float()
	r.n = 0
	r.nearly = max(1, int(math.Round((r.o.Info.DurationSeconds-r.o.At-1)*rate)))
	r.kept, r.room = nil, 0
	if r.o.At == 0 { // half a round is of no use later
		r.room = roundsMemory
	}
}

// Read is Film's. again is true for the first picture of every round but the first one.
func (r *rounds) Read(buf []byte) (picture []byte, again bool, err error) {
	if r.whole {
		if again = r.n == len(r.kept); again {
			r.n = 0
		}
		p := r.kept[r.n]
		r.n++
		r.count(p)
		return append(buf[:0], p...), again, nil
	}
	for tries := 0; ; tries++ {
		picture, err = r.film.Read(buf)
		if err == nil {
			r.n++
			r.count(picture)
			r.keep(picture)
			if r.n >= r.nearly && r.ahead == nil && r.room == 0 {
				o := r.o
				o.At = 0
				r.ahead, _ = r.open(r.ctx, o)
			}
			return picture, again, nil
		}
		if r.ctx.Err() != nil || tries > 0 || r.n == 0 && r.o.At == 0 {
			return nil, false, err // there is nothing in it
		}
		r.film.Close()
		if r.room > 0 && r.n > 0 {
			r.whole = true
			r.film = nil
			return r.Read(buf)
		}
		r.o.At = 0
		if r.film, r.ahead = r.ahead, nil; r.film == nil {
			if r.film, err = r.open(r.ctx, r.o); err != nil {
				return nil, false, err
			}
		}
		r.begin()
		again = true
	}
}

func (r *rounds) count(p []byte) {
	if r.last != nil && bytes.Equal(r.last, p) {
		r.standing++
		return
	}
	r.standing = 0
	r.last = append(r.last[:0], p...)
}

func (r *rounds) keep(p []byte) {
	switch {
	case r.room == 0:
	case r.standing > 0 && len(r.kept) > 0:
		r.kept = append(r.kept, r.kept[len(r.kept)-1])
	case len(p) >= r.room:
		r.kept, r.room = nil, 0
	default:
		r.room -= len(p)
		r.kept = append(r.kept, bytes.Clone(p))
	}
}

func (r *rounds) Complaint() string {
	if r.film == nil {
		return ""
	}
	return r.film.Complaint()
}

func (r *rounds) Close() {
	for _, f := range []Film{r.film, r.ahead} {
		if f != nil {
			f.Close()
		}
	}
}

// once is a film that is read a single time, in the shape of rounds.
type once struct{ Film }

func (o once) Read(buf []byte) ([]byte, bool, error) {
	p, err := o.Film.Read(buf)
	return p, false, err
}
