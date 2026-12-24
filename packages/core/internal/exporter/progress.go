package exporter

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"sync"
	"time"
)

const (
	progressUpdateInterval = 100 * time.Millisecond
	progressLogStepPercent = 10
	progressLogStepFrames  = 100
	clearProgressLine      = "\x1b[2K\r"
)

type InputProgressInfo struct {
	SourceFPS       float64
	FrameCount      int
	DurationSeconds float64
}

func estimateExportFrameTotal(info InputProgressInfo, layout Layout, options Options) int {
	if info.DurationSeconds > 0 && layout.FPS > 0 && (options.FPS > 0 || info.SourceFPS > 0) {
		total := int(math.Round(info.DurationSeconds * layout.FPS))
		if total > 0 {
			return total
		}
	}
	if options.HasAt && !options.HasDuration {
		return 0
	}
	if options.FPS <= 0 && info.FrameCount > 0 {
		return info.FrameCount
	}
	return 0
}

type progressReporterOptions struct {
	Interactive bool
	TotalFrames int
	Label       string // what is being made
	Now         func() time.Time
}

// progressReporter says how far an export is: in one line that keeps changing for somebody who watches,
// in a line for every tenth of it for a log.
type progressReporter struct {
	mu             sync.Mutex
	out            io.Writer
	interactive    bool
	totalFrames    int
	label          string
	now            func() time.Time
	began          time.Time
	lastUpdate     time.Time
	nextLogPercent int
	nextLogFrame   int
	open           bool // the line is on the screen
}

func newProgressReporter(out io.Writer, options progressReporterOptions) *progressReporter {
	now := options.Now
	if now == nil {
		now = time.Now
	}
	return &progressReporter{
		out:            out,
		interactive:    options.Interactive,
		totalFrames:    max(options.TotalFrames, 0),
		label:          options.Label,
		now:            now,
		began:          now(),
		nextLogPercent: progressLogStepPercent,
		nextLogFrame:   progressLogStepFrames,
	}
}

func (p *progressReporter) Start() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.interactive {
		p.write(p.status(0))
	}
}

func (p *progressReporter) Frame(renderedFrames int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.interactive:
		if p.lastUpdate.IsZero() || p.now().Sub(p.lastUpdate) >= progressUpdateInterval {
			p.write(p.status(renderedFrames))
		}
	case p.totalFrames <= 0:
		if renderedFrames >= p.nextLogFrame {
			p.write(p.status(renderedFrames))
			for p.nextLogFrame <= renderedFrames {
				p.nextLogFrame += progressLogStepFrames
			}
		}
	default:
		if percent := p.percent(renderedFrames); percent >= p.nextLogPercent {
			p.write(p.status(renderedFrames))
			for p.nextLogPercent <= percent {
				p.nextLogPercent += progressLogStepPercent
			}
		}
	}
}

// Finalizing: all frames are with the encoder, which may need a while to finish.
func (p *progressReporter) Finalizing(renderedFrames int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.interactive {
		p.write(p.label + ": all " + strconv.Itoa(renderedFrames) + " frames drawn, now the file")
	}
}

// Clear takes the line away.
func (p *progressReporter) Clear() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open {
		fmt.Fprint(p.out, clearProgressLine)
		p.open = false
	}
}

func (p *progressReporter) status(renderedFrames int) string {
	if p.totalFrames <= 0 {
		return fmt.Sprintf("%s: %d frames", p.label, renderedFrames)
	}
	return fmt.Sprintf("%s: %d%%%s", p.label, p.percent(renderedFrames), p.left(renderedFrames))
}

// left is how much longer it will take, once that can be told and is worth telling.
func (p *progressReporter) left(renderedFrames int) string {
	took := p.now().Sub(p.began)
	if took < 5*time.Second || renderedFrames <= 0 || renderedFrames >= p.totalFrames {
		return ""
	}
	left := time.Duration(float64(took) / float64(renderedFrames) * float64(p.totalFrames-renderedFrames))
	switch minutes := int(math.Round(left.Minutes())); {
	case left < 5*time.Second:
		return ""
	case left < 90*time.Second:
		return fmt.Sprintf(", %d s left", int(math.Round(left.Seconds()/5))*5)
	case minutes < 90:
		return fmt.Sprintf(", %d min left", minutes)
	default:
		return fmt.Sprintf(", %d h %d min left", minutes/60, minutes%60)
	}
}

// percent never says 100: the total is an estimate, and after the last frame comes the encoder.
func (p *progressReporter) percent(renderedFrames int) int {
	return min(99, max(0, renderedFrames)*100/p.totalFrames)
}

func (p *progressReporter) write(line string) {
	p.lastUpdate = p.now()
	if p.interactive {
		fmt.Fprint(p.out, clearProgressLine+line)
		p.open = true
		return
	}
	fmt.Fprintln(p.out, line)
}
