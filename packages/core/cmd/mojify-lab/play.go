package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jass/mojify/packages/core/internal/media"
	"github.com/jass/mojify/packages/core/internal/score"
	"github.com/jass/mojify/packages/core/internal/vt"
	"github.com/jass/mojify/packages/core/internal/vt/pty"
	"github.com/jass/mojify/packages/core/internal/vt/tape"
)

// play runs the real program in a terminal of ours, or takes a tape of it, and says what a viewer saw.
func play(o options, files []string) error {
	clip := files[0]
	var tp *tape.Tape
	var err error
	if o.from != "" {
		if tp, err = tape.Load(o.from); err != nil {
			return err
		}
	} else {
		if tp, err = perform(o, clip); err != nil {
			return err
		}
		if o.save != "" {
			if err := tp.Save(o.save); err != nil {
				return err
			}
			if tp.Spoiled > 0 {
				fmt.Printf("%d bytes were not text and are lost in %s\n", tp.Spoiled, o.save)
			}
		}
	}
	if tp.Lab == nil {
		return fmt.Errorf("%s was not made by mojify-lab play, so nobody knows which frames are on it", o.from)
	}
	o.start, o.dur = tp.Lab.Start, tp.Lab.Seconds
	info, err := media.Probe(clip)
	if err != nil {
		return err
	}
	scr, err := newScreen(o)
	if err != nil {
		return err
	}
	shows, term := watch(tp)
	small, err := newScreen(options{cellW: 8, cellH: 16, contrast: 1})
	if err != nil {
		return err
	}
	t := clock(&reader{scr: small}, shows, info.FPS, tp.Lab.Card)
	tellTiming(tp, shows, term, t)
	if !t.found || len(t.shown) == 0 {
		return fmt.Errorf("no picture found on the terminal")
	}
	st := &stage{info: info, fps: info.FPS, scr: scr}
	st.grid.Cols, st.grid.Rows = t.box.w, t.box.h
	st.w, st.h = t.box.w*o.cellW, t.box.h*o.cellH
	if err := judgePlay(o, clip, st, shows, t); err != nil {
		return err
	}
	if len(files) > 1 {
		return filmPlay(o, clip, files[1], tp, shows, t)
	}
	return nil
}

// perform makes the clip with the clock and records the program playing it.
func perform(o options, clip string) (*tape.Tape, error) {
	who, err := vt.PersonaByName(o.term)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "mojify-lab-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	bin := o.bin
	if bin == "" {
		bin = filepath.Join(dir, "mojify")
		if out, err := exec.Command("go", "build", "-o", bin, "github.com/jass/mojify/packages/core/cmd/mojify").CombinedOutput(); err != nil {
			return nil, fmt.Errorf("can't build mojify here, so give one with -bin: %s", out)
		}
	}
	if bin, err = filepath.Abs(bin); err != nil {
		return nil, err
	}
	film := filepath.Join(dir, "film.mp4")
	card, info, err := withClock(o, clip, film, o.sound)
	if err != nil {
		return nil, err
	}
	args := []string{"play"}
	if !o.sound {
		args = append(args, "--no-audio")
	}
	args = append(append(args, strings.Fields(o.args)...), film)
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = surroundings(dir, who)
	seconds := info.DurationSeconds - o.start
	if o.dur > 0 {
		seconds = min(seconds, o.dur)
	}
	size := pty.Size{Cols: o.sizeW, Rows: o.sizeH, Width: o.sizeW * o.cellW, Height: o.sizeH * o.cellH}
	tp, complaints, err := record(cmd, size, who, o.rate, time.Duration((2*seconds+10)*float64(time.Second)))
	if err != nil {
		return nil, fmt.Errorf("mojify %s: %w\n%s", strings.Join(args, " "), err, complaints)
	}
	if complaints = strings.TrimSpace(complaints); complaints != "" {
		fmt.Printf("it said: %s\n", complaints)
	}
	tp.Lab = &tape.Lab{Start: o.start, Seconds: o.dur, Card: card, Rate: o.rate}
	return tp, nil
}

