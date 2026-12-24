package playback

import (
	"strings"
	"testing"
	"time"
)

func TestMetricsSnapshotCalculatesPlaybackValues(t *testing.T) {
	metrics := NewMetrics(120, 40)
	start := time.Unix(10, 0)
	metrics.Start(start)
	metrics.RecordRendered(10 * time.Millisecond)
	metrics.RecordRendered(30 * time.Millisecond)
	metrics.RecordPresented(1000, 5*time.Millisecond)
	metrics.RecordPresented(1400, 15*time.Millisecond)
	metrics.RecordSkipped(3)
	metrics.Finish(start.Add(2 * time.Second))

	snapshot := metrics.Snapshot()
	if snapshot.GridCols != 120 || snapshot.GridRows != 40 {
		t.Fatalf("grid = %dx%d, want 120x40", snapshot.GridCols, snapshot.GridRows)
	}
	if snapshot.RenderedFrames != 2 {
		t.Fatalf("RenderedFrames = %d, want 2", snapshot.RenderedFrames)
	}
	if snapshot.PresentedFrames != 2 {
		t.Fatalf("PresentedFrames = %d, want 2", snapshot.PresentedFrames)
	}
	if snapshot.SkippedFrames != 3 {
		t.Fatalf("SkippedFrames = %d, want 3", snapshot.SkippedFrames)
	}
	if snapshot.EffectiveFPS != 1 {
		t.Fatalf("EffectiveFPS = %f, want 1", snapshot.EffectiveFPS)
	}
	if snapshot.AverageRenderTime != 20*time.Millisecond {
		t.Fatalf("AverageRenderTime = %s, want 20ms", snapshot.AverageRenderTime)
	}
	if snapshot.AveragePresentTime != 10*time.Millisecond {
		t.Fatalf("AveragePresentTime = %s, want 10ms", snapshot.AveragePresentTime)
	}
	if snapshot.AverageBytesPerFrame != 1200 {
		t.Fatalf("AverageBytesPerFrame = %d, want 1200", snapshot.AverageBytesPerFrame)
	}
}

func TestMetricsSummaryContainsHumanReadableFields(t *testing.T) {
	metrics := NewMetrics(80, 24)
	start := time.Unix(10, 0)
	metrics.Start(start)
	metrics.RecordRendered(2 * time.Millisecond)
	metrics.RecordPresented(512, 3*time.Millisecond)
	metrics.RecordSkipped(1)
	metrics.Finish(start.Add(time.Second))

	summary := metrics.Summary()
	for _, want := range []string{
		"playback stats",
		"render grid: 80x24",
		"rendered frames: 1",
		"presented frames: 1",
		"skipped frames: 1",
		"effective fps: 1.00",
		"avg render time: 2ms",
		"avg present time: 3ms",
		"avg bytes/frame: 512",
	} {
		if !strings.Contains(summary, want) {
			t.Fatalf("Summary missing %q in:\n%s", want, summary)
		}
	}
}

func TestMetricsLine(t *testing.T) {
	for name, c := range map[string]struct {
		film, played           float64
		shown, passed, skipped int
		bytes                  int
		want                   string
	}{
		"all of it":              {24, 24, 48, 48, 0, 16667, "24 of 24 fps, no frames dropped, 0.4 MB/s"},
		"a slow machine":         {24, 24, 46, 48, 2, 16667, "23 of 24 fps, 2 frames dropped, 0.4 MB/s"},
		"every other frame":      {25, 25, 25, 50, 1, 2000, "12.5 of 25 fps, 1 frame dropped, 25 KB/s"},
		"more than a screen has": {120, 60, 120, 120, 0, 2000, "60 of 120 fps, no frames dropped, 0.1 MB/s"},
		"23.976":                 {24000. / 1001, 24000. / 1001, 48, 48, 0, 2000, "24 of 24 fps, no frames dropped, 48 KB/s"},
		"a gif's average":        {3.59, 50, 100, 100, 0, 200, "3.6 of 3.6 fps, no frames dropped, 10 KB/s"},
		"a photo":                {0, 25, 1, 1, 0, 40000, "one picture, 20 KB/s"},
		"nothing":                {24, 24, 0, 0, 0, 0, "no picture was shown"},
	} {
		m := NewMetrics(80, 24)
		start := time.Unix(10, 0)
		m.Start(start)
		for i := 0; i < c.shown; i++ {
			m.RecordPresented(c.bytes, time.Millisecond)
		}
		m.RecordPassed(c.passed)
		m.RecordSkipped(c.skipped)
		m.Finish(start.Add(2 * time.Second))
		if got := m.Line(c.film, c.played); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
