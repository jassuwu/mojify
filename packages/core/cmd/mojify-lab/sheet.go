package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/jass/mojify/packages/core/internal/score"
)

const (
	gap = 8
	// lead is how much film painters see before the moment on the sheet, because some remember.
	lead = 1.0
)

var (
	bright = [3]uint8{235, 235, 235}
	dim    = [3]uint8{150, 150, 155}
)

// job is a stretch of a clip at one width, and what to keep of it.
type job struct {
	clip string
	cols int
	at   float64
	n    int // frames, the first being the one at at

	st           *stage
	took         []moment
	filmW, filmH int
}

func (j *job) run(o options, painters []string) error {
	st, err := newStage(o, j.clip, j.cols, painters)
	if err != nil {
		return err
	}
	j.st, j.filmW, j.filmH = st, st.info.Width, st.info.Height
	st.film = [2]int{j.filmW, j.filmH}
	o.start = max(0, j.at-lead)
	first := int((j.at-o.start)*st.fps + 0.5)
	st.frames = first + j.n
	return st.play(o, j.clip, true, func(t int, some []moment) error {
		for i, m := range some {
			if t+i >= first {
				j.took = append(j.took, m)
			}
		}
		return nil
	})
}

// runAll does the jobs a few at a time.
func runAll(o options, painters []string, jobs []*job) error {
	errs := make([]error, len(jobs))
	var printing sync.Mutex
	spread(len(jobs), func(i int) {
		j := jobs[i]
		if errs[i] = j.run(o, painters); errs[i] == nil && len(j.took) < j.n {
			errs[i] = fmt.Errorf("%s ends before %.2f s", j.clip, j.at+float64(j.n)/j.st.fps)
		}
		if errs[i] != nil {
			return
		}
		printing.Lock()
		defer printing.Unlock()
		for k, a := range j.st.acts {
			if r := a.remarks(); r != "" {
				fmt.Printf("%s at %d columns, row %d: %s\n", clipName(j.clip), j.cols, k+2, r)
			}
		}
	})
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func clipName(path string) string { return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) }

// tile is a part of one moment, of the film (act -1) or an act, at a size for the sheet.
func (j *job) tile(m moment, act int, p part, w, h int) []uint8 {
	if act < 0 {
		return resize(m.film, j.filmW, j.filmH, p, w, h, true)
	}
	return resize(j.st.picture(nil, act, m), j.st.w, j.st.h, p, w, h, false)
}

// parts is what to show of each picture: all of it, and the close-up if there is one.
func (o options) parts() []part {
	if o.crop == (part{}) {
		return []part{whole}
	}
	if o.only {
		return []part{o.crop}
	}
	return []part{whole, o.crop}
}

// height of a part of a picture shown w pixels wide.
func (p part) height(w, pw, ph int) int {
	return max(1, int(float64(w)*p.h*float64(ph)/(p.w*float64(pw))+0.5))
}

// sheets makes one picture for each clip and moment: the film on top, a row for each painter, and a column
// for each width.
func sheets(o options, files []string) error {
	clips, out := files[:len(files)-1], files[len(files)-1]
	painters, names := o.disguise()
	var jobs []*job
	for _, clip := range clips {
		for _, at := range o.moments {
			for _, cols := range o.cols {
				jobs = append(jobs, &job{clip: clip, cols: cols, at: at, n: 1})
			}
		}
	}
	many := len(clips)*len(o.moments) > 1
	if many || filepath.Ext(out) == "" {
		if filepath.Ext(out) != "" {
			return fmt.Errorf("%d pictures don't fit in one file: give a folder", len(clips)*len(o.moments))
		}
		if err := os.MkdirAll(out, 0o755); err != nil {
			return err
		}
	}
	if err := runAll(o, painters, jobs); err != nil {
		return err
	}
	for ; len(jobs) > 0; jobs = jobs[len(o.cols):] {
		path := out
		if filepath.Ext(out) == "" {
			path = filepath.Join(out, fmt.Sprintf("%s-%gs.png", clipName(jobs[0].clip), jobs[0].at))
		}
		if err := sheet(o, jobs[:len(o.cols)], names, path); err != nil {
			return err
		}
		fmt.Println(path)
	}
	if filepath.Ext(out) == "" {
		out = filepath.Join(out, "sheet.png")
	}
	return keep(o, out, painters, names)
}

