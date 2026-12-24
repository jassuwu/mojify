package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/jass/mojify/packages/core/internal/render"
)

func TestBareCommandWelcomes(t *testing.T) {
	cmd, err := Parse(nil)
	if err != nil || cmd.Kind != WelcomeCommand {
		t.Fatalf("Parse() = %v, %v, want the welcome", cmd.Kind, err)
	}
	text := WelcomeText()
	if n := strings.Count(text, "\n"); n > 8 {
		t.Errorf("the welcome has %d lines, that is a manual", n)
	}
	for _, want := range []string{"mojify film.mp4", "mojify --help", `mojify "https://`} {
		if !strings.Contains(text, want) {
			t.Errorf("the welcome doesn't mention %q", want)
		}
	}
}

func inTempDir(t *testing.T) {
	t.Helper()
	before, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(before) })
}

func TestAFileOrALinkIsPlayed(t *testing.T) {
	inTempDir(t)
	for _, name := range []string{"film.mp4", "-dash.mp4", "with: colon.mp4", "plya"} {
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		args   []string
		input  string
		recipe string
	}{
		{[]string{"film.mp4"}, "film.mp4", "default"},
		{[]string{"film.mp4", "--recipe", "mono"}, "film.mp4", "mono"},
		{[]string{"--recipe=mono", "film.mp4"}, "film.mp4", "mono"},
		{[]string{"--no-audio", "--recipe", "blocks", "film.mp4"}, "film.mp4", "blocks"},
		{[]string{"https://example.com/watch?v=1"}, "https://example.com/watch?v=1", "default"},
		{[]string{"."}, ".", "default"}, // the player has words for a folder
		{[]string{"-dash.mp4"}, "-dash.mp4", "default"},
		{[]string{"--", "-dash.mp4"}, "-dash.mp4", "default"},
		{[]string{"with: colon.mp4"}, "with: colon.mp4", "default"},
		{[]string{"plya"}, "plya", "default"}, // a file is a file, even if it looks like a typo
	} {
		cmd, err := Parse(c.args)
		if err != nil {
			t.Errorf("Parse(%q): %v", c.args, err)
			continue
		}
		if cmd.Kind != PlayCommand || cmd.InputPath != c.input || cmd.Play.Recipe.Name != c.recipe {
			t.Errorf("Parse(%q) = %v %q %s", c.args, cmd.Kind, cmd.InputPath, cmd.Play.Recipe.Name)
		}
	}
}

// Whatever was typed wrong: one line that says what, and what to do.
func TestMistakesGetOneLine(t *testing.T) {
	inTempDir(t)
	if err := os.WriteFile("film.mp4", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ line, want string }{
		{"plya film.mp4", "play?"},
		{"exprot film.mp4 x.gif", "export?"},
		{"nope.mp4", "no file nope.mp4"},
		{"youtu.be/dQw4w9WgXcQ", "https://"},
		{"www.example.com", "https://"},
		{"banana", "mojify --help"},
		{"film.mp4 --recip letters", "--recipe?"},
		{"film.mp4 --banana", "mojify --help"},
		{"film.mp4 --width 80", "for export"},
		{"export film.mp4 x.gif --no-audio", "for play"},
		{"film.mp4 x.gif", "mojify export film.mp4 x.gif"},
		{"film.mp4 film.mp4", "one film"},
		{"film.mp4 --recipe", "--recipe needs"},
		{"film.mp4 --recipe banana", "default, mono"},
		{"film.mp4 --at soon", "1:30"},
		{"film.mp4 --stats=most", "most"},
		{"play", "mojify play film.mp4"},
		{"export", "mojify export film.mp4"},
		{"-", "file first"},
	} {
		_, err := Parse(strings.Fields(c.line))
		if err == nil {
			t.Errorf("mojify %s went through", c.line)
			continue
		}
		if s := err.Error(); !strings.Contains(s, c.want) || strings.Contains(s, "\n") {
			t.Errorf("mojify %s says %q, want one line with %q", c.line, s, c.want)
		}
	}
}

