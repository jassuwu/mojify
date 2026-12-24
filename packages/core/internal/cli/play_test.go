package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jass/mojify/packages/core/internal/media"
	"github.com/jass/mojify/packages/core/internal/playback"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/termcaps"
)

func TestPrintStatsKeepsTheDetailForAll(t *testing.T) {
	metrics := playback.NewMetrics(4, 2)
	start := time.Unix(10, 0)
	metrics.Start(start)
	metrics.RecordRendered(time.Millisecond)
	metrics.RecordPresented(100, time.Millisecond)
	metrics.Finish(start.Add(time.Second))

	var out bytes.Buffer
	printStats(&out, PlayOptions{Stats: true, AllStats: true}, metrics, playbackAudioStatus{
		Enabled:      true,
		HasStream:    true,
		Started:      true,
		WarningCount: 1,
	})
	if !strings.Contains(out.String(), "playback stats") {
		t.Fatalf("stats output missing summary:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "audio started: yes") {
		t.Fatalf("stats output missing audio summary:\n%s", out.String())
	}

	out.Reset()
	printStats(&out, PlayOptions{Stats: true}, metrics, playbackAudioStatus{})
	if out.Len() != 0 {
		t.Fatalf("plain --stats wrote %q", out.String())
	}
}

func TestRunPlayRejectsMissingYTDLPForPlatformURL(t *testing.T) {
	err := runPlayWithOptions(context.Background(), "https://example.com/watch?v=demo", os.Stdin, io.Discard, io.Discard, PlayOptions{}, playRunnerOptions{
		YTDLPPath: "definitely-missing-yt-dlp",
	})
	if err == nil || !strings.Contains(err.Error(), "links need yt-dlp: ") {
		t.Fatalf("error = %v, want missing yt-dlp message", err)
	}
}

func TestRunPlayResolvesPlatformURLBeforeProbeAndCleansUp(t *testing.T) {
	tempPath := filepath.Join(t.TempDir(), "source-temp.txt")
	fake := writeFakeYTDLP(t, fakeYTDLPOptions{TempPath: tempPath})
	probeErr := errors.New("stop after probe")
	var probedPath string

	err := runPlayWithOptions(context.Background(), "https://example.com/watch?v=demo", os.Stdin, io.Discard, io.Discard, PlayOptions{}, playRunnerOptions{
		YTDLPPath: fake.Path,
		Probe: func(ctx context.Context, path string) (media.Info, error) {
			probedPath = path
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("resolved source missing before probe: %v", err)
			}
			return media.Info{}, probeErr
		},
	})
	if err == nil || !errors.Is(err, probeErr) {
		t.Fatalf("error = %v, want probe sentinel", err)
	}
	if !strings.HasSuffix(probedPath, "Demo_Title [abc123].mp4") {
		t.Fatalf("probe path = %q, want resolved downloaded file", probedPath)
	}
	tempDirData, err := os.ReadFile(tempPath)
	if err != nil {
		t.Fatalf("read temp path: %v", err)
	}
	tempDir := strings.TrimSpace(string(tempDirData))
	if _, err := os.Stat(tempDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temp dir still exists after play probe error, stat err = %v", err)
	}
}

func TestRunPlayAcceptsSelectedRecipeBeforeProbe(t *testing.T) {
	probeErr := errors.New("stop after probe")
	var probedPath string

	err := runPlayWithOptions(context.Background(), "clip.mov", os.Stdin, io.Discard, io.Discard, PlayOptions{
		Recipe: render.MustRecipeByName("blocks"),
	}, playRunnerOptions{
		Probe: func(ctx context.Context, path string) (media.Info, error) {
			probedPath = path
			return media.Info{}, probeErr
		},
	})
	if err == nil || !errors.Is(err, probeErr) {
		t.Fatalf("error = %v, want probe sentinel", err)
	}
	if probedPath != "clip.mov" {
		t.Fatalf("probe path = %q, want clip.mov", probedPath)
	}
}

