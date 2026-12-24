package exporter

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestEstimateExportFrameTotalUsesDurationAndExplicitFPS(t *testing.T) {
	info := InputProgressInfo{
		SourceFPS:       60,
		FrameCount:      600,
		DurationSeconds: 10,
	}
	layout := Layout{FPS: 12}
	options := Options{FPS: 12}

	total := estimateExportFrameTotal(info, layout, options)

	if total != 120 {
		t.Fatalf("total = %d, want 120", total)
	}
}

func TestEstimateExportFrameTotalUsesDurationAndProbedFPS(t *testing.T) {
	info := InputProgressInfo{
		SourceFPS:       29.97,
		FrameCount:      0,
		DurationSeconds: 8.008,
	}
	layout := Layout{FPS: 29.97}

	total := estimateExportFrameTotal(info, layout, Options{})

	if total != 240 {
		t.Fatalf("total = %d, want 240", total)
	}
}

func TestEstimateExportFrameTotalFallsBackToSourceFramesWithoutFPSConversion(t *testing.T) {
	info := InputProgressInfo{
		SourceFPS:       0,
		FrameCount:      240,
		DurationSeconds: 0,
	}
	layout := Layout{FPS: 24}

	total := estimateExportFrameTotal(info, layout, Options{})

	if total != 240 {
		t.Fatalf("total = %d, want 240", total)
	}
}

func TestEstimateExportFrameTotalDoesNotUseFullSourceFramesAfterAt(t *testing.T) {
	info := InputProgressInfo{
		SourceFPS:       0,
		FrameCount:      240,
		DurationSeconds: 0,
	}
	layout := Layout{FPS: 24}
	options := Options{HasAt: true, AtSeconds: 5}

	total := estimateExportFrameTotal(info, layout, options)

	if total != 0 {
		t.Fatalf("total = %d, want 0", total)
	}
}

func TestEstimateExportFrameTotalRejectsSourceFramesWhenFPSConversionIsRequested(t *testing.T) {
	info := InputProgressInfo{
		SourceFPS:       60,
		FrameCount:      600,
		DurationSeconds: 0,
	}
	layout := Layout{FPS: 12}
	options := Options{FPS: 12}

	total := estimateExportFrameTotal(info, layout, options)

	if total != 0 {
		t.Fatalf("total = %d, want 0", total)
	}
}

func TestEstimateExportFrameTotalDoesNotUseDefaultFPSForUnknownSourceFPS(t *testing.T) {
	info := InputProgressInfo{
		SourceFPS:       0,
		FrameCount:      0,
		DurationSeconds: 10,
	}
	layout := Layout{FPS: 24}

	total := estimateExportFrameTotal(info, layout, Options{})

	if total != 0 {
		t.Fatalf("total = %d, want 0", total)
	}
}

func TestProgressIsOneLineThatChanges(t *testing.T) {
	var out bytes.Buffer
	clock := &fakeClock{now: time.Unix(0, 0)}
	reporter := newProgressReporter(&out, progressReporterOptions{Interactive: true, TotalFrames: 10, Label: "x.gif, 480x208", Now: clock.Now})
	reporter.Start()
	clock.Advance(200 * time.Millisecond)
	reporter.Frame(5)
	reporter.Finalizing(10)
	reporter.Clear()
	got := out.String()
	for _, want := range []string{"x.gif, 480x208: 0%", "\x1b[2K\rx.gif, 480x208: 50%", "all 10 frames"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing in %q", want, got)
		}
	}
	if strings.Contains(got, "\n") || !strings.HasSuffix(got, clearProgressLine) {
		t.Errorf("leaves something behind: %q", got)
	}
}

func TestProgressWithoutATotalHasNoPercent(t *testing.T) {
	var out bytes.Buffer
	reporter := newProgressReporter(&out, progressReporterOptions{Label: "x.mp4"})
	reporter.Start()
	for _, n := range []int{17, 100, 101, 200} {
		reporter.Frame(n)
	}
	if got := out.String(); got != "x.mp4: 100 frames\nx.mp4: 200 frames\n" {
		t.Errorf("%q", got)
	}
}

// A long export says how much longer it takes, a short one doesn't bother.
func TestProgressSaysHowMuchIsLeft(t *testing.T) {
	for _, c := range []struct {
		took  time.Duration
		done  int // of 1000
		wants string
	}{
		{4 * time.Second, 1, "x.mp4: 0%"},
		{time.Minute, 0, "x.mp4: 0%"},
		{6 * time.Second, 1, "x.mp4: 0%, 1 h 40 min left"},
		{6 * time.Second, 5, "x.mp4: 0%, 20 min left"},
		{time.Minute, 500, "x.mp4: 50%, 60 s left"},
		{time.Minute, 900, "x.mp4: 90%, 5 s left"},
		{time.Minute, 950, "x.mp4: 95%"},
		{time.Minute, 1010, "x.mp4: 99%"},
	} {
		var out bytes.Buffer
		clock := &fakeClock{now: time.Unix(0, 0)}
		reporter := newProgressReporter(&out, progressReporterOptions{Interactive: true, TotalFrames: 1000, Label: "x.mp4", Now: clock.Now})
		clock.Advance(c.took)
		reporter.Frame(c.done)
		if got := strings.TrimPrefix(out.String(), clearProgressLine); got != c.wants {
			t.Errorf("%d of 1000 after %v: %q, want %q", c.done, c.took, got, c.wants)
		}
	}
}

// A log gets a line for every tenth, and no control characters.
func TestProgressInALog(t *testing.T) {
	var out bytes.Buffer
	reporter := newProgressReporter(&out, progressReporterOptions{TotalFrames: 100, Label: "x.mp4"})
	reporter.Start()
	for i := 1; i <= 25; i++ {
		reporter.Frame(i)
	}
	reporter.Finalizing(100)
	reporter.Clear()
	if got := out.String(); got != "x.mp4: 10%\nx.mp4: 20%\n" {
		t.Errorf("%q", got)
	}
}

func TestProgressTakesItsTime(t *testing.T) {
	var out bytes.Buffer
	clock := &fakeClock{now: time.Unix(0, 0)}
	reporter := newProgressReporter(&out, progressReporterOptions{Interactive: true, TotalFrames: 100, Now: clock.Now})
	reporter.Start()
	reporter.Frame(1)
	clock.Advance(50 * time.Millisecond)
	reporter.Frame(2)
	clock.Advance(50 * time.Millisecond)
	reporter.Frame(3)
	got := out.String()
	if strings.Contains(got, " 1%") || strings.Contains(got, " 2%") || !strings.Contains(got, " 3%") {
		t.Errorf("%q", got)
	}
}

// The total is an estimate, and the encoder isn't done when the last frame is.
func TestProgressNeverSaysAHundred(t *testing.T) {
	var out bytes.Buffer
	reporter := newProgressReporter(&out, progressReporterOptions{TotalFrames: 10})
	for i := 1; i <= 13; i++ {
		reporter.Frame(i)
	}
	if got := out.String(); strings.Contains(got, "100%") || !strings.Contains(got, "90%") {
		t.Errorf("%q", got)
	}
}

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time          { return c.now }
func (c *fakeClock) Advance(d time.Duration) { c.now = c.now.Add(d) }