func TestPlayOptions(t *testing.T) {
	cmd, err := Parse([]string{"play", "clip.mp4", "--loop", "--at", "1:23", "--stats=all"})
	if err != nil {
		t.Fatal(err)
	}
	if p := cmd.Play; !p.Loop || !p.HasAt || p.AtSeconds != 83 || !p.Stats || !p.AllStats {
		t.Fatalf("got %+v", p)
	}
}

func TestDefaultIsStillARecipe(t *testing.T) {
	cmd, err := Parse([]string{"play", "--recipe", "default", "clip.mp4"})
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Play.Recipe != render.DefaultRecipe() || cmd.Play.Recipe.Name != "default" {
		t.Fatalf("got %+v", cmd.Play.Recipe)
	}
}

func TestParsePlayCommand(t *testing.T) {
	cmd, err := Parse([]string{"play", "clip.mp4"})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if cmd.Kind != PlayCommand {
		t.Fatalf("Kind = %v, want %v", cmd.Kind, PlayCommand)
	}
	if cmd.InputPath != "clip.mp4" {
		t.Fatalf("InputPath = %q, want clip.mp4", cmd.InputPath)
	}
}

func TestParsePlayStatsBeforeInput(t *testing.T) {
	cmd, err := Parse([]string{"play", "--stats", "clip.mp4"})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if cmd.Kind != PlayCommand {
		t.Fatalf("Kind = %v, want %v", cmd.Kind, PlayCommand)
	}
	if cmd.InputPath != "clip.mp4" {
		t.Fatalf("InputPath = %q, want clip.mp4", cmd.InputPath)
	}
	if !cmd.Play.Stats {
		t.Fatal("Play.Stats = false, want true")
	}
}

func TestParsePlayStatsAfterInput(t *testing.T) {
	cmd, err := Parse([]string{"play", "clip.mp4", "--stats"})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if cmd.InputPath != "clip.mp4" {
		t.Fatalf("InputPath = %q, want clip.mp4", cmd.InputPath)
	}
	if !cmd.Play.Stats {
		t.Fatal("Play.Stats = false, want true")
	}
}

func TestParsePlayNoAudioBeforeInput(t *testing.T) {
	cmd, err := Parse([]string{"play", "--no-audio", "clip.mp4"})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if cmd.Kind != PlayCommand {
		t.Fatalf("Kind = %v, want %v", cmd.Kind, PlayCommand)
	}
	if cmd.InputPath != "clip.mp4" {
		t.Fatalf("InputPath = %q, want clip.mp4", cmd.InputPath)
	}
	if !cmd.Play.NoAudio {
		t.Fatal("Play.NoAudio = false, want true")
	}
}

func TestParsePlayNoAudioAfterInput(t *testing.T) {
	cmd, err := Parse([]string{"play", "clip.mp4", "--no-audio"})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if !cmd.Play.NoAudio {
		t.Fatal("Play.NoAudio = false, want true")
	}
}

func TestParsePlayRejectsDuplicateNoAudio(t *testing.T) {
	_, err := Parse([]string{"play", "--no-audio", "clip.mp4", "--no-audio"})
	if err == nil {
		t.Fatal("Parse returned nil error for duplicate --no-audio")
	}
}

func TestParseVersionCommands(t *testing.T) {
	for _, args := range [][]string{
		{"--version"},
		{"version"},
	} {
		cmd, err := Parse(args)
		if err != nil {
			t.Fatalf("Parse(%v) returned error: %v", args, err)
		}
		if cmd.Kind != VersionCommand {
			t.Fatalf("Kind = %v, want %v for args %v", cmd.Kind, VersionCommand, args)
		}
	}
}

func TestParseDoctorCommand(t *testing.T) {
	cmd, err := Parse([]string{"doctor"})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if cmd.Kind != DoctorCommand {
		t.Fatalf("Kind = %v, want %v", cmd.Kind, DoctorCommand)
	}
}

