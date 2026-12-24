package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	xterm "golang.org/x/term"

	"github.com/jass/mojify/packages/core/internal/exporter"
	"github.com/jass/mojify/packages/core/internal/media"
	"github.com/jass/mojify/packages/core/internal/paint"
	"github.com/jass/mojify/packages/core/internal/playback"
	"github.com/jass/mojify/packages/core/internal/player"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/termcaps"
	"github.com/jass/mojify/packages/core/internal/terminal"
)

type PlayOptions struct {
	Stats     bool
	AllStats  bool
	NoAudio   bool
	Loop      bool
	HasAt     bool
	AtSeconds float64
	Recipe    render.Recipe
}

type playRunnerOptions struct {
	YTDLPPath string
	Probe     func(context.Context, string) (media.Info, error)
}

func RunPlay(ctx context.Context, inputPath string, stdin *os.File, stdout io.Writer, stderr io.Writer, options PlayOptions) error {
	return runPlayWithOptions(ctx, inputPath, stdin, stdout, stderr, options, playRunnerOptions{})
}

func runPlayWithOptions(ctx context.Context, inputPath string, stdin *os.File, stdout io.Writer, stderr io.Writer, options PlayOptions, runnerOptions playRunnerOptions) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	resolved, err := resolveSourceMediaWithOptions(ctx, inputPath, sourceResolverOptions{
		Stderr:    stderr,
		YTDLPPath: runnerOptions.YTDLPPath,
	})
	if err != nil {
		return err
	}
	defer resolved.Cleanup()

	probe := runnerOptions.Probe
	if probe == nil {
		probe = media.ProbeContext
	}
	info, err := probe(ctx, resolved.Path)
	if err != nil {
		err = explainSource(resolved.Path, err)
		if how := howToPlayAll(resolved.Path); how != "" {
			return &sourceError{err.Error() + ". " + how, err}
		}
		return err
	}
	if err := exporter.CheckTimes(info, options.HasAt, options.AtSeconds, false); err != nil {
		return err
	}

	// A closed window or a kill has to end up in the same place as q: with the terminal given back.
	signals := watchSignals(cancel)
	defer signals.stop()

	var metrics *playback.Metrics
	if options.Stats {
		metrics = playback.NewMetrics(0, 0)
	}
	film := player.Options{
		Path: resolved.Path, Info: info, Metrics: metrics,
		Resized: signals.resized, Continued: signals.continued,
		At: options.AtSeconds, Still: info.Still || info.FrameCount == 1 && !info.HasAudio,
		Open: func(ctx context.Context, o media.PictureOptions) (player.Film, error) {
			return media.OpenPicture(ctx, o)
		},
	}

	caps, screen, giveBack, err := openScreen(stdin, stdout, signals, &film)
	if err != nil {
		return err
	}
	defer giveBack()
	film.Screen = screen
	watched := screen.Events() != nil
	film.Hints, film.Smaller = watched, smallerText(caps, runtime.GOOS)
	film.Loop = options.Loop || info.Animation && watched // into a file it goes once, or it would never end
	film.Behind = caps.Background
	film.Looks, film.Look = looks(options.Recipe, caps)

	var warnings []string
	sound := !options.NoAudio && info.HasAudio
	if sound && caps.Remote && os.Getenv("PULSE_SERVER") == "" {
		// It would play in the room where the server is.
		sound = false
		warnings = append(warnings, "no sound over ssh")
	}
	if sound {
		film.OpenSound = func(ctx context.Context, at float64) (player.Sound, error) {
			s, err := media.OpenSound(ctx, resolved.Path, at)
			if err != nil { // a nil *media.Sound would be a Sound that isn't nil
				return nil, err
			}
			return s, nil
		}
	}

	if metrics != nil {
		metrics.Start(time.Now())
	}
	result, err := player.Play(ctx, film)
	if metrics != nil {
		metrics.Finish(time.Now())
	}
	giveBack()
	result.Wait()

	warnings = append(warnings, result.Warnings...)
	for _, warning := range warnings {
		fmt.Fprintln(stderr, warning)
	}
	if metrics != nil {
		fmt.Fprintln(stderr, metrics.Line(info.FPS, info.Rate.Float()))
	}
	printStats(stderr, options, metrics, playbackAudioStatus{
		Enabled:      !options.NoAudio,
		HasStream:    info.HasAudio,
		Started:      result.SoundStarted,
		WarningCount: len(result.Warnings),
	})
	if err == nil && result.Interrupted {
		return ErrInterrupted
	}
	return err
}

