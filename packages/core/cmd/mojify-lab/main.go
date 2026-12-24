// mojify-lab is the workbench for judging painters. It is not shipped. docs/qa/lab.md says what its
// numbers mean and how far to trust them.
package main

import (
	"flag"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/jass/mojify/packages/core/internal/paint"
)

const usage = `mojify-lab: see and measure what a terminal would show

  render -p recipe:default,recipe:blocks -cols 120 clip.mp4 out.mp4  the film and painters side by side
  still                                                       -p shapes -at 2.5 clip.mp4 out.png                            one moment (the half second before it is painted too)
  sheet                                                       -p recipe:default,recipe:blocks -cols 80,120,200 -at 1,4 clip.mp4… out.png  one picture for eyes: film on top, a row each
  strip                                                       -p recipe:default,recipe:blocks -at 2 -n 6 clip.mp4 out.png                 frames that follow each other
  play                                                        -term ghostty -size 120x40 clip.mp4 out.mp4                    run the real program and see what a viewer saw
  card                                                        card.ans [ours.png]                                            a test card to cat in a real terminal
  card                                                        -p shapes -at 2 clip.mp4 frame.ans [ours.png]                 the same with a moment of a film
  against -size 120x24 card.ans picture.png [difference.png]  compare a picture of that terminal with ours
  score                                                       -p shapes,film -cols 80,120,200 clip.mp4…                     likeness and flicker, as a table

every command takes -shapes octants|sextants|quadrants|half|ascii and -colors true|256|16|none.
a painter's name can carry damage, to test the scores: shapes~blur:1.5, film~snow:6.
mojify-lab COMMAND -h lists the rest.
`

type options struct {
	painters     []string
	cols         []int
	cellW, cellH int
	start, dur   float64
	at           float64
	font         string
	fontPx       float64
	noSource     bool
	shapes       paint.Shapes
	colors       paint.Depth
	contrast     float64
	eyes         string
	csv          string
	outside      bool
	moments      []float64
	crop         part
	only, diff   bool
	blind        bool
	labels       bool
	tile, count  int

	bin, args, term string // for play
	from, save      string
	sizeW, sizeH    int
	rate, hz        float64
	sound           bool
}

type command struct {
	cell  string // default cell size
	flags func(*flag.FlagSet, *options)
	run   func(options, []string) error
	args  int // at least this many files
}

var commands = map[string]command{
	"render": {cell: "8x16", args: 2, flags: nameFlags, run: func(o options, a []string) error { return renderVideo(o, a[0], a[1]) }},
	"still": {cell: "8x16", args: 2,
		flags: func(fs *flag.FlagSet, o *options) {
			fs.Float64Var(&o.at, "at", 1, "second to show")
			nameFlags(fs, o)
		},
		run: func(o options, a []string) error {
			o.start, o.dur = max(0, o.at-0.6), min(o.at, 0.6)+0.02
			return renderVideo(o, a[0], a[1])
		}},
	"sheet": {cell: "16x34", args: 2,
		flags: func(fs *flag.FlagSet, o *options) {
			lookFlags(fs, o, "seconds to show, comma separated", 640)
			fs.BoolVar(&o.only, "only", false, "show only the -crop, not the whole picture too")
			fs.BoolVar(&o.diff, "diff", false, "add a column that shows where an eye finds the picture wrong")
		},
		run: sheets},
	"strip": {cell: "16x34", args: 2,
		flags: func(fs *flag.FlagSet, o *options) {
			lookFlags(fs, o, "second to start at", 320)
			fs.IntVar(&o.count, "n", 6, "frames")
			fs.BoolVar(&o.diff, "diff", false, "add what changed since the frame before")
		},
		run: strip},
	"play": {cell: "16x34", args: 1,
		flags: func(fs *flag.FlagSet, o *options) {
			sizeFlag(fs, o, 120, 40)
			fs.StringVar(&o.term, "term", "ghostty", "terminal to act like: ghostty, xterm.js, apple, apple-old, ssh, mute")
			fs.Float64Var(&o.rate, "rate", 0, "kilobytes a second the terminal can take, 0 for no limit")
			fs.StringVar(&o.bin, "bin", "", "mojify to run (default: build this one)")
			fs.StringVar(&o.args, "args", "", "more arguments for mojify play")
			fs.StringVar(&o.save, "save", "", "keep what it sent, and when, in this file (.cast or .cast.gz)")
			fs.StringVar(&o.from, "from", "", "don't run anything, use a file made with -save")
			fs.Float64Var(&o.hz, "hz", 60, "frames a second of the video")
			fs.BoolVar(&o.sound, "sound", false, "let it play sound, out loud")
			fs.StringVar(&o.eyes, "eye", "near,desk", "who is looking, as for score")
		},
		run: play},
	"card": {cell: "16x34", args: 1,
		flags: func(fs *flag.FlagSet, o *options) { lookFlags(fs, o, "second to show", 0) },
		run:   card},
	"against": {cell: "16x34", args: 2,
		flags: func(fs *flag.FlagSet, o *options) { sizeFlag(fs, o, cardW, cardH) },
		run:   against},
	"score": {cell: "16x34", args: 1,
		flags: func(fs *flag.FlagSet, o *options) {
			fs.StringVar(&o.eyes, "eye", "near,desk", "who is looking: near (55 cm), desk (120 cm) or centimetres, comma separated")
			fs.BoolVar(&o.outside, "outside", false, "also ask ffmpeg's vmaf and xpsnr")
			fs.StringVar(&o.csv, "csv", "", "also write the table to this file")
		},
		run: scoreClips},
}