func TestParseDoctorRejectsArgumentsAndOptions(t *testing.T) {
	for _, args := range [][]string{
		{"doctor", "--json"},
		{"doctor", "ffmpeg"},
	} {
		_, err := Parse(args)
		if err == nil {
			t.Fatalf("Parse(%v) returned nil error", args)
		}
	}
}

func TestEveryCommandAnswersHelp(t *testing.T) {
	for _, name := range []string{"play", "probe", "export", "doctor"} {
		for _, flag := range []string{"-h", "--help"} {
			cmd, err := Parse([]string{name, flag})
			if err != nil || cmd.Kind != HelpCommand {
				t.Errorf("Parse(%s %s) = %v, %v, want help", name, flag, cmd.Kind, err)
			}
		}
	}
}

func TestParseRejectsNoAudioForProbe(t *testing.T) {
	_, err := Parse([]string{"probe", "--no-audio", "clip.mp4"})
	if err == nil {
		t.Fatal("Parse returned nil error for probe --no-audio")
	}
}

func TestParseRejectsStatsForProbe(t *testing.T) {
	_, err := Parse([]string{"probe", "--stats", "clip.mp4"})
	if err == nil {
		t.Fatal("Parse returned nil error for probe --stats")
	}
}

func TestVersionTextUsesInjectedCalendarBuildVersion(t *testing.T) {
	oldVersion := version
	t.Cleanup(func() {
		version = oldVersion
	})

	version = "v2026.06.02.145"

	got := VersionText()
	want := "mojify 2026.06.02.145\n"
	if got != want {
		t.Fatalf("VersionText() = %q, want %q", got, want)
	}
}

func TestVersionTextFallsBackForSourceBuild(t *testing.T) {
	oldVersion := version
	t.Cleanup(func() {
		version = oldVersion
	})

	version = ""

	got := VersionText()
	want := "mojify 0.0.0-dev\n"
	if got != want {
		t.Fatalf("VersionText() = %q, want %q", got, want)
	}
}

func TestParseRejectsDuplicateStats(t *testing.T) {
	_, err := Parse([]string{"play", "--stats", "clip.mp4", "--stats"})
	if err == nil {
		t.Fatal("Parse returned nil error for duplicate --stats")
	}
}

func TestParseProbeCommand(t *testing.T) {
	cmd, err := Parse([]string{"probe", "clip.mp4"})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if cmd.Kind != ProbeCommand {
		t.Fatalf("Kind = %v, want %v", cmd.Kind, ProbeCommand)
	}
}

func TestParseExportCommand(t *testing.T) {
	cmd, err := Parse([]string{"export", "clip.mov", "clip.mp4"})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if cmd.Kind != ExportCommand {
		t.Fatalf("Kind = %v, want %v", cmd.Kind, ExportCommand)
	}
	if cmd.InputPath != "clip.mov" {
		t.Fatalf("InputPath = %q, want clip.mov", cmd.InputPath)
	}
	if cmd.OutputPath != "clip.mp4" {
		t.Fatalf("OutputPath = %q, want clip.mp4", cmd.OutputPath)
	}
}

func TestParseExportFlags(t *testing.T) {
	cmd, err := Parse([]string{
		"export",
		"--width", "120",
		"clip.mov",
		"--fps", "29.97",
		"--bitrate", "4M",
		"--overwrite",
		"CLIP.MP4",
	})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if cmd.Export.Width != 120 {
		t.Fatalf("Export.Width = %d, want 120", cmd.Export.Width)
	}
	if cmd.Export.FPS != 29.97 {
		t.Fatalf("Export.FPS = %v, want 29.97", cmd.Export.FPS)
	}
	if cmd.Export.Bitrate != "4M" {
		t.Fatalf("Export.Bitrate = %q, want 4M", cmd.Export.Bitrate)
	}
	if !cmd.Export.Overwrite {
		t.Fatal("Export.Overwrite = false, want true")
	}
	if cmd.OutputPath != "CLIP.MP4" {
		t.Fatalf("OutputPath = %q, want CLIP.MP4", cmd.OutputPath)
	}
}

