package main

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/image/font/opentype"

	"github.com/jass/mojify/packages/core/internal/exporter/fonts"
	"github.com/jass/mojify/packages/core/internal/media"
	"github.com/jass/mojify/packages/core/internal/paint"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/score"
	"github.com/jass/mojify/packages/core/internal/screen"
	"github.com/jass/mojify/packages/core/internal/terminal"
	"github.com/jass/mojify/packages/core/internal/vt"
)

// act is one painter, or one of the references, playing a clip.
type act struct {
	name    string
	plays   string         // the name without damage
	painter render.Painter // nil for the references
	damage  damage
	before  []shown // for damage that needs the past

	sample [2]int
	prev   []render.Cell
	out    terminal.Presenter
	sent   counter

	frames, cells, changed   int
	wall, cpu                time.Duration
	strangers                map[rune]bool // characters the terminal wouldn't have
	recoloured               bool          // colours the terminal wouldn't have
	wrote                    int
	startupWall, startupCost time.Duration
}

type counter struct{ n int }

func (c *counter) Write(p []byte) (int, error) { c.n += len(p); return len(p), nil }

// stage is one clip at one width, with everybody who plays it.
type stage struct {
	info media.Info
	grid render.Grid
	w, h int // of the screen in pixels
	fps  float64
	film [2]int // size to have the film in
	// frames is how many to play, 0 for all.
	frames int
	near   nearest
	acts   []*act
	scr    *screen.Screen
}

func newStage(o options, clip string, cols int, names []string) (*stage, error) {
	info, err := media.Probe(clip)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", clip, err)
	}
	st := &stage{info: info, fps: info.FPS}
	st.grid = render.FitGrid(render.InputSize{Width: info.Width, Height: info.Height}, render.TerminalSize{Cols: cols, Rows: 10000})
	st.w, st.h = st.grid.Cols*o.cellW, st.grid.Rows*o.cellH
	st.film = [2]int{st.w, st.h}
	st.near = nearest{}
	if st.scr, err = newScreen(o); err != nil {
		return nil, err
	}
	for _, name := range names {
		a := &act{name: name, strangers: map[rune]bool{}}
		if name, a.damage, err = parseDamage(name); err != nil {
			return nil, err
		}
		a.plays = name
		switch name {
		case "film", "blank", "black":
			a.sample = [2]int{st.w, st.h}
		case "ideal": // eight squares to a cell, each with a colour of its own: more than a terminal can do
			a.sample = [2]int{st.grid.Cols * 2, st.grid.Rows * 4}
		default:
			if a.painter, err = paint.New(name, paint.Options{CellW: o.cellW, CellH: o.cellH, Shapes: o.shapes, Colors: o.colors, Contrast: float32(o.contrast)}); err != nil {
				return nil, err
			}
			a.sample[0], a.sample[1] = a.painter.SampleSize(st.grid)
			if a.sample[0] == 0 { // as the player does
				a.sample[0] = min(info.Width, 640)
				a.sample[1] = max(1, a.sample[0]*info.Height/info.Width)
			}
			a.out = terminal.Presenter{Out: &a.sent}
		}
		st.acts = append(st.acts, a)
	}
	return st, nil
}

// moment is what everybody shows for one frame of the film.
type moment struct {
	film  []uint8 // at the stage's film size
	shown []shown
}

type shown struct {
	cells  render.CharacterFrame
	sample render.RGBFrame // for the references
	frame  int
}

// batch is how many moments are worked on together. Painters go one after the other, because they keep
// state and are timed; everything after them is spread over the processors.
const batch = 6

