package cli

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/jass/mojify/packages/core/internal/exporter"
	"github.com/jass/mojify/packages/core/internal/render"
)

type CommandKind int

const (
	WelcomeCommand CommandKind = iota
	HelpCommand
	VersionCommand
	DoctorCommand
	PlayCommand
	ProbeCommand
	ExportCommand
)

type ExportOptions struct {
	Width           int
	FPS             float64
	Bitrate         string
	Overwrite       bool
	Stats           bool
	AllStats        bool
	Workers         int
	HasAt           bool
	AtSeconds       float64
	HasDuration     bool
	DurationSeconds float64
	Recipe          render.Recipe
}

type Command struct {
	Kind       CommandKind
	InputPath  string
	OutputPath string
	Play       PlayOptions
	Export     ExportOptions
}

var commands = []string{"play", "export", "probe", "doctor", "version", "help"}

// Parse reads the command line. A file or a link where the command should be is played.
func Parse(args []string) (Command, error) {
	if len(args) == 0 {
		return Command{Kind: WelcomeCommand}, nil
	}
	switch args[0] {
	case "-h", "--help", "help":
		return Command{Kind: HelpCommand}, nil
	case "--version", "version":
		return Command{Kind: VersionCommand}, nil
	case "play", "probe", "export", "doctor":
		return parseCommand(args[0], args[1:])
	}
	if isFlag(args[0]) || exists(args[0]) || isHTTPSource(args[0]) {
		return parseCommand("play", args)
	}
	return Command{}, notACommand(args[0])
}

func parseCommand(name string, args []string) (Command, error) {
	cmd := Command{
		Kind:   map[string]CommandKind{"play": PlayCommand, "probe": ProbeCommand, "export": ExportCommand, "doctor": DoctorCommand}[name],
		Play:   PlayOptions{Recipe: render.DefaultRecipe()},
		Export: ExportOptions{Recipe: render.DefaultRecipe()},
	}
	paths, help, err := split(name, args, flagsOf(name, &cmd))
	switch {
	case err != nil:
		return Command{}, err
	case help:
		return Command{Kind: HelpCommand}, nil
	case name == "doctor":
		if len(paths) > 0 {
			return Command{}, errors.New("doctor takes nothing else: mojify doctor")
		}
		return cmd, nil
	case name == "export":
		return finishExport(cmd, paths)
	}

	switch {
	case len(paths) == 0:
		return Command{}, fmt.Errorf("%s what? mojify %s film.mp4", name, name)
	case len(paths) == 2 && !exists(paths[1]) && isOutput(paths[1]):
		return Command{}, fmt.Errorf("to make %s: mojify export %s %s", paths[1], paths[0], paths[1])
	case len(paths) > 1:
		return Command{}, errors.New(`one film at a time. for all of them: for f in *.mp4; do mojify "$f"; done`)
	}
	cmd.InputPath = paths[0]
	return cmd, checkSource(paths[0])
}

func finishExport(cmd Command, paths []string) (Command, error) {
	switch {
	case len(paths) == 0:
		return Command{}, errors.New("export what, and to where? mojify export film.mp4 out.gif")
	case len(paths) == 1:
		return Command{}, fmt.Errorf("export %s to where? mojify export %s out.gif", paths[0], paths[0])
	case len(paths) > 2:
		return Command{}, errors.New("export takes one film and one output: mojify export film.mp4 out.gif")
	}
	if err := checkSource(paths[0]); err != nil {
		return Command{}, err
	}
	if hasProtocolInput(paths[1]) {
		return Command{}, fmt.Errorf("export writes to a file, not to %s", paths[1])
	}
	format, err := exporter.ResolveOutputFormat(paths[1])
	if err != nil {
		return Command{}, err
	}
	if cmd.Export.HasDuration && format.SingleFrame {
		return Command{}, exporter.ErrNoDuration
	}
	cmd.InputPath, cmd.OutputPath = paths[0], paths[1]
	return cmd, nil
}