// openScreen takes over the terminal, or, when the output is a file or a pipe, just writes to it.
func openScreen(stdin *os.File, stdout io.Writer, signals *playSignals, film *player.Options) (termcaps.Caps, player.Screen, func(), error) {
	out, ok := stdout.(*os.File)
	if !ok || !xterm.IsTerminal(int(out.Fd())) {
		cols, rows, err := xterm.GetSize(int(stdin.Fd()))
		if err != nil {
			cols, rows = 120, 40
		}
		film.Features = terminal.Features{Colors: termcaps.TrueColor, Sync: true, Draws: func(rune) bool { return true }}
		caps := termcaps.Caps{Colors: termcaps.TrueColor, Sets: termcaps.ASCII | termcaps.Blocks | termcaps.Quadrants}
		return caps, &plainScreen{w: stdout, cols: cols, rows: rows}, func() {}, nil
	}
	caps, early := termcaps.Probe(stdin, out, os.Getenv, 0)
	film.Remote = caps.Remote
	film.Features = features(caps)
	if caps.CellW > 0 {
		if a := float64(caps.CellH) / float64(caps.CellW); a > 1.5 && a < 3 {
			film.CellAspect = a
		}
	}
	tty, err := terminal.OpenTTY(stdin, out)
	if err != nil {
		return caps, nil, nil, err
	}
	if err := tty.Start(early); err != nil {
		tty.Close()
		return caps, nil, nil, err
	}
	film.Suspend = tty.Suspend
	film.Retake = func() error {
		tty.Stop()
		return tty.Start(nil)
	}
	done := make(chan struct{})
	if caps.Multiplexer == "tmux" {
		film.Crowded = watchTmux(done)
		film.CellRoom = tmuxCellRoom
	}
	given := false
	return caps, tty, func() {
		if !given {
			given = true
			close(done)
			tty.Stop()
			tty.Close()
		}
	}, nil
}

func features(caps termcaps.Caps) terminal.Features {
	f := terminal.Features{Colors: caps.Colors, Sync: caps.Sync, REP: caps.REP, Seams: caps.Seams, Draws: caps.Draws}
	if caps.Multiplexer == "tmux" {
		// When a synchronized update ends, tmux draws the whole pane again: at 200x56 that is 840 KB for
		// every frame, however little has changed. Without it tmux passes on about what it gets.
		f.Sync = false
	}
	return f
}

// smallerText is what to do for smaller text. Over ssh nobody knows what keyboard that is.
func smallerText(caps termcaps.Caps, system string) string {
	switch {
	case caps.Remote:
		return "smaller text"
	case system == "darwin":
		return "⌘−"
	}
	return "ctrl−"
}

// looks lists what r goes through, and says which one to begin with.
func looks(recipe render.Recipe, caps termcaps.Caps) (list []player.Look, first int) {
	options := paintOptions(caps)
	for i, name := range render.RecipePresetNames() {
		if name == recipeOrDefault(recipe).Name {
			first = i
		}
		list = append(list, player.Look{Name: name, New: func() (render.Painter, error) { return paint.New("recipe:"+name, options) }})
	}
	return list, first
}

func recipeOrDefault(recipe render.Recipe) render.Recipe {
	if recipe.Name == "" {
		return render.DefaultRecipe()
	}
	return recipe
}

// sourceError says what is wrong with a file in plain words and keeps what the tool said.
type sourceError struct {
	message string
	cause   error
}

func (e *sourceError) Error() string { return e.message }
func (e *sourceError) Unwrap() error { return e.cause }