func TestParseExportStatsAndWorkers(t *testing.T) {
	cmd, err := Parse([]string{
		"export",
		"--stats",
		"--workers", "6",
		"clip.mov",
		"clip.mp4",
	})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if !cmd.Export.Stats {
		t.Fatal("Export.Stats = false, want true")
	}
	if cmd.Export.Workers != 6 {
		t.Fatalf("Export.Workers = %d, want 6", cmd.Export.Workers)
	}
}

func TestParseExportStatsAll(t *testing.T) {
	cmd, err := Parse([]string{"export", "--stats=all", "film.mp4", "out.mp4"})
	if err != nil {
		t.Fatal(err)
	}
	if !cmd.Export.Stats || !cmd.Export.AllStats {
		t.Fatalf("export = %+v, want all stats", cmd.Export)
	}
}

func TestParseExportRejectsDuplicateStats(t *testing.T) {
	_, err := Parse([]string{"export", "--stats", "clip.mov", "--stats", "clip.mp4"})
	if err == nil {
		t.Fatal("Parse returned nil error for duplicate export --stats")
	}
}

func TestParseExportRejectsNoAudio(t *testing.T) {
	_, err := Parse([]string{"export", "--no-audio", "clip.mov", "clip.mp4"})
	if err == nil {
		t.Fatal("Parse returned nil error for export --no-audio")
	}
}

func TestParseExportRejectsInvalidWorkers(t *testing.T) {
	for _, workers := range []string{"0", "-1", "many"} {
		_, err := Parse([]string{"export", "--workers", workers, "clip.mov", "clip.mp4"})
		if err == nil {
			t.Fatalf("Parse returned nil error for invalid --workers %q", workers)
		}
	}
}

func TestParsePlayRecipe(t *testing.T) {
	cmd, err := Parse([]string{"play", "--recipe", "blocks", "clip.mp4"})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if cmd.Play.Recipe.Name != "blocks" {
		t.Fatalf("play recipe = %q, want blocks", cmd.Play.Recipe.Name)
	}
}

func TestParseExportRecipe(t *testing.T) {
	cmd, err := Parse([]string{"export", "--recipe", "mono", "clip.mp4", "out.ansi"})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if cmd.Export.Recipe.Name != "mono" {
		t.Fatalf("export recipe = %q, want mono", cmd.Export.Recipe.Name)
	}
}

func TestParseRecipeRejectsUnknownBeforeCommandExecution(t *testing.T) {
	_, err := Parse([]string{"play", "--recipe", "banana", "https://example.com/watch?v=demo"})
	if err == nil {
		t.Fatal("Parse returned nil error for unknown recipe")
	}
	if !strings.Contains(err.Error(), `"banana"`) {
		t.Fatalf("error = %v, want it to name the recipe", err)
	}
	if !strings.Contains(err.Error(), "default, mono, ascii, blocks") {
		t.Fatalf("error = %v, want supported recipe list", err)
	}
}

func TestParseProbeRejectsRecipe(t *testing.T) {
	_, err := Parse([]string{"probe", "--recipe", "blocks", "clip.mp4"})
	if err == nil {
		t.Fatal("Parse returned nil error for probe --recipe")
	}
	if !strings.Contains(err.Error(), "probe has no --recipe") {
		t.Fatalf("error = %v, want probe --recipe rejection", err)
	}
}

func TestParseRecipeRequiresValue(t *testing.T) {
	_, err := Parse([]string{"play", "--recipe"})
	if err == nil {
		t.Fatal("Parse returned nil error for missing recipe value")
	}
	if !strings.Contains(err.Error(), "--recipe needs a name") {
		t.Fatalf("error = %v, want missing recipe value", err)
	}
}

func TestParseMissingInput(t *testing.T) {
	_, err := Parse([]string{"play"})
	if err == nil {
		t.Fatal("Parse returned nil error for missing input")
	}
}

func TestParseExportMissingOutput(t *testing.T) {
	_, err := Parse([]string{"export", "clip.mov"})
	if err == nil {
		t.Fatal("Parse returned nil error for missing export output")
	}
	if !strings.Contains(err.Error(), "mojify export clip.mov") {
		t.Fatalf("missing output error = %q, want an example with the film in it", err.Error())
	}
}