// play runs the clip through every act in step and hands over a few moments at a time, in order.
func (st *stage) play(o options, clip string, withFilm bool, each func(first int, some []moment) error) error {
	feeds := map[[2]int]*feed{}
	defer func() {
		for _, f := range feeds {
			f.stop()
		}
	}()
	get := func(size [2]int, t int) (render.RGBFrame, error) {
		f := feeds[size]
		if f == nil {
			var err error
			if f, err = decode(clip, o, size[0], size[1]); err != nil {
				return render.RGBFrame{}, err
			}
			feeds[size] = f
		}
		return f.at(t)
	}
	next := func(t int) (moment, error) {
		var m moment
		if withFilm {
			frame, err := get(st.film, t)
			if err != nil {
				return m, err
			}
			m.film = frame.Data
		}
		for _, a := range st.acts {
			frame, err := get(a.sample, t)
			if err != nil {
				return m, err
			}
			s, err := a.show(o, st, frame)
			if err != nil {
				return m, err
			}
			if a.damage.kind == "stale" {
				a.before = append(a.before, s)
				s = a.before[max(0, len(a.before)-1-int(a.damage.strength))]
			}
			s.frame = t
			m.shown = append(m.shown, s)
		}
		return m, nil
	}
	var some []moment
	for t := 0; ; t++ {
		m, err := moment{}, io.EOF
		if st.frames == 0 || t < st.frames {
			m, err = next(t)
		}
		if err == nil {
			some = append(some, m)
		}
		if len(some) == batch || err != nil && len(some) > 0 {
			if err := each(t+1-len(some), some); err != nil {
				return err
			}
			some = nil
		}
		if err != nil {
			return ended(err, t)
		}
	}
}

// picture is what act number i shows, in packed RGB, in dst if it is large enough. It may be called for
// several at once.
func (st *stage) picture(dst []uint8, i int, m moment) []uint8 {
	a := st.acts[i]
	if a.painter == nil {
		dst = st.reference(a.plays, dst, m.shown[i].sample)
	} else {
		dst = st.scr.Draw(dst, m.shown[i].cells)
	}
	if a.damage.kind != "" {
		a.damage.do(dst, st.w, st.h, m.shown[i].frame, float64(st.scr.CellW)/score.CellPoints)
	}
	return dst
}

// spread runs f for 0 to n-1, four at a time.
func spread(n int, f func(i int)) {
	var wg sync.WaitGroup
	var next atomic.Int64
	for range min(4, n) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				f(i)
			}
		}()
	}
	wg.Wait()
}

func ended(err error, frames int) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		if frames == 0 {
			return fmt.Errorf("no frames: does the clip reach -ss?")
		}
		return nil
	}
	return err
}

func (a *act) show(o options, st *stage, in render.RGBFrame) (shown, error) {
	a.frames++
	if a.painter == nil {
		return shown{sample: in}, nil
	}
	wall, cpu := time.Now(), cpuTime()
	frame := a.painter.Paint(in, st.grid)
	w, c := time.Since(wall), cpuTime()-cpu
	if a.frames == 1 { // tables are often built on the first frame
		a.startupWall, a.startupCost = w, c
	} else {
		a.wall += w
		a.cpu += c
	}
	if frame.Width != st.grid.Cols || frame.Height != st.grid.Rows || len(frame.Cells) != st.grid.Cols*st.grid.Rows {
		return shown{}, fmt.Errorf("%s painted %dx%d cells for a grid of %dx%d", a.name, frame.Width, frame.Height, st.grid.Cols, st.grid.Rows)
	}
	for i, cell := range frame.Cells {
		if s := shapesOf[cell.Ch]; s&o.shapes == 0 && !cell.Cont && !cell.Wide {
			a.strangers[cell.Ch] = true
		}
		fitted, changed := st.near.fit(cell, o.colors)
		if changed {
			a.recoloured = true
			frame.Cells[i] = fitted
		}
		if a.prev != nil && !vt.SameLook(a.prev[i], fitted) {
			a.changed++
		}
	}
	if a.prev != nil {
		a.cells += len(frame.Cells)
	}
	a.prev = append(a.prev[:0], frame.Cells...)
	before := a.sent.n
	if err := a.out.Present(frame); err != nil {
		return shown{}, err
	}
	if a.frames > 1 { // the first frame is always sent whole
		a.wrote += a.sent.n - before
	}
	return shown{cells: frame}, nil
}

