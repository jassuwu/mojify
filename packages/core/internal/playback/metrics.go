package playback

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

type Metrics struct {
	mu sync.Mutex

	gridCols int
	gridRows int

	startedAt  time.Time
	finishedAt time.Time

	renderedFrames  int
	presentedFrames int
	skippedFrames   int
	passedFrames    int
	renderTime      time.Duration
	presentTime     time.Duration
	outputBytes     int

	late  []float32 // milliseconds after a frame's time that it was on the screen
	sync  []float32 // milliseconds the picture was behind the sound
	delay time.Duration
	hears bool
	level Level
	moves []string
}

type Snapshot struct {
	GridCols int
	GridRows int

	RenderedFrames       int
	PresentedFrames      int
	SkippedFrames        int
	PassedFrames         int
	EffectiveFPS         float64
	AverageRenderTime    time.Duration
	AveragePresentTime   time.Duration
	AverageBytesPerFrame int
	Elapsed              time.Duration

	// Late and Sync describe, in milliseconds, how long after its time a frame was on the screen, and
	// how far the picture was behind the sound (negative when ahead).
	Late, Sync Spread
	// Drawing is how long it takes from sending a frame until the terminal says it has drawn it, or, if
	// it doesn't Answer, until it has taken it.
	Drawing time.Duration
	Answers bool
	// Level is what was sent at the end, and Moves how it got there.
	Level Level
	Moves []string
}

// Spread sums up many measurements.
type Spread struct {
	N              int
	Mean, P50, P95 float64 // P50 and P95 are of the size, whatever the sign
}

func spread(v []float32) (s Spread) {
	if s.N = len(v); s.N == 0 {
		return s
	}
	size := make([]float64, len(v))
	for i, x := range v {
		s.Mean += float64(x) / float64(len(v))
		size[i] = math.Abs(float64(x))
	}
	sort.Float64s(size)
	s.P50, s.P95 = size[len(size)/2], size[len(size)*95/100]
	return s
}

func NewMetrics(gridCols int, gridRows int) *Metrics {
	return &Metrics{gridCols: gridCols, gridRows: gridRows}
}

func (m *Metrics) Start(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.startedAt = now
	m.finishedAt = time.Time{}
}

func (m *Metrics) Finish(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.finishedAt = now
}

func (m *Metrics) RecordRendered(duration time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.renderedFrames++
	m.renderTime += duration
}

func (m *Metrics) RecordPresented(bytes int, duration time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.presentedFrames++
	m.outputBytes += bytes
	m.presentTime += duration
}

func (m *Metrics) RecordSkipped(count int) {
	if count <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.skippedFrames += count
}

// RecordPassed notes that so many frames of the film went by while it played, shown or not.
func (m *Metrics) RecordPassed(count int) {
	if count <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.passedFrames += count
}

const maxSamples = 1 << 20 // five hours at 60 a second

// RecordShown notes when a frame was on the screen, relative to its time.
func (m *Metrics) RecordShown(late time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.late) < maxSamples {
		m.late = append(m.late, float32(late.Seconds()*1000))
	}
}

// RecordSync notes how far a frame was behind the sound when it was on the screen.
func (m *Metrics) RecordSync(behind time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sync) < maxSamples {
		m.sync = append(m.sync, float32(behind.Seconds()*1000))
	}
}

// RecordTerminal notes how long the terminal takes for a frame, how we know, and what it is being sent.
func (m *Metrics) RecordTerminal(drawing time.Duration, answers bool, level Level) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.delay, m.hears, m.level = drawing, answers, level
}

// RecordMove notes that something else is being sent from now on, and why.
func (m *Metrics) RecordMove(seconds float64, level Level, why string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.level = level
	if len(m.moves) < 20 {
		m.moves = append(m.moves, fmt.Sprintf("  at %.1f s: %s, %s", seconds, level, why))
	}
}

// RecordGrid notes the size of the picture after it changed.
func (m *Metrics) RecordGrid(cols, rows int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gridCols, m.gridRows = cols, rows
}

