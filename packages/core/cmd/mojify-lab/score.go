package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jass/mojify/packages/core/internal/score"
)

func eyes(list string) ([]score.Eye, error) {
	var out []score.Eye
	for _, name := range strings.Split(list, ",") {
		switch name {
		case "near":
			out = append(out, score.Near)
		case "desk":
			out = append(out, score.Desk)
		default:
			cm, err := strconv.ParseFloat(name, 64)
			if err != nil || cm <= 0 {
				return nil, fmt.Errorf("-eye %s: want near, desk or a distance in centimetres", name)
			}
			out = append(out, score.Eye{Name: name + "cm", Distance: cm})
		}
	}
	return out, nil
}

// row is one line of the table.
type row struct {
	clip, cols, painter string
	marks               []score.Result // one for each eye
	cpu, wall           float64        // milliseconds a frame
	changed, kb         float64
	painted             bool
	vmaf, xpsnr         float64
	remarks             string
}

func scoreClips(o options, clips []string) error {
	who, err := eyes(o.eyes)
	if err != nil {
		return err
	}
	var out io.Writer = io.Discard
	if o.csv != "" {
		f, err := os.Create(o.csv)
		if err != nil {
			return err
		}
		defer f.Close()
		out = f
	}
	fmt.Printf("%-22s %4s %-18s", "clip", "cols", "painter")
	fmt.Fprint(out, "clip,cols,painter")
	for _, e := range who {
		fmt.Printf(" %11s %11s", "likeness", "flicker")
		fmt.Fprintf(out, ",likeness_%s,flicker_%s,flip_%s", e.Name, e.Name, e.Name)
	}
	if o.outside {
		fmt.Printf(" %6s %6s", "vmaf", "xpsnr")
		fmt.Fprint(out, ",vmaf,xpsnr")
	}
	fmt.Printf(" %8s %8s %6s %8s\n%-22s %4s %-18s", "ms", "ms", "cells", "kB", "", "", "")
	fmt.Fprintln(out, ",cpu_ms,wall_ms,cells_changed_percent,kb_per_frame,remarks")
	for _, e := range who {
		fmt.Printf(" %11s %11s", e.Name, e.Name)
	}
	if o.outside {
		fmt.Printf(" %6s %6s", "", "dB")
	}
	fmt.Printf(" %8s %8s %6s %8s\n", "of cpu", "of clock", "%", "a frame")

	sums := map[string]*row{}
	var order []string
	print := func(r row) {
		fmt.Printf("%-22s %4s %-18s", r.clip, r.cols, r.painter)
		fmt.Fprintf(out, "%s,%s,%s", r.clip, r.cols, r.painter)
		for _, m := range r.marks {
			fmt.Printf(" %11.1f %11.2f", m.Likeness, m.Flicker)
			fmt.Fprintf(out, ",%.3f,%.4f,%.5f", m.Likeness, m.Flicker, m.Difference)
		}
		if o.outside {
			fmt.Printf(" %6.1f %6.1f", r.vmaf, r.xpsnr)
			fmt.Fprintf(out, ",%.3f,%.3f", r.vmaf, r.xpsnr)
		}
		if r.painted {
			fmt.Printf(" %8.1f %8.1f %6.1f %8.1f", r.cpu, r.wall, r.changed, r.kb)
			fmt.Fprintf(out, ",%.3f,%.3f,%.3f,%.3f,%q\n", r.cpu, r.wall, r.changed, r.kb, r.remarks)
		} else {
			fmt.Fprintln(out, ",,,,,")
		}
		if r.remarks != "" {
			fmt.Printf("  ! %s", r.remarks)
		}
		fmt.Println()
	}
	for _, clip := range clips {
		for _, cols := range o.cols {
			st, err := newStage(o, clip, cols, o.painters)
			if err != nil {
				return err
			}
			meter := score.NewMeter(st.w, st.h, float64(o.cellW), st.fps, len(st.acts), who...)
			spare := make(chan []uint8, 4) // one picture for each of spread's workers
			for range 4 {
				spare <- nil
			}
			var others []*outsider
			if o.outside {
				for range st.acts {
					x, err := askOutside(st.w, st.h, st.fps)
					if err != nil {
						return err
					}
					others = append(others, x)
				}
			}
			if err := st.play(o, clip, true, func(first int, some []moment) error {
				// Sights of the film first, then those of each act.
				seen := make([][]score.Sight, len(st.acts)+1)
				for i := range seen {
					seen[i] = make([]score.Sight, len(some))
				}
				spread(len(seen)*len(some), func(k int) {
					i, t := k/len(some), k%len(some)
					if i == 0 {
						seen[i][t] = meter.See(first+t, some[t].film)
						return
					}
					pix := st.picture(<-spare, i-1, some[t])
					seen[i][t] = meter.See(first+t, pix)
					spare <- pix
				})
				meter.Judge(seen[0], seen[1:]...)
				errs := make([]error, len(others))
				spread(len(others), func(i int) {
					for _, m := range some {
						if err := others[i].look(m.film, st.picture(nil, i, m)); err != nil {
							errs[i] = err
							return
						}
					}
				})
				return errors.Join(errs...)
			}); err != nil {
				return fmt.Errorf("%s: %w", clip, err)
			}
			for i, a := range st.acts {
				per := time.Duration(max(1, a.frames-1))
				r := row{clip: strings.TrimSuffix(filepath.Base(clip), filepath.Ext(clip)), cols: strconv.Itoa(cols), painter: a.name,
					cpu: millis(a.cpu / per), wall: millis(a.wall / per), changed: 100 * float64(a.changed) / float64(max(1, a.cells)),
					kb: float64(a.wrote) / float64(per) / 1000, painted: a.painter != nil, remarks: a.remarks()}
				for e := range who {
					r.marks = append(r.marks, meter.Result(e, i))
				}
				if o.outside {
					if r.vmaf, r.xpsnr, err = others[i].verdict(); err != nil {
						return err
					}
				}
				print(r)
				k := r.cols + " " + r.painter
				s := sums[k]
				if s == nil {
					s = &row{clip: "all clips", cols: r.cols, painter: r.painter, marks: make([]score.Result, len(who)), painted: r.painted}
					sums[k] = s
					order = append(order, k)
				}
				f := 1 / float64(len(clips))
				for e, m := range r.marks {
					s.marks[e].Likeness += m.Likeness * f
					s.marks[e].Flicker += m.Flicker * f
					s.marks[e].Difference += m.Difference * f
				}
				s.vmaf, s.xpsnr = s.vmaf+r.vmaf*f, s.xpsnr+r.xpsnr*f
				s.cpu, s.wall, s.changed, s.kb = s.cpu+r.cpu*f, s.wall+r.wall*f, s.changed+r.changed*f, s.kb+r.kb*f
			}
		}
	}
	if len(clips) > 1 {
		fmt.Println()
		for _, k := range order {
			print(*sums[k])
		}
	}
	return nil
}