// remarks says what the painter did that the terminal it was given can't show.
func (a *act) remarks() string {
	var notes []string
	if len(a.strangers) > 0 {
		sample := ""
		for r := range a.strangers {
			if sample += string(r); len(sample) > 20 {
				break
			}
		}
		notes = append(notes, fmt.Sprintf("%d characters outside -shapes, like %s", len(a.strangers), sample))
	}
	if a.recoloured {
		notes = append(notes, "colours outside -colors, shown as the nearest")
	}
	return strings.Join(notes, "; ")
}

func (st *stage) reference(name string, dst []uint8, in render.RGBFrame) []uint8 {
	if cap(dst) < st.w*st.h*3 {
		dst = make([]uint8, st.w*st.h*3)
	}
	dst = dst[:st.w*st.h*3]
	switch name {
	case "film":
		copy(dst, in.Data)
	case "black":
		clear(dst)
	case "blank":
		var sum [3]int
		for i, v := range in.Data {
			sum[i%3] += int(v)
		}
		n := len(in.Data) / 3
		for i := range dst {
			dst[i] = uint8((sum[i%3] + n/2) / n)
		}
	case "ideal":
		for y := range st.h {
			sy := y * in.Height / st.h
			for x := range st.w {
				copy(dst[(y*st.w+x)*3:], in.Data[(sy*in.Width+x*in.Width/st.w)*3:][:3])
			}
		}
	}
	return dst
}

func newScreen(o options) (*screen.Screen, error) {
	regular, bold, fallback := screen.SystemFonts()
	if o.font != "" {
		f, err := screen.LoadFont(o.font, 0)
		if err != nil {
			return nil, err
		}
		if regular != nil {
			fallback = append([]*opentype.Font{regular}, fallback...)
		}
		regular, bold = f, nil
	}
	if regular == nil {
		f, err := opentype.Parse(fonts.LettersTTF())
		if err != nil {
			return nil, err
		}
		regular = f
	}
	s, err := screen.New(o.cellW, o.cellH, nil)
	if err != nil {
		return nil, err
	}
	s.MinContrast, s.FontPx = o.contrast, o.fontPx
	s.Workers = 1 // whole pictures are drawn side by side instead
	return s, s.SetFonts(regular, bold, fallback...)
}

// feed is the clip decoded at one size. Several acts may ask for the same frame.
type feed struct {
	t    int
	last render.RGBFrame
	next func() (render.RGBFrame, error)
	stop func()
}

func (f *feed) at(t int) (render.RGBFrame, error) {
	for f.t <= t {
		var err error
		if f.last, err = f.next(); err != nil {
			return f.last, err
		}
		f.t++
	}
	return f.last, nil
}

func decode(clip string, o options, w, h int) (*feed, error) {
	info, err := media.Probe(clip)
	if err != nil {
		return nil, err
	}
	// Averaging is right for making a picture smaller, and wrong for making it larger. Without the other
	// two flags ffmpeg takes shortcuts that make everything two or three steps of 255 darker.
	flags := "area+accurate_rnd+full_chroma_int"
	if w > info.Width {
		flags = "lanczos+accurate_rnd+full_chroma_int"
	}
	args := []string{"-v", "error", "-threads", "2"}
	if o.start > 0 {
		args = append(args, "-ss", fmt.Sprint(o.start))
	}
	args = append(args, "-i", clip)
	if o.dur > 0 {
		args = append(args, "-t", fmt.Sprint(o.dur))
	}
	args = append(args, "-an", "-vf", fmt.Sprintf("scale=%d:%d:flags=%s", w, h, flags), "-f", "rawvideo", "-pix_fmt", "rgb24", "-")
	cmd := exec.Command("ffmpeg", args...)
	var complaints strings.Builder // told only if the clip ends early: being stopped makes ffmpeg complain too
	cmd.Stderr = &complaints
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &feed{
		next: func() (render.RGBFrame, error) {
			f, err := media.ReadRawFrame(out, w, h)
			if err != nil && cmd.Wait() != nil {
				err = fmt.Errorf("ffmpeg: %s", strings.TrimSpace(complaints.String()))
			}
			return f, err
		},
		stop: func() { _ = cmd.Process.Kill(); _ = out.Close(); _ = cmd.Wait() },
	}, nil
}