func nameFlags(fs *flag.FlagSet, o *options) {
	fs.BoolVar(&o.labels, "labels", false, "write names over the pictures")
	fs.BoolVar(&o.blind, "blind", false, "letters for names, shuffled; who is who goes in a file beside the picture")
}

// lookFlags are for pictures made to be looked at.
func lookFlags(fs *flag.FlagSet, o *options, at string, tile int) {
	o.moments = []float64{1}
	fs.Func("at", at+" (default 1)", func(s string) error {
		o.moments = nil
		for _, f := range strings.Split(s, ",") {
			v, err := strconv.ParseFloat(f, 64)
			if err != nil {
				return err
			}
			o.moments = append(o.moments, v)
		}
		return nil
	})
	fs.Func("crop", "a closer look at a part: left,top,width,height as shares of the picture, like 0.5,0.1,0.25,0.4", func(s string) (err error) {
		o.crop, err = parsePart(s)
		return err
	})
	fs.BoolVar(&o.blind, "blind", false, "letters for names, shuffled; who is who goes in a file beside the picture")
	fs.IntVar(&o.tile, "tile", tile, "width of each picture on the sheet, in pixels")
}

func sizeFlag(fs *flag.FlagSet, o *options, w, h int) {
	o.sizeW, o.sizeH = w, h
	fs.Func("size", fmt.Sprintf("columns x rows of the terminal (default %dx%d)", w, h), func(s string) error {
		_, err := fmt.Sscanf(s, "%dx%d", &o.sizeW, &o.sizeH)
		return err
	})
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	name := os.Args[1]
	cmd, ok := commands[name]
	if !ok {
		fmt.Fprint(os.Stderr, usage)
		fail(fmt.Errorf("unknown command %q", name))
	}
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	var o options
	p := fs.String("p", "recipe:default,recipe:blocks", "painters, comma separated; film, ideal and blank are references")
	cols := fs.String("cols", "120", "columns, comma separated")
	cell := fs.String("cell", cmd.cell, "cell size in pixels")
	shapes := fs.String("shapes", "octants", "finest shapes the terminal draws: octants, sextants, quadrants, half, ascii")
	colors := fs.String("colors", "true", "colours the terminal shows: true, 256, 16, none")
	fs.Float64Var(&o.start, "ss", 0, "start second")
	fs.Float64Var(&o.dur, "t", 0, "seconds, 0 for all")
	fs.StringVar(&o.font, "font", "", "ttf, otf or ttc for letters (default: the system's monospace font)")
	fs.Float64Var(&o.fontPx, "fontpx", 0, "size of letters in pixels, 0 to fill the cell's width")
	fs.BoolVar(&o.noSource, "nosource", false, "leave the film out of the picture")
	fs.Float64Var(&o.contrast, "contrast", 1, "minimum contrast the terminal forces on letters; VS Code and Cursor use 4.5")
	if cmd.flags != nil {
		cmd.flags(fs, &o)
	}
	_ = fs.Parse(os.Args[2:])
	o.painters = strings.Split(*p, ",")
	for _, c := range strings.Split(*cols, ",") {
		n, err := strconv.Atoi(c)
		fail(err)
		o.cols = append(o.cols, n)
	}
	_, err := fmt.Sscanf(*cell, "%dx%d", &o.cellW, &o.cellH)
	fail(err)
	o.shapes, err = shapeSet(*shapes)
	fail(err)
	i := slices.Index([]string{"true", "256", "16", "none"}, *colors)
	if i < 0 {
		fail(fmt.Errorf("-colors %s: want true, 256, 16 or none", *colors))
	}
	o.colors = paint.Depth(i)
	if fs.NArg() < cmd.args {
		fail(fmt.Errorf("%s needs %d files, got %d", name, cmd.args, fs.NArg()))
	}
	fail(cmd.run(o, fs.Args()))
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "mojify-lab:", err)
		os.Exit(1)
	}
}
