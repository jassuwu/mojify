package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jass/mojify/packages/core/internal/cli"
)

func main() {
	cmd, err := cli.Parse(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	switch cmd.Kind {
	case cli.WelcomeCommand:
		fmt.Print(cli.WelcomeText())
	case cli.HelpCommand:
		fmt.Print(cli.HelpText())
	case cli.VersionCommand:
		fmt.Print(cli.VersionText())
	case cli.DoctorCommand:
		run(func(ctx context.Context) error { return cli.RunDoctor(ctx, os.Stdout) })
	case cli.PlayCommand:
		run(func(ctx context.Context) error {
			return cli.RunPlay(ctx, cmd.InputPath, os.Stdin, os.Stdout, os.Stderr, cmd.Play)
		})
	case cli.ProbeCommand:
		run(func(ctx context.Context) error { return cli.RunProbe(ctx, cmd.InputPath, os.Stdout, os.Stderr) })
	case cli.ExportCommand:
		run(func(ctx context.Context) error {
			return cli.RunExport(ctx, cmd.InputPath, cmd.OutputPath, os.Stderr, cmd.Export)
		})
	}
}

// run does a command and ends the program if it didn't work out. By the time it returns the terminal
// is itself again and temporary files are gone, so there is nothing left to do but say why.
func run(command func(context.Context) error) {
	ctx, signalled := cli.UntilSignal()
	err := command(ctx)
	if sig := signalled(); sig != nil {
		cli.DieOf(sig, false)
	}
	switch {
	case err == nil:
	case errors.Is(err, cli.ErrInterrupted):
		cli.DieOf(os.Interrupt, true)
	case errors.Is(err, cli.ErrSaid):
		os.Exit(1)
	default:
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