// flagsOf lists what a command understands, writing into cmd.
func flagsOf(command string, cmd *Command) []flag {
	play, export := &cmd.Play, &cmd.Export
	recipe := func(into *render.Recipe) flag {
		return flag{name: "--recipe", wants: "a name: " + strings.Join(render.RecipePresetNames(), ", "), set: func(v string) (err error) {
			*into, err = render.RecipeByName(v)
			return err
		}}
	}
	on := func(name string, into *bool) flag {
		return flag{name: name, set: func(string) error { *into = true; return nil }}
	}
	number := func(name string, into *int) flag {
		const wants = "a whole number above 0"
		return flag{name: name, wants: wants, set: func(v string) (err error) {
			if *into, err = strconv.Atoi(v); err != nil || *into <= 0 {
				return fmt.Errorf("%s needs %s, not %q", name, wants, v)
			}
			return nil
		}}
	}
	moment := func(name string, has *bool, into *float64) flag {
		return flag{name: name, wants: aTime, set: func(v string) error {
			if *into, *has = parseTime(v); !*has {
				return fmt.Errorf("%s needs %s, not %q", name, aTime, v)
			}
			return nil
		}}
	}
	switch command {
	case "play":
		return []flag{
			recipe(&play.Recipe),
			moment("--at", &play.HasAt, &play.AtSeconds),
			on("--loop", &play.Loop),
			on("--no-audio", &play.NoAudio),
			{name: "--stats", may: []string{"all"}, set: func(v string) error {
				play.Stats, play.AllStats = true, v == "all"
				return nil
			}},
		}
	case "export":
		length := moment("--duration", &export.HasDuration, &export.DurationSeconds)
		setLength := length.set
		length.set = func(v string) error {
			if err := setLength(v); err != nil {
				return err
			}
			if export.DurationSeconds <= 0 {
				return errors.New("--duration has to be more than nothing")
			}
			return nil
		}
		return []flag{
			recipe(&export.Recipe),
			number("--width", &export.Width),
			{name: "--fps", wants: "a number above 0", set: func(v string) (err error) {
				export.FPS, err = strconv.ParseFloat(v, 64)
				if err != nil || export.FPS <= 0 || math.IsNaN(export.FPS) || math.IsInf(export.FPS, 0) {
					return fmt.Errorf("--fps needs a number above 0, not %q", v)
				}
				return nil
			}},
			{name: "--bitrate", wants: "a number like 4M or 800k", set: func(v string) error {
				if !isValidExportBitrate(v) {
					return fmt.Errorf("--bitrate needs a number like 4M or 800k, not %q", v)
				}
				export.Bitrate = v
				return nil
			}},
			moment("--at", &export.HasAt, &export.AtSeconds),
			length,
			on("--overwrite", &export.Overwrite),
			number("--workers", &export.Workers),
			{name: "--stats", may: []string{"all"}, set: func(v string) error { export.Stats, export.AllStats = true, v == "all"; return nil }},
		}
	}
	return nil
}

// notACommand explains a first word that is no command, no file and no link.
func notACommand(word string) error {
	if near := nearest(word, commands); near != "" {
		return fmt.Errorf("there is no command %s. did you mean mojify %s?", word, near)
	}
	if err := checkSource(word); err != nil {
		return err
	}
	if host, _, _ := strings.Cut(word, "/"); host != word && strings.Contains(strings.Trim(host, "."), ".") || strings.HasPrefix(word, "www.") {
		return fmt.Errorf("there is no file %s. if it's a link, put https:// in front", word)
	}
	if filepath.Ext(word) != "" || strings.ContainsRune(word, filepath.Separator) {
		return fmt.Errorf("there is no file %s", word)
	}
	return fmt.Errorf("there is no command or file called %s. mojify --help lists what there is", word)
}

func isOutput(path string) bool {
	_, err := exporter.ResolveOutputFormat(path)
	return err == nil
}

// checkSource turns away what ffmpeg would understand and mojify doesn't.
func checkSource(input string) error {
	switch {
	case input == "-":
		return errors.New("mojify can't read a film from a pipe. save it to a file first")
	case hasProtocolInput(input) && !isHTTPSource(input) && !exists(input):
		return fmt.Errorf("mojify plays files and http(s) links, not %s", input)
	}
	return nil
}

func isValidExportBitrate(value string) bool {
	digits := strings.TrimRight(value, "kKmM")
	if digits == "" || len(value)-len(digits) > 1 {
		return false
	}
	return !slices.ContainsFunc([]rune(digits), func(r rune) bool { return r < '0' || r > '9' })
}

func isHTTPSource(input string) bool {
	lower := strings.ToLower(input)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// hasProtocolInput is true for what ffmpeg would take for a protocol: "pipe:0", "concat:a|b".
func hasProtocolInput(input string) bool {
	if input == "-" {
		return true
	}
	scheme, rest, ok := strings.Cut(input, ":")
	if !ok || scheme == "" {
		return false
	}
	if len(scheme) == 1 && (strings.HasPrefix(rest, `\`) || strings.HasPrefix(rest, `/`)) {
		return false // C:\film.mp4
	}
	for i, r := range scheme {
		if i == 0 && !unicode.IsLetter(r) {
			return false
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '+' && r != '-' && r != '.' {
			return false
		}
	}
	return true
}