// draws is what terminals have, by TERM_PROGRAM, as in docs/terminals.md. The rest show a box, or a letter
// from some other font that doesn't fit.
var draws = map[string]string{"ghostty": "octants", "vscode": "quadrants", "Apple_Terminal": "quadrants"}

func tellTiming(tp *tape.Tape, shows []showing, term *vt.Terminal, t timing) {
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	sent := 0
	for _, c := range tp.Chunks {
		if c.Kind == 'o' {
			sent += len(c.Data)
		}
	}
	rate := "as fast as it comes"
	if tp.Lab.Rate > 0 {
		rate = fmt.Sprintf("%g kB/s at most", tp.Lab.Rate)
	}
	fmt.Printf("terminal     %dx%d, %s, reading %s. machine load now: %s\n", tp.Width, tp.Height, tp.Env["TERM_PROGRAM"]+" "+tp.Env["TERM"], rate, load())
	if t.found {
		fmt.Printf("picture      %dx%d cells at %d,%d, first seen after %.0f ms\n", t.box.w, t.box.h, t.box.x, t.box.y, ms(t.first))
	}
	if n := len(t.shown); n > 0 {
		last := shows[t.shown[n-1]].frame
		fmt.Printf("frames       %d of %d shown, %d never seen, %d times backwards\n", n, last-t.card+1, last-t.card+1-n, t.back)
		fmt.Printf("gaps         p50 %.1f  p95 %.1f  max %.1f ms, the film's own is %.1f\n", ms(quantile(t.gaps, .5)), ms(quantile(t.gaps, .95)), ms(quantile(t.gaps, 1)), 1000/t.fps)
		fmt.Printf("late by      p50 %.1f  p95 %.1f  max %.1f ms, counted from the most punctual tenth\n", ms(quantile(t.lags, .5)), ms(quantile(t.lags, .95)), ms(quantile(t.lags, 1)))
		fmt.Printf("bytes        p50 %.1f  p95 %.1f  max %.1f kB a frame, %.2f MB in all\n", float64(quantile(t.bytes, .5))/1e3, float64(quantile(t.bytes, .95))/1e3, float64(quantile(t.bytes, 1))/1e3, float64(sent)/1e6)
		if t.half+t.others > 0 {
			fmt.Printf("other        %d updates without a new frame, %d seen half drawn\n", t.others, t.half)
		}
	}
	if level, ok := draws[tp.Env["TERM_PROGRAM"]]; ok && t.found {
		allowed, _ := shapeSet(level)
		cells, boxes, which := 0, 0, map[rune]bool{}
		for _, i := range t.shown {
			for _, c := range t.box.cut(shows[i].screen).Cells {
				cells++
				if shapesOf[c.Ch]&allowed == 0 && !c.Wide && !c.Cont {
					boxes++
					which[c.Ch] = true
				}
			}
		}
		if boxes > 0 {
			some := ""
			for r := range which {
				if some += string(r); len(which) > 12 && len(some) > 36 {
					break
				}
			}
			fmt.Printf("problem      %.1f%% of the picture is characters this terminal doesn't have: %s\n", 100*float64(boxes)/float64(cells), some)
		}
	}
	bad := map[string]int{}
	var order []string
	for _, p := range term.Problems() {
		k := p.Kind.String() + ": " + p.Why
		if bad[k]++; bad[k] == 1 {
			order = append(order, k)
		}
	}
	for i, k := range order {
		if i == 8 {
			fmt.Printf("             and %d more\n", len(order)-i)
			break
		}
		fmt.Printf("%-12s %s (%d times)\n", "problem", k, bad[k])
	}
	if len(order) == 0 {
		fmt.Println("sequences    all of them ones that every terminal understands")
	}
}

