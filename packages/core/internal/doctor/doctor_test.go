package doctor

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jass/mojify/packages/core/internal/install"
)

type fakeResponse struct {
	stdout         string
	stderr         string
	err            error
	waitForContext bool
}

type fakeRunner map[string]fakeResponse

func (runner fakeRunner) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
	response, ok := runner[name]
	if !ok {
		return nil, nil, &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	if response.waitForContext {
		<-ctx.Done()
		return nil, nil, ctx.Err()
	}
	return []byte(response.stdout), []byte(response.stderr), response.err
}

func TestRunReportsVersionsAndOptionalWarnings(t *testing.T) {
	report := Run(context.Background(), Options{
		Runner: fakeRunner{
			"ffmpeg":  {stdout: "ffmpeg version 8.0.1 Copyright\n"},
			"ffprobe": {stdout: "ffprobe version 8.0.1 Copyright\n"},
			"yt-dlp":  {stdout: "2026.05.22\n"},
		}.Run,
		Timeout: time.Second,
	})

	if !report.OK() {
		t.Fatalf("report.OK() = false, want true: %#v", report.Results)
	}
	assertResult(t, report, "ffmpeg", StatusOK, "8.0.1", "")
	assertResult(t, report, "ffprobe", StatusOK, "8.0.1", "")
	assertResult(t, report, "ffplay", StatusWarn, "", "no sound without it: "+install.How("ffplay"))
	assertResult(t, report, "yt-dlp", StatusOK, "2026.05.22", "")

	wantSummary := "films play, without sound."
	if got := report.Summary(); got != wantSummary {
		t.Fatalf("Summary() = %q, want %q", got, wantSummary)
	}
}

func TestRunFailsWhenRequiredToolIsMissing(t *testing.T) {
	report := Run(context.Background(), Options{
		Runner: fakeRunner{
			"ffmpeg": {stdout: "ffmpeg version 8.0.1 Copyright\n"},
			"ffplay": {stdout: "ffplay version 8.0.1 Copyright\n"},
			"yt-dlp": {stdout: "2026.05.22\n"},
		}.Run,
		Timeout: time.Second,
	})

	if report.OK() {
		t.Fatalf("report.OK() = true, want false: %#v", report.Results)
	}
	assertResult(t, report, "ffprobe", StatusError, "", "nothing plays without it: "+install.How("ffprobe"))

	wantSummary := "nothing plays until ffmpeg and ffprobe work."
	if got := report.Summary(); got != wantSummary {
		t.Fatalf("Summary() = %q, want %q", got, wantSummary)
	}
}

func TestRunClassifiesFailuresBySeverity(t *testing.T) {
	report := Run(context.Background(), Options{
		Runner: fakeRunner{
			"ffmpeg":  {stderr: "broken ffmpeg\nextra detail", err: errors.New("exit status 1")},
			"ffprobe": {stdout: "ffprobe version 8.0.1 Copyright\n"},
			"ffplay":  {stderr: "audio unavailable\n", err: errors.New("exit status 1")},
			"yt-dlp":  {stdout: "2026.05.22\n"},
		}.Run,
		Timeout: time.Second,
	})

	if report.OK() {
		t.Fatalf("report.OK() = true, want false: %#v", report.Results)
	}
	assertResult(t, report, "ffmpeg", StatusError, "", "it says: broken ffmpeg")
	assertResult(t, report, "ffplay", StatusWarn, "", "it says: audio unavailable")
}

func TestRunDoesNotTreatEveryExecErrorAsMissing(t *testing.T) {
	report := Run(context.Background(), Options{
		Runner: fakeRunner{
			"ffmpeg":  {err: &exec.Error{Name: "ffmpeg", Err: exec.ErrDot}},
			"ffprobe": {stdout: "ffprobe version 8.0.1 Copyright\n"},
			"ffplay":  {stdout: "ffplay version 8.0.1 Copyright\n"},
			"yt-dlp":  {stdout: "2026.05.22\n"},
		}.Run,
		Timeout: time.Second,
	})

	if report.OK() {
		t.Fatalf("report.OK() = true, want false: %#v", report.Results)
	}
	assertResult(t, report, "ffmpeg", StatusError, "", "exec: \"ffmpeg\": cannot run executable found relative to current directory")
}