func (m *Metrics) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()

	elapsed := time.Duration(0)
	if !m.startedAt.IsZero() {
		end := m.finishedAt
		if end.IsZero() {
			end = time.Now()
		}
		elapsed = end.Sub(m.startedAt)
	}

	effectiveFPS := 0.0
	if elapsed > 0 {
		effectiveFPS = float64(m.presentedFrames) / elapsed.Seconds()
	}

	averageRenderTime := time.Duration(0)
	if m.renderedFrames > 0 {
		averageRenderTime = m.renderTime / time.Duration(m.renderedFrames)
	}

	averagePresentTime := time.Duration(0)
	averageBytesPerFrame := 0
	if m.presentedFrames > 0 {
		averagePresentTime = m.presentTime / time.Duration(m.presentedFrames)
		averageBytesPerFrame = m.outputBytes / m.presentedFrames
	}

	return Snapshot{
		GridCols:             m.gridCols,
		GridRows:             m.gridRows,
		RenderedFrames:       m.renderedFrames,
		PresentedFrames:      m.presentedFrames,
		SkippedFrames:        m.skippedFrames,
		PassedFrames:         m.passedFrames,
		EffectiveFPS:         effectiveFPS,
		AverageRenderTime:    averageRenderTime,
		AveragePresentTime:   averagePresentTime,
		AverageBytesPerFrame: averageBytesPerFrame,
		Elapsed:              elapsed,
		Late:                 spread(m.late),
		Sync:                 spread(m.sync),
		Drawing:              m.delay,
		Answers:              m.hears,
		Level:                m.level,
		Moves:                append([]string(nil), m.moves...),
	}
}

// Line sums it up for somebody who wants to know whether it went well: 24 of 24 fps, 2 frames dropped,
// 0.4 MB/s. The film has filmFPS, of which mojify wanted to show playedFPS.
func (m *Metrics) Line(filmFPS, playedFPS float64) string {
	s := m.Snapshot()
	if s.PresentedFrames == 0 {
		return "no picture was shown"
	}
	var parts []string
	if s.PassedFrames > 1 && filmFPS > 0 {
		fps := min(filmFPS, playedFPS) * min(1, float64(s.PresentedFrames)/float64(s.PassedFrames))
		parts = append(parts, fmt.Sprintf("%s of %s fps", short(fps), short(filmFPS)))
		switch s.SkippedFrames {
		case 0:
			parts = append(parts, "no frames dropped")
		case 1:
			parts = append(parts, "1 frame dropped")
		default:
			parts = append(parts, fmt.Sprintf("%d frames dropped", s.SkippedFrames))
		}
	} else {
		parts = append(parts, "one picture")
	}
	if seconds := s.Elapsed.Seconds(); seconds > 0 {
		rate := float64(s.AverageBytesPerFrame*s.PresentedFrames) / seconds
		if rate < 1e5 {
			parts = append(parts, fmt.Sprintf("%.0f KB/s", rate/1e3))
		} else {
			parts = append(parts, fmt.Sprintf("%.1f MB/s", rate/1e6))
		}
	}
	return strings.Join(parts, ", ")
}

func short(v float64) string { return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0") }

// Summary is everything there is to know.
func (m *Metrics) Summary() string {
	snapshot := m.Snapshot()
	out := fmt.Sprintf(
		"playback stats\nrender grid: %dx%d\nrendered frames: %d\npresented frames: %d\nskipped frames: %d\neffective fps: %.2f\navg render time: %s\navg present time: %s\navg bytes/frame: %d\n",
		snapshot.GridCols,
		snapshot.GridRows,
		snapshot.RenderedFrames,
		snapshot.PresentedFrames,
		snapshot.SkippedFrames,
		snapshot.EffectiveFPS,
		snapshot.AverageRenderTime,
		snapshot.AveragePresentTime,
		snapshot.AverageBytesPerFrame,
	)
	if s := snapshot.Elapsed.Seconds(); s > 0 {
		out += fmt.Sprintf("output: %.2f MB/s\n", float64(snapshot.AverageBytesPerFrame*snapshot.PresentedFrames)/1e6/s)
	}
	if l := snapshot.Late; l.N > 0 {
		out += fmt.Sprintf("frame timing: %+.1f ms on average, half within %.1f, 95%% within %.1f\n", l.Mean, l.P50, l.P95)
	}
	if y := snapshot.Sync; y.N > 0 {
		out += fmt.Sprintf("picture behind sound: %+.1f ms on average, half within %.1f, 95%% within %.1f\n", y.Mean, y.P50, y.P95)
	}
	if l := snapshot.Level; l.Every > 0 {
		how := "drawn"
		if !snapshot.Answers {
			how = "taken (the terminal doesn't answer)"
		}
		out += fmt.Sprintf("frame %s after: %.1f ms\nsent at the end: %s\n", how, snapshot.Drawing.Seconds()*1000, l)
		for _, move := range snapshot.Moves {
			out += move + "\n"
		}
	}
	return out
}
