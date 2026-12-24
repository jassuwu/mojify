package cli

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/jass/mojify/packages/core/internal/exporter"
	xterm "golang.org/x/term"
)

type exportRunnerOptions struct {
	YTDLPPath string
	Export    func(context.Context, string, string, io.Writer, exporter.Options) error
}

func RunExport(ctx context.Context, inputPath string, outputPath string, stderr io.Writer, options ExportOptions) error {
	return runExportWithOptions(ctx, inputPath, outputPath, stderr, options, exportRunnerOptions{})
}

func runExportWithOptions(ctx context.Context, inputPath string, outputPath string, stderr io.Writer, options ExportOptions, runnerOptions exportRunnerOptions) error {
	exportOptions := exporter.Options{
		Width:               options.Width,
		FPS:                 options.FPS,
		Bitrate:             options.Bitrate,
		Overwrite:           options.Overwrite,
		ProgressInteractive: isTerminalWriter(stderr),
		Stats:               options.Stats,
		AllStats:            options.AllStats,
		Workers:             options.Workers,
		InputLabel:          inputPath,
		HasAt:               options.HasAt,
		AtSeconds:           options.AtSeconds,
		HasDuration:         options.HasDuration,
		DurationSeconds:     options.DurationSeconds,
		Recipe:              options.Recipe,
		TextCols:            terminalCols(stderr, os.Stdout, os.Stdin),
	}

	resolved, err := resolveSourceMediaWithOptions(ctx, inputPath, sourceResolverOptions{
		Stderr:    stderr,
		YTDLPPath: runnerOptions.YTDLPPath,
	})
	if err != nil {
		return err
	}
	defer resolved.Cleanup()

	exportFn := runnerOptions.Export
	if exportFn == nil {
		exportFn = exporter.Export
	}
	err = exportFn(ctx, resolved.Path, outputPath, stderr, exportOptions)
	var unreadable *exporter.SourceError
	if errors.As(err, &unreadable) {
		return explainSource(resolved.Path, unreadable.Err)
	}
	return err
}

func isTerminalWriter(writer io.Writer) bool {
	file, ok := writer.(*os.File)
	if !ok {
		return false
	}
	return xterm.IsTerminal(int(file.Fd()))
}

// terminalCols is how wide the terminal is that one of these belongs to, 0 if none does.
func terminalCols(streams ...any) int {
	for _, stream := range streams {
		if file, ok := stream.(*os.File); ok {
			if cols, _, err := xterm.GetSize(int(file.Fd())); err == nil && cols > 0 {
				return cols
			}
		}
	}
	return 0
}