func TestRunReportsTimeouts(t *testing.T) {
	report := Run(context.Background(), Options{
		Runner: fakeRunner{
			"ffmpeg":  {waitForContext: true},
			"ffprobe": {stdout: "ffprobe version 8.0.1 Copyright\n"},
			"ffplay":  {stdout: "ffplay version 8.0.1 Copyright\n"},
			"yt-dlp":  {stdout: "2026.05.22\n"},
		}.Run,
		Timeout: 1 * time.Second,
	})

	if report.OK() {
		t.Fatalf("report.OK() = true, want false: %#v", report.Results)
	}
	assertResult(t, report, "ffmpeg", StatusError, "", "didn't answer in 1 seconds. try again, the first time can take long")
}

func TestRunStopsOnCancellationWithoutHealthFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	report := Run(ctx, Options{
		Runner: func(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
			calls++
			cancel()
			<-ctx.Done()
			return nil, nil, ctx.Err()
		},
		Timeout: time.Second,
	})

	if !report.Interrupted {
		t.Fatalf("Interrupted = false, want true: %#v", report)
	}
	if len(report.Results) != 0 {
		t.Fatalf("Results = %#v, want no health results for interrupted check", report.Results)
	}
	if calls != 1 {
		t.Fatalf("runner calls = %d, want 1", calls)
	}
	if got := report.Summary(); got != "" {
		t.Fatalf("Summary() = %q for half a report", got)
	}
}

func TestEveryResultIsSaidAsSoonAsItIsKnown(t *testing.T) {
	var said []string
	report := Run(context.Background(), Options{
		Runner: func(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
			said = append(said, "runs "+name)
			return fakeRunner{"ffmpeg": {stdout: "ffmpeg version 9.1 Copyright\n"}, "ffprobe": {stdout: "ffprobe version 9.1\n"}, "ffplay": {stdout: "ffplay version 9.1\n"}}.Run(ctx, name, args...)
		},
		Begin: func(c Check) { said = append(said, "asks "+c.Name) },
		Done:  func(r Result) { said = append(said, r.String()) },
	})
	want := []string{
		"asks ffmpeg", "runs ffmpeg", "ok       ffmpeg   9.1",
		"asks ffprobe", "runs ffprobe", "ok       ffprobe  9.1",
		"asks ffplay", "runs ffplay", "ok       ffplay   9.1",
		"asks yt-dlp", "runs yt-dlp", "missing  yt-dlp   no links without it: " + install.How("yt-dlp"),
	}
	if strings.Join(said, "\n") != strings.Join(want, "\n") {
		t.Errorf("said\n%s\nwant\n%s", strings.Join(said, "\n"), strings.Join(want, "\n"))
	}
	if got := report.Summary(); got != "films play. links don't." {
		t.Errorf("Summary() = %q", got)
	}
}

func TestDefaultTimeoutOutlastsAColdStartOfYTDLP(t *testing.T) {
	if DefaultTimeout < 10*time.Second {
		t.Errorf("DefaultTimeout = %s", DefaultTimeout)
	}
}

func assertResult(t *testing.T, report Report, name string, status Status, version string, detail string) {
	t.Helper()
	for _, result := range report.Results {
		if result.Name != name {
			continue
		}
		if result.Status != status || result.Version != version || result.Detail != detail {
			t.Fatalf("%s result = %#v, want status=%q version=%q detail=%q", name, result, status, version, detail)
		}
		return
	}
	t.Fatalf("missing result for %s in %#v", name, report.Results)
}