func TestExplainSource(t *testing.T) {
	dir := t.TempDir()
	empty, junk := filepath.Join(dir, "empty.mp4"), filepath.Join(dir, "junk.mp4")
	if err := errors.Join(os.WriteFile(empty, nil, 0o600), os.WriteFile(junk, []byte("junk"), 0o600)); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("whatever")
	noTool := &media.MissingError{Tool: "ffprobe"}
	says := func(s string) error { return &media.ToolError{Tool: "ffprobe", Said: s, Err: cause} }
	for _, c := range []struct {
		path, want string
		cause      error
	}{
		{filepath.Join(dir, "none.mp4"), "there is no file", cause},
		{dir, "is a folder", cause},
		{junk, "is stored in tiles, and this ffmpeg is too old to put them together. version 7 can", media.ErrOldFFmpeg},
		{empty, "empty.mp4 is empty", cause},
		{junk, "can't read junk.mp4: whatever", cause},
		{junk, "can't read junk.mp4. ffprobe says: the moon is wrong", says("the moon is wrong")},
		{junk, "junk.mp4 is broken, or isn't a video", says("junk.mp4: Invalid data found when processing input")},
		{junk, "there is no picture in junk.mp4, only sound", media.ErrNoPicture},
		{junk, "ffprobe isn't installed: ", noTool},
	} {
		err := explainSource(c.path, c.cause)
		if !strings.HasSuffix(err.Error(), c.want) && !strings.HasPrefix(err.Error(), c.want) || !errors.Is(err, c.cause) {
			t.Errorf("%s: %v", c.path, err)
		}
	}
}

func TestAFolderSaysHowToPlayAllOfIt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my films")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	play := func() string {
		err := RunPlay(context.Background(), dir+"/", nil, io.Discard, io.Discard, PlayOptions{})
		if err == nil {
			t.Fatal("played a folder")
		}
		return err.Error()
	}
	if got := play(); got != "my films is a folder" {
		t.Errorf("an empty one: %s", got)
	}
	for _, name := range []string{"a.mp4", "b.MKV", "c.MKV", ".d.mp4", ".e.mp4", "f.txt", "g.txt", "h.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := play(), `my films is a folder. for all films in it: for f in '`+dir+`'/*.MKV; do mojify "$f"; done`; got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
	for path, want := range map[string]string{"films/öl": "films/öl", "it's": `'it'\''s'`, "a$b": "'a$b'"} {
		if got := forShell(path); got != want {
			t.Errorf("%s becomes %s, want %s", path, got, want)
		}
	}
}

func TestLooksGoRoundFromTheChosenOne(t *testing.T) {
	names := func(recipe render.Recipe) string {
		list, first := looks(recipe, termcaps.Caps{Sets: termcaps.ASCII | termcaps.Blocks | termcaps.Emoji})
		var s []string
		for i := range list {
			l := list[(first+i)%len(list)]
			if p, err := l.New(); err != nil || p == nil {
				t.Errorf("%s: %v", l.Name, err)
			}
			s = append(s, l.Name)
		}
		return strings.Join(s, " ")
	}
	for recipe, want := range map[render.Recipe]string{
		{}:                                 "default mono ascii blocks",
		render.MustRecipeByName("default"): "default mono ascii blocks",
		render.MustRecipeByName("ascii"):   "ascii blocks default mono",
	} {
		if got := names(recipe); got != want {
			t.Errorf("%q goes through %q, want %q", recipe.Name, got, want)
		}
	}
}

func TestNoSynchronizedOutputInTmux(t *testing.T) {
	if !features(termcaps.Caps{Sync: true}).Sync {
		t.Error("not used where it helps")
	}
	if features(termcaps.Caps{Sync: true, Multiplexer: "tmux"}).Sync {
		t.Error("tmux would draw everything again for every frame")
	}
}