// howToPlayAll says how to play the films in a folder. It is empty for anything else.
func howToPlayAll(path string) string {
	entries, err := os.ReadDir(path)
	if err != nil {
		return ""
	}
	films, most := map[string]int{}, ""
	for _, entry := range entries {
		ext := filepath.Ext(entry.Name())
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") ||
			!slices.Contains([]string{".mp4", ".m4v", ".mov", ".mkv", ".webm", ".avi", ".gif"}, strings.ToLower(ext)) {
			continue
		}
		if films[ext]++; films[ext] > films[most] {
			most = ext
		}
	}
	if most == "" {
		return ""
	}
	return fmt.Sprintf(`for all films in it: for f in %s/*%s; do mojify "$f"; done`, forShell(filepath.Clean(path)), most)
}

// forShell quotes a path if a shell would make something else of it.
func forShell(path string) string {
	if strings.ContainsFunc(path, func(r rune) bool {
		return r < 0x80 && !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("/._-+,:@", r)
	}) {
		return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
	}
	return path
}

func explainSource(path string, err error) error {
	name := filepath.Base(path)
	say := func(format string, args ...any) error { return &sourceError{fmt.Sprintf(format, args...), err} }
	var missing *media.MissingError
	if errors.Is(err, context.Canceled) || errors.As(err, &missing) {
		return err
	}
	file, statErr := os.Stat(path)
	switch {
	case errors.Is(statErr, os.ErrNotExist):
		return say("there is no file %s", path)
	case statErr != nil:
		return say("can't open %s: %v", path, statErr)
	case file.IsDir():
		return say("%s is a folder", name)
	case file.Size() == 0:
		return say("%s is empty", name)
	}
	if f, openErr := os.Open(path); errors.Is(openErr, os.ErrPermission) {
		return say("no permission to read %s", name)
	} else if openErr == nil {
		f.Close()
	}
	if errors.Is(err, media.ErrNoPicture) {
		return say("there is no picture in %s, only sound", name)
	}
	if errors.Is(err, media.ErrOldFFmpeg) {
		return say("%s is stored in tiles, and this ffmpeg is too old to put them together. version 7 can", name)
	}
	var tool *media.ToolError
	if !errors.As(err, &tool) {
		return say("can't read %s: %s", name, printable(err.Error()))
	}
	for _, sign := range []string{"Invalid data found", "moov atom not found", "Could not find codec parameters", "End of file"} {
		if strings.Contains(tool.Said, sign) {
			return say("%s is broken, or isn't a video", name)
		}
	}
	return say("can't read %s. %s", name, printable(tool.Error()))
}

// plainScreen writes the film to something that isn't a terminal.
type plainScreen struct {
	w          io.Writer
	cols, rows int
}

func (s *plainScreen) Events() <-chan terminal.Event { return nil }
func (s *plainScreen) Size() (cols, rows int)        { return s.cols, s.rows }
func (s *plainScreen) Write(p []byte) (int, error)   { return s.w.Write(p) }
func (s *plainScreen) Abort()                        {}
func (s *plainScreen) Watch(int)                     {}

type playbackAudioStatus struct {
	Enabled      bool
	HasStream    bool
	Started      bool
	WarningCount int
}

// printStats prints all there is to know about how it went.
func printStats(w io.Writer, options PlayOptions, metrics *playback.Metrics, audioStatus playbackAudioStatus) {
	if !options.AllStats || metrics == nil {
		return
	}
	fmt.Fprintln(w)
	fmt.Fprint(w, metrics.Summary())
	printAudioStats(w, audioStatus)
}

func printAudioStats(w io.Writer, status playbackAudioStatus) {
	if w == nil {
		return
	}
	enabled := map[bool]string{true: "enabled", false: "disabled"}
	yes := map[bool]string{true: "yes", false: "no"}
	fmt.Fprintf(w, "audio: %s\n", enabled[status.Enabled])
	fmt.Fprintf(w, "audio stream: %s\n", yes[status.HasStream])
	fmt.Fprintf(w, "audio started: %s\n", yes[status.Started])
	fmt.Fprintf(w, "audio warnings: %d\n", status.WarningCount)
}