func sheet(o options, jobs []*job, names []string, path string) error {
	parts := o.parts()
	columns := len(jobs) * len(parts)
	rowH := 0
	for _, p := range parts {
		rowH = max(rowH, p.height(o.tile, jobs[0].filmW, jobs[0].filmH))
	}
	rowH += bar
	if o.diff {
		columns += len(jobs)
	}
	rows := len(names) + 1
	c := newCanvas(columns*(o.tile+gap)+gap, bar+rows*rowH+gap)
	if err := c.write(gap, 4, c.w, fmt.Sprintf("%s at %g s", clipName(jobs[0].clip), jobs[0].at), dim); err != nil {
		return err
	}
	var mu sync.Mutex
	var firstErr error
	per := columns / len(jobs)
	spread(rows*columns, func(k int) {
		row, col := k/columns, k%columns
		j, kind := jobs[col/per], col%per
		label, colour := "film", dim
		if row > 0 {
			label, colour = fmt.Sprintf("%s   %d columns", names[row-1], j.cols), bright
		}
		var pix []uint8
		w, h := o.tile, 0
		switch {
		case kind < len(parts):
			h = parts[kind].height(w, j.filmW, j.filmH)
			pix = j.tile(j.took[0], row-1, parts[kind], w, h)
			if parts[kind] != whole {
				label += ", closer"
			}
		case row == 0:
			return
		default:
			h = whole.height(w, j.filmW, j.filmH)
			label += ", what an eye at 55 cm misses"
			pix = j.heat(o, row-1, w, h)
		}
		mu.Lock()
		defer mu.Unlock()
		x, y := gap+col*(o.tile+gap), bar+row*rowH
		c.paste(x, y+bar, pix, w, h)
		if err := c.write(x, y+4, o.tile, label, colour); err != nil {
			firstErr = err
		}
	})
	if firstErr != nil {
		return firstErr
	}
	return writePNG(path, c.pix, c.w, c.h)
}

// heat shows where an act differs from the film for the near eye: black where it doesn't.
func (j *job) heat(o options, act int, w, h int) []uint8 {
	film := resize(j.took[0].film, j.filmW, j.filmH, whole, j.st.w, j.st.h, true)
	d, dw, dh := score.Map(film, j.st.picture(nil, act, j.took[0]), j.st.w, j.st.h, float64(o.cellW), score.Near)
	pix := make([]uint8, dw*dh*3)
	for i, v := range d {
		// Black, red, yellow, white, evenly.
		for c := range 3 {
			pix[i*3+c] = uint8(255 * min(1, max(0, v*3-float32(c))))
		}
	}
	return resize(pix, dw, dh, whole, w, h, false)
}

// strip shows frames that follow each other: a row for the film and each painter, time running to the right.
func strip(o options, files []string) error {
	if len(files) != 2 || len(o.moments) != 1 || len(o.cols) != 1 {
		return fmt.Errorf("a strip is one clip, one -at and one -cols")
	}
	painters, names := o.disguise()
	n := o.count
	if o.diff {
		n++ // to have something to compare the first with
	}
	j := &job{clip: files[0], cols: o.cols[0], at: o.moments[0], n: n}
	if err := runAll(o, painters, []*job{j}); err != nil {
		return err
	}
	p := whole
	if o.crop != (part{}) {
		p = o.crop
	}
	w := o.tile
	h := p.height(w, j.filmW, j.filmH)
	bands := 1
	if o.diff {
		bands = 2
	}
	rows := len(names) + 1
	c := newCanvas(o.count*(w+2)+2*gap, bar+rows*(bar+bands*(h+2)))
	title := fmt.Sprintf("%s from %g s, %d columns, every frame (%.4g a second)", clipName(j.clip), j.at, j.cols, j.st.fps)
	if o.diff {
		title += ". under each row: change since the frame before, four times as strong"
	}
	if err := c.write(gap, 4, c.w, title, dim); err != nil {
		return err
	}
	tiles := make([][]uint8, rows*n)
	spread(len(tiles), func(k int) { tiles[k] = j.tile(j.took[k%n], k/n-1, p, w, h) })
	for r := range rows {
		label, colour := "film", dim
		if r > 0 {
			label, colour = names[r-1], bright
		}
		y := bar + r*(bar+bands*(h+2))
		if err := c.write(gap, y+4, c.w, label, colour); err != nil {
			return err
		}
		for i := range o.count {
			now := tiles[r*n+n-o.count+i]
			x := gap + i*(w+2)
			c.paste(x, y+bar, now, w, h)
			if o.diff {
				was := tiles[r*n+i]
				d := make([]uint8, len(now))
				for k := range d {
					d[k] = uint8(min(255, max(0, 128+4*(int(now[k])-int(was[k])))))
				}
				c.paste(x, y+bar+h+2, d, w, h)
			}
		}
	}
	if err := writePNG(files[1], c.pix, c.w, c.h); err != nil {
		return err
	}
	fmt.Println(files[1])
	return keep(o, files[1], painters, names)
}

func parsePart(s string) (part, error) {
	if s == "" {
		return part{}, nil
	}
	var v []float64
	for _, f := range strings.Split(s, ",") {
		x, err := strconv.ParseFloat(f, 64)
		if err != nil {
			return part{}, err
		}
		v = append(v, x)
	}
	if len(v) != 4 || v[0] < 0 || v[1] < 0 || v[2] <= 0 || v[3] <= 0 || v[0]+v[2] > 1 || v[1]+v[3] > 1 {
		return part{}, fmt.Errorf("-crop %s: want left,top,width,height as shares of the picture, like 0.5,0.1,0.25,0.4", s)
	}
	return part{v[0], v[1], v[2], v[3]}, nil
}
