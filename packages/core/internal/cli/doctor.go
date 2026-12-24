package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/jass/mojify/packages/core/internal/doctor"
)

func RunDoctor(ctx context.Context, stdout io.Writer) error {
	err := runDoctorWithOptions(ctx, stdout, doctor.Options{})
	if !errors.Is(err, context.Canceled) && isTerminalWriter(stdout) {
		writeTerminalReport(stdout, currentTerminal(), true)
	}
	return err
}

func runDoctorWithOptions(ctx context.Context, stdout io.Writer, options doctor.Options) error {
	wait := newWaiting(stdout)
	options.Begin = func(check doctor.Check) {
		if wait.width != nil {
			wait.say("asking ", check.Name, " ...")
		}
	}
	options.Done = func(result doctor.Result) {
		wait.clear()
		fmt.Fprintln(stdout, result)
	}
	report := doctor.Run(ctx, options)
	wait.clear()
	if report.Interrupted {
		return context.Canceled
	}
	fmt.Fprintf(stdout, "\n%s\n", report.Summary())
	if !report.OK() {
		return ErrSaid
	}
	return nil
}