func TestParseExportRejectsExtraInputs(t *testing.T) {
	_, err := Parse([]string{"export", "clip.mov", "clip.mp4", "extra.mp4"})
	if err == nil {
		t.Fatal("Parse returned nil error for extra export input")
	}
}

func TestParseAcceptsHTTPSources(t *testing.T) {
	for _, command := range []string{"play", "probe"} {
		for _, input := range []string{
			"https://example.com/watch?v=demo",
			"http://example.com/video",
		} {
			cmd, err := Parse([]string{command, input})
			if err != nil {
				t.Fatalf("Parse(%s %q) returned error: %v", command, input, err)
			}
			if cmd.InputPath != input {
				t.Fatalf("InputPath = %q, want %q", cmd.InputPath, input)
			}
		}
	}
}

func TestParseExportAcceptsHTTPSource(t *testing.T) {
	cmd, err := Parse([]string{"export", "https://example.com/watch?v=demo", "clip.mp4"})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if cmd.InputPath != "https://example.com/watch?v=demo" {
		t.Fatalf("InputPath = %q, want URL source", cmd.InputPath)
	}
	if cmd.OutputPath != "clip.mp4" {
		t.Fatalf("OutputPath = %q, want clip.mp4", cmd.OutputPath)
	}
}

func TestParseRejectsUnsupportedProtocolInputs(t *testing.T) {
	for _, command := range []string{"play", "probe"} {
		for _, input := range []string{
			"file:///tmp/demo.mp4",
			"pipe:0",
			"concat:part1.mp4|part2.mp4",
			"ytsearch:demo query",
			"-",
		} {
			_, err := Parse([]string{command, input})
			if err == nil {
				t.Fatalf("Parse accepted unsupported %s input %q", command, input)
			}
			if !strings.Contains(err.Error(), input) && input != "-" {
				t.Fatalf("unsupported %s input error = %q, want source wording", command, err.Error())
			}
		}
	}
}

func TestParseExportRejectsUnsupportedProtocolInput(t *testing.T) {
	for _, input := range []string{
		"file:///tmp/demo.mp4",
		"pipe:0",
		"concat:part1.mp4|part2.mp4",
		"ytsearch:demo query",
		"-",
	} {
		_, err := Parse([]string{"export", input, "clip.mp4"})
		if err == nil {
			t.Fatalf("Parse returned nil error for unsupported export input %q", input)
		}
	}
}

func TestParseExportRejectsProtocolOutput(t *testing.T) {
	_, err := Parse([]string{"export", "clip.mov", "file:///tmp/clip.mp4"})
	if err == nil {
		t.Fatal("Parse returned nil error for protocol export output")
	}
}

func TestParseExportRejectsNonMP4Output(t *testing.T) {
	_, err := Parse([]string{"export", "clip.mov", "clip.webp"})
	if err == nil {
		t.Fatal("Parse returned nil error for unsupported export output")
	}
}

func TestParseExportAcceptsCuratedOutputExtensions(t *testing.T) {
	for _, output := range []string{
		"out.mp4", "out.webm", "out.mov", "out.gif", "out.apng",
		"out.png", "out.jpg", "out.jpeg", "out.txt", "out.ansi",
	} {
		cmd, err := Parse([]string{"export", "clip.mov", output})
		if err != nil {
			t.Fatalf("Parse returned error for output %q: %v", output, err)
		}
		if cmd.OutputPath != output {
			t.Fatalf("OutputPath = %q, want %q", cmd.OutputPath, output)
		}
	}
}

func TestParseExportRejectsUnsupportedOutputExtension(t *testing.T) {
	for _, output := range []string{"out.webp", "out.bmp", "out"} {
		_, err := Parse([]string{"export", "clip.mov", output})
		if err == nil {
			t.Fatalf("Parse returned nil error for unsupported output %q", output)
		}
	}
}