// judgePlay scores the screen against the film twice: by the clock on the wall, as somebody watching saw it,
// and with every frame that was shown compared to its own, as if it had been on time.
func judgePlay(o options, clip string, st *stage, shows []showing, t timing) error {
	who, err := eyes(o.eyes)
	if err != nil {
		return err
	}
	h := clockTop(st.h) / 8 * 8 // the clock is not part of the film
	meter := score.NewMeter(st.w, h, float64(o.cellW), st.fps, 2, who...)
	film, err := decode(clip, o, st.w, st.h)
	if err != nil {
		return err
	}
	defer film.stop()
	end := shows[t.shown[len(t.shown)-1]].frame
	paired := -1
	next := 0 // into t.shown
	// Start when the film has: a first frame that comes late would be judged by the white card before it.
	begin := 0
	for begin+t.card < end && seen(shows, t.middle(begin+t.card)) < t.shown[0] {
		begin++
	}
	for k := begin; k+t.card <= end; {
		type pair struct {
			film         []uint8
			seen, paired int
		}
		var some []pair
		for ; len(some) < batch && k+t.card <= end; k++ {
			f, err := film.at(k)
			if err != nil {
				if err := ended(err, k); err != nil {
					return err
				}
				end = -1
				break
			}
			for next < len(t.shown) && shows[t.shown[next]].frame <= k+t.card {
				paired = t.shown[next]
				next++
			}
			now := seen(shows, t.middle(k+t.card))
			some = append(some, pair{f.Data, max(now, 0), max(paired, t.shown[0])})
		}
		sights := [3][]score.Sight{}
		for i := range sights {
			sights[i] = make([]score.Sight, len(some))
		}
		first := k - len(some)
		spread(3*len(some), func(n int) {
			i, p := n/3, some[n/3]
			pix := p.film
			if kind := n % 3; kind > 0 {
				pix = st.scr.Draw(nil, t.box.cut(shows[[]int{0, p.seen, p.paired}[kind]].screen))
			}
			sights[n%3][i] = meter.See(first-begin+i, pix[:st.w*h*3])
		})
		meter.Judge(sights[0], sights[1], sights[2])
	}
	for e, eye := range who {
		a, b := meter.Result(e, 0), meter.Result(e, 1)
		fmt.Printf("%-12s likeness %.1f, flicker %.2f as seen. on time it would be %.1f and %.2f\n", eye.Name, a.Likeness, a.Flicker, b.Likeness, b.Flicker)
	}
	return nil
}

// filmPlay makes a video of the terminal as it was, beside the film as it should have been.
func filmPlay(o options, clip, out string, tp *tape.Tape, shows []showing, t timing) error {
	o.cellW, o.cellH = o.cellW/2, o.cellH/2
	scr, err := newScreen(o)
	if err != nil {
		return err
	}
	w, h := tp.Width*o.cellW, tp.Height*o.cellH
	bw, bh := t.box.w*o.cellW, t.box.h*o.cellH
	film, err := decode(clip, o, bw, bh)
	if err != nil {
		return err
	}
	defer film.stop()
	left := w + gap
	if o.noSource {
		left = 0
	}
	c := newCanvas((left+w+1)&^1, (h+1)&^1)
	enc, err := newEncoder(out, c.w, c.h, o.hz)
	if err != nil {
		return err
	}
	begin := shows[t.shown[0]].at
	until := shows[t.shown[len(t.shown)-1]].at + t.after(1)
	was := -1
	var pix []uint8
	for n := 0; ; n++ {
		at := begin + time.Duration(float64(n)/o.hz*float64(time.Second))
		if at > until {
			break
		}
		if i := seen(shows, at); i != was {
			was = i
			pix = scr.Draw(pix, shows[i].screen)
			c.paste(left, 0, pix, w, h)
		}
		if !o.noSource {
			k := int((at-t.zero).Seconds()*t.fps) - t.card
			if f, err := film.at(max(0, k)); err == nil {
				c.paste(t.box.x*o.cellW, t.box.y*o.cellH, f.Data, bw, bh)
			}
		}
		if err := enc.write(c.pix); err != nil {
			return err
		}
	}
	fmt.Println(out)
	return enc.close()
}

// load is how busy the machine is, because a slow frame may be somebody else's fault.
func load() string {
	out, err := exec.Command("uptime").Output()
	if err != nil {
		return "unknown"
	}
	s := string(out)
	if i := strings.LastIndex(s, ":"); i >= 0 {
		return strings.TrimSpace(s[i+1:])
	}
	return "unknown"
}
