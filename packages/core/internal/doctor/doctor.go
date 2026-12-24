package doctor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/jass/mojify/packages/core/internal/install"
)

// DefaultTimeout is long because yt-dlp takes seconds to say its version, and the first time after it was
// installed many more.
const DefaultTimeout = 15 * time.Second

type Status string

const (
	StatusOK    Status = "ok"
	StatusWarn  Status = "warn"
	StatusError Status = "error"
)

type Check struct {
	Name     string
	Args     []string
	Required bool
}

type Result struct {
	Name     string
	Status   Status
	Problem  string // missing, broken or slow, in one word
	Version  string
	Detail   string
	Required bool
}

type Report struct {
	Results     []Result
	Interrupted bool
}

type Runner func(ctx context.Context, name string, args ...string) ([]byte, []byte, error)

type Options struct {
	Runner  Runner
	Timeout time.Duration
	Checks  []Check
	Begin   func(Check)  // called before each check
	Done    func(Result) // and after it
}

func DefaultChecks() []Check {
	return []Check{
		{Name: "ffmpeg", Args: []string{"-version"}, Required: true},
		{Name: "ffprobe", Args: []string{"-version"}, Required: true},
		{Name: "ffplay", Args: []string{"-version"}, Required: false},
		{Name: "yt-dlp", Args: []string{"--version"}, Required: false},
	}
}

func Run(ctx context.Context, options Options) Report {
	runner := options.Runner
	if runner == nil {
		runner = execRunner
	}
	timeout := options.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	checks := options.Checks
	if len(checks) == 0 {
		checks = DefaultChecks()
	}

	results := make([]Result, 0, len(checks))
	for _, check := range checks {
		if ctx.Err() != nil {
			return Report{Results: results, Interrupted: true}
		}
		if options.Begin != nil {
			options.Begin(check)
		}
		result, interrupted := runCheck(ctx, check, runner, timeout)
		if interrupted {
			return Report{Results: results, Interrupted: true}
		}
		results = append(results, result)
		if options.Done != nil {
			options.Done(result)
		}
	}
	return Report{Results: results}
}

func (report Report) OK() bool {
	if report.Interrupted {
		return false
	}
	for _, result := range report.Results {
		if result.Required && result.Status == StatusError {
			return false
		}
	}
	return true
}

// Summary says what all of it means for whoever wants to see a film. An interrupted report means nothing.
func (report Report) Summary() string {
	silent, unlinked := hasNonOK(report, "ffplay"), hasNonOK(report, "yt-dlp")
	switch {
	case report.Interrupted:
		return ""
	case !report.OK():
		return "nothing plays until ffmpeg and ffprobe work."
	case silent && unlinked:
		return "films play, without sound. links don't."
	case silent:
		return "films play, without sound."
	case unlinked:
		return "films play. links don't."
	}
	return "everything works."
}

// String is the line for one program: how it is, its name, and its version or what to do.
func (r Result) String() string {
	word, rest := string(r.Status), r.Version
	if r.Status != StatusOK {
		word, rest = r.Problem, r.Detail
	}
	return fmt.Sprintf("%-8s %-8s %s", word, r.Name, rest)
}

func runCheck(ctx context.Context, check Check, runner Runner, timeout time.Duration) (Result, bool) {
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	stdout, stderr, err := runner(checkCtx, check.Name, check.Args...)
	if err != nil {
		if isInterrupted(checkCtx, err) {
			return Result{}, true
		}
		result := Result{Name: check.Name, Status: StatusWarn, Required: check.Required}
		if check.Required {
			result.Status = StatusError
		}
		result.Problem, result.Detail = explain(checkCtx, check.Name, timeout, stderr, err)
		return result, false
	}

	output := string(stdout)
	if strings.TrimSpace(output) == "" {
		output = string(stderr)
	}
	version := parseVersion(check.Name, output)
	if version == "" {
		version = "available"
	}
	return Result{Name: check.Name, Status: StatusOK, Version: version, Required: check.Required}, false
}

// without is what a missing program costs.
var without = map[string]string{"ffplay": "no sound", "yt-dlp": "no links"}

func explain(ctx context.Context, name string, timeout time.Duration, stderr []byte, err error) (problem, detail string) {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return "slow", fmt.Sprintf("didn't answer in %.0f seconds. try again, the first time can take long", timeout.Seconds())
	}
	if isMissingExecutable(err) {
		lost := without[name]
		if lost == "" {
			lost = "nothing plays"
		}
		return "missing", lost + " without it: " + install.How(name)
	}
	if line := firstLine(string(stderr)); line != "" {
		return "broken", "it says: " + line
	}
	return "broken", err.Error()
}

func isInterrupted(ctx context.Context, err error) bool {
	return errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled)
}

func isMissingExecutable(err error) bool {
	if errors.Is(err, exec.ErrNotFound) {
		return true
	}
	var execErr *exec.Error
	return errors.As(err, &execErr) && errors.Is(execErr.Err, exec.ErrNotFound)
}

func parseVersion(name string, output string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if name == "yt-dlp" {
			fields := strings.Fields(line)
			if len(fields) > 0 {
				return fields[0]
			}
			return line
		}
		fields := strings.Fields(line)
		for i, field := range fields {
			if field == "version" && i+1 < len(fields) {
				return fields[i+1]
			}
		}
		return line
	}
	return ""
}

func firstLine(output string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return line
		}
	}
	return ""
}

func hasNonOK(report Report, name string) bool {
	for _, result := range report.Results {
		if result.Name == name {
			return result.Status != StatusOK
		}
	}
	return false
}

func execRunner(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}