func TestParseExportAtAndDuration(t *testing.T) {
	cmd, err := Parse([]string{
		"export",
		"--at", "01:02:03.250",
		"--duration", "3.5s",
		"clip.mov",
		"out.gif",
	})
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if !cmd.Export.HasAt || cmd.Export.AtSeconds != 3723.25 {
		t.Fatalf("At = (%v, %v), want (true, 3723.25)", cmd.Export.HasAt, cmd.Export.AtSeconds)
	}
	if !cmd.Export.HasDuration || cmd.Export.DurationSeconds != 3.5 {
		t.Fatalf("Duration = (%v, %v), want (true, 3.5)", cmd.Export.HasDuration, cmd.Export.DurationSeconds)
	}
}

func TestParseExportAcceptsTimeValueShapes(t *testing.T) {
	tests := map[string]float64{
		"10":          10,
		"10s":         10,
		"90.5s":       90.5,
		"1:23":        83,
		"01:02:03.25": 3723.25,
	}
	for value, want := range tests {
		cmd, err := Parse([]string{"export", "--at", value, "clip.mov", "out.png"})
		if err != nil {
			t.Fatalf("Parse --at %q returned error: %v", value, err)
		}
		if cmd.Export.AtSeconds != want {
			t.Fatalf("AtSeconds for %q = %v, want %v", value, cmd.Export.AtSeconds, want)
		}
	}
}

func TestParseExportRejectsDurationForSingleFrameOutputs(t *testing.T) {
	for _, output := range []string{"out.png", "out.jpg", "out.jpeg", "out.txt", "out.ansi"} {
		_, err := Parse([]string{"export", "--duration", "3s", "clip.mov", output})
		if err == nil {
			t.Fatalf("Parse returned nil error for --duration with %s", output)
		}
	}
}

func TestParseExportRejectsInvalidTimeValues(t *testing.T) {
	for _, value := range []string{"", "abc", "-1s", "1:2:3:4", "1m"} {
		_, err := Parse([]string{"export", "--at", value, "clip.mov", "out.png"})
		if err == nil {
			t.Fatalf("Parse returned nil error for invalid --at %q", value)
		}
	}
}

func TestParseExportRejectsInvalidWidth(t *testing.T) {
	_, err := Parse([]string{"export", "--width", "0", "clip.mov", "clip.mp4"})
	if err == nil {
		t.Fatal("Parse returned nil error for invalid export width")
	}
}

func TestParseExportRejectsInvalidFPS(t *testing.T) {
	_, err := Parse([]string{"export", "--fps", "0", "clip.mov", "clip.mp4"})
	if err == nil {
		t.Fatal("Parse returned nil error for invalid export FPS")
	}
}

func TestParseExportRejectsInvalidBitrate(t *testing.T) {
	_, err := Parse([]string{"export", "--bitrate", "4mbps", "clip.mov", "clip.mp4"})
	if err == nil {
		t.Fatal("Parse returned nil error for invalid export bitrate")
	}
}

func TestParseExportRejectsUnknownOption(t *testing.T) {
	_, err := Parse([]string{"export", "--height", "80", "clip.mov", "clip.mp4"})
	if err == nil {
		t.Fatal("Parse returned nil error for unknown export option")
	}
}

func TestHelpMentionsEverything(t *testing.T) {
	help := HelpText()
	want := []string{
		"mojify <film>", `mojify "https://`, "mojify play", "mojify export <film> <output>", "mojify probe <film>",
		"mojify doctor", "mojify --version", "ffmpeg", "ffprobe", "ffplay", "yt-dlp",
		"default, mono, ascii, blocks",
		".mp4 .webm .mov .gif .apng .png .jpg .jpeg .txt .ansi",
	}
	var cmd Command
	for _, name := range []string{"play", "export"} {
		for _, f := range flagsOf(name, &cmd) {
			want = append(want, f.name)
		}
	}
	for _, w := range want {
		if !strings.Contains(help, w) {
			t.Errorf("the help doesn't mention %q", w)
		}
	}
	for i, line := range strings.Split(help, "\n") {
		if len(line) > 90 {
			t.Errorf("line %d of the help is %d long: %s", i+1, len(line), line)
		}
	}
}
