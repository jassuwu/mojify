package exporter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/image/font/opentype"

	"github.com/jass/mojify/packages/core/internal/exporter/fonts"
	"github.com/jass/mojify/packages/core/internal/media"
	"github.com/jass/mojify/packages/core/internal/paint"
	"github.com/jass/mojify/packages/core/internal/render"
	"github.com/jass/mojify/packages/core/internal/screen"
)

var (
	exportTimeBasedMediaFunc   = exportTimeBasedMedia
	exportSingleFrameMediaFunc = exportSingleFrameMedia
	exportTextFunc             = exportText
)

// SourceError is trouble with reading the source, for whoever can explain it.
type SourceError struct{ Err error }

func (e *SourceError) Error() string { return e.Err.Error() }
func (e *SourceError) Unwrap() error { return e.Err }

// probe looks at the source and checks that what was asked for can be had from it.
func probe(ctx context.Context, inputPath string, options Options) (media.Info, error) {
	info, err := media.ProbeContext(ctx, inputPath)
	if err != nil {
		return info, &SourceError{err}
	}
	name := inputPath
	if options.InputLabel != "" {
		name = options.InputLabel
	}
	if info.Still && options.Format.TimeBased {
		return info, fmt.Errorf("%s doesn't move, so it can't become a %s. it can be .png, .jpg, .txt or .ansi", name, options.Format.Extension)
	}
	return info, CheckTimes(info, options.HasAt, options.AtSeconds, options.HasDuration)
}

// CheckTimes turns down a start after the end, and any time at all in a photo.
func CheckTimes(info media.Info, hasAt bool, at float64, hasDuration bool) error {
	switch {
	case info.Still && hasAt:
		return errors.New("--at is for films. this is a photo")
	case info.Still && hasDuration:
		return errors.New("--duration is for films. this is a photo")
	case hasAt && info.DurationSeconds > 0 && at >= info.DurationSeconds:
		return fmt.Errorf("the film is only %s long", Clock(info.DurationSeconds))
	}
	return nil
}

// Clock writes seconds as 1:23 or 1:02:03.
func Clock(seconds float64) string {
	s := int(max(0, seconds) + 0.001)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// ErrNoDuration: a single picture has no length.
var ErrNoDuration = errors.New("a single picture has no --duration. --at picks the moment")

func ExportMP4(ctx context.Context, inputPath string, outputPath string, stderr io.Writer, options Options) error {
	format := OutputFormat{Extension: ".mp4", Family: OutputFamilyVideo, TimeBased: true, SupportsAudio: true}
	options.Format = format
	return exportTimeBasedMedia(ctx, inputPath, outputPath, stderr, options, format)
}

// decodeSize is the size frames must arrive in: what the painter asks for, or one pixel per cell.
func decodeSize(painter render.Painter, grid render.Grid) (width, height int) {
	if painter != nil {
		if w, h := painter.SampleSize(grid); w > 0 && h > 0 {
			return w, h
		}
	}
	return grid.Cols, grid.Rows
}

func Export(ctx context.Context, inputPath string, outputPath string, stderr io.Writer, options Options) error {
	if err := CheckOutputPath(outputPath, options); err != nil {
		return err
	}
	format, err := resolveOptionsFormat(outputPath, options)
	if err != nil {
		return err
	}
	options.Format = format
	if in, out := stat(inputPath), stat(outputPath); in != nil && out != nil && os.SameFile(in, out) {
		return fmt.Errorf("%s is the film itself. give the output another name", outputPath)
	}
	switch {
	case format.TimeBased:
		return exportTimeBasedMediaFunc(ctx, inputPath, outputPath, stderr, options, format)
	case format.Text:
		return exportTextFunc(ctx, inputPath, outputPath, stderr, options, format)
	case format.SingleFrame:
		return exportSingleFrameMediaFunc(ctx, inputPath, outputPath, stderr, options, format)
	default:
		return fmt.Errorf("unsupported export format family %q", format.Family)
	}
}

// steadyRate is the rate to export at. Where a film's frames come at uneven times, the decoder has to
// be told to even them out, or the export would run at another speed.
func steadyRate(info media.Info) (rate float64, uneven bool) {
	steady := info.Rate.Float()
	if info.FPS <= 0 || info.Animation || info.FPS < steady*0.995 {
		return steady, true
	}
	return info.FPS, info.FPS > steady*1.005 // playing stops at 60 a second, exporting doesn't
}

func exportTimeBasedMedia(ctx context.Context, inputPath string, outputPath string, stderr io.Writer, options Options, format OutputFormat) error {
	options.Format = format
	options.Recipe = recipeOrDefault(options.Recipe)
	info, err := probe(ctx, inputPath, options)
	if err != nil {
		return err
	}
	rate, uneven := steadyRate(info)
	if options.FPS == 0 {
		if format.Extension == ".gif" {
			options.FPS = gifRate(rate)
		} else if uneven {
			options.FPS = rate
		}
	}
	layout, err := ResolveLayout(InputInfo{Width: info.Width, Height: info.Height, FPS: rate}, options)
	if err != nil {
		return err
	}
	var painter render.Painter
	if options.Recipe.Painter != "" {
		if painter, err = newPainter(options.Recipe, layout); err != nil {
			return err
		}
	}
	progress := newProgressReporter(stderr, progressReporterOptions{
		Interactive: options.ProgressInteractive,
		TotalFrames: estimateExportFrameTotal(InputProgressInfo{
			SourceFPS:       info.FPS,
			FrameCount:      info.FrameCount,
			DurationSeconds: progressDuration(info.DurationSeconds, options),
		}, layout, options),
		Now:   options.ProgressClock,
		Label: fmt.Sprintf("%s, %dx%d", filepath.Base(outputPath), layout.OutputWidth, layout.OutputHeight),
	})
	progress.Start()
	defer progress.Clear()

	decodeWidth, decodeHeight := decodeSize(painter, layout.Grid)
	decodeCmd, decodePipe, err := media.StartExportDecoderWithOptions(ctx, media.ExportDecodeOptions{
		Path:            inputPath,
		Width:           decodeWidth,
		Height:          decodeHeight,
		Exact:           painter != nil,
		Clear:           info.Clear,
		Animation:       info.Animation,
		Tiles:           info.Tiles,
		FPS:             options.FPS,
		HasAt:           options.HasAt,
		AtSeconds:       options.AtSeconds,
		HasDuration:     options.HasDuration,
		DurationSeconds: options.DurationSeconds,
	})
	if err != nil {
		return err
	}
	decodeCleaned := false
	defer func() {
		if !decodeCleaned {
			_ = cleanupProcess(decodeCmd, decodePipe)
		}
	}()

	encodeFormat, err := encodeFormatForOutput(format)
	if err != nil {
		return err
	}
	out, err := newOutput(outputPath, options)
	if err != nil {
		return err
	}
	defer out.drop()
	encodeCmd, encodePipe, err := media.StartRawVideoEncoderContext(ctx, media.RawVideoEncodeOptions{
		Format:          encodeFormat,
		InputPath:       inputPath,
		OutputPath:      out.part,
		Width:           layout.OutputWidth,
		Height:          layout.OutputHeight,
		FPS:             layout.FPS,
		Bitrate:         options.Bitrate,
		Overwrite:       true, // it is there, and empty
		IncludeAudio:    format.SupportsAudio,
		HasAt:           options.HasAt,
		AtSeconds:       options.AtSeconds,
		HasDuration:     options.HasDuration,
		DurationSeconds: options.DurationSeconds,
		PictureSeconds:  progressDuration(info.DurationSeconds, options),
	})
	if err != nil {
		return err
	}
	encodeClosed := false
	defer func() {
		if !encodeClosed {
			_ = encodePipe.Close()
			_ = encodeCmd.Wait()
		}
	}()

	workers := resolveExportWorkers(options.Workers)
	metricsClock := exportMetricsClock(options)
	var metrics *exportMetrics
	if options.Stats {
		metrics = newExportMetrics(workers, metricsClock)
		metrics.Start()
	}

	readRGB := func() (render.RGBFrame, error) {
		return media.ReadRawFrame(decodePipe, decodeWidth, decodeHeight)
	}
	writeRaw := func(raw []byte) error {
		_, err := encodePipe.Write(raw)
		return err
	}
	var renderedFrames int
	if painter != nil {
		// A painter remembers what it drew, so painting happens in order here in the reader and only
		// the drawing of pixels is shared out.
		renderedFrames, err = runExportFramePipeline(ctx, exportFramePipelineOptions[render.CharacterFrame]{
			Workers: workers,
			ReadFrame: func() (render.CharacterFrame, error) {
				rgb, err := readRGB()
				if err != nil {
					return render.CharacterFrame{}, err
				}
				start := metricsClock.Now()
				frame := painter.Paint(rgb, layout.Grid)
				if metrics != nil {
					metrics.RecordRender(metricsClock.Now().Sub(start))
				}
				return frame, nil
			},
			NewProcessor: newScreenProcessorFactory(layout, metrics, metricsClock),
			WriteFrame:   writeRaw,
			Progress:     progress,
			Metrics:      metrics,
			Clock:        metricsClock,
		})
	} else {
		renderedFrames, err = runExportFramePipeline(ctx, exportFramePipelineOptions[render.RGBFrame]{
			Workers:      workers,
			ReadFrame:    readRGB,
			NewProcessor: newExportFrameProcessorFactory(layout, metrics, metricsClock, options.Recipe),
			WriteFrame:   writeRaw,
			Progress:     progress,
			Metrics:      metrics,
			Clock:        metricsClock,
		})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		if errors.Is(err, syscall.EPIPE) { // the encoder is gone, and knows why
			_ = encodePipe.Close()
			encodeClosed = true
			if encodeErr := encodeCmd.Wait(); encodeErr != nil {
				return out.cantWrite(media.Failed(encodeCmd, encodeErr))
			}
			return fmt.Errorf("can't write %s. ffmpeg stopped before the end", outputPath)
		}
		return err
	}

	if err := decodePipe.Close(); err != nil {
		return fmt.Errorf("close decoder pipe: %w", err)
	}
	decodeErr := decodeCmd.Wait()
	decodeCleaned = true

	if renderedFrames == 0 {
		if decodeErr != nil {
			return &SourceError{media.Failed(decodeCmd, decodeErr)}
		}
		return nothingThere(inputPath, options)
	}
	broken := stopsEarly(info, options, float64(renderedFrames)/layout.FPS, decodeErr, decodeCmd)

	if err := encodePipe.Close(); err != nil {
		return fmt.Errorf("close encoder pipe: %w", err)
	}
	encodeClosed = true

	progress.Finalizing(renderedFrames)

	encodeErr := encodeCmd.Wait()

	if ctx.Err() != nil {
		return ctx.Err()
	}
	if encodeErr != nil {
		return out.cantWrite(media.Failed(encodeCmd, encodeErr))
	}
	if metrics != nil {
		metrics.Finish()
	}
	progress.Clear()
	if err := out.keep(); err != nil {
		return err
	}
	fmt.Fprintln(stderr, made(outputPath, layout, float64(renderedFrames)/layout.FPS))
	printExportStats(stderr, options, metrics)
	return broken
}

// stopsEarly says so if a film broke off before its end. What there was of it is still worth having.
// ffmpeg thinks it did well as long as there was a picture, so what it said on the way has to do.
func stopsEarly(info media.Info, options Options, seconds float64, err error, decoder *exec.Cmd) error {
	at, end := seconds, info.DurationSeconds
	if options.HasAt {
		at += options.AtSeconds
	}
	if options.HasDuration {
		end = min(end, at-seconds+options.DurationSeconds)
	}
	early := at < end-0.5
	if why := media.Failed(decoder, err); err != nil && (early || info.DurationSeconds <= 0) || early && media.Complained(decoder) {
		return fmt.Errorf("the picture stops at %s. %w", Clock(at), why)
	}
	return nil
}

// made is the line that says what came out: x.gif, 480x204, 3 s, 1.7 MB.
func made(path string, layout Layout, seconds float64) string {
	parts := []string{path}
	if seconds < 0 {
		parts = append(parts, fmt.Sprintf("%d columns, %d rows", layout.Grid.Cols, layout.Grid.Rows))
	} else {
		parts = append(parts, fmt.Sprintf("%dx%d", layout.OutputWidth, layout.OutputHeight))
	}
	if seconds >= 60 {
		parts = append(parts, Clock(seconds))
	} else if seconds > 0 {
		parts = append(parts, strings.TrimSuffix(fmt.Sprintf("%.1f", seconds), ".0")+" s")
	}
	if info := stat(path); info != nil && info.Mode().IsRegular() {
		parts = append(parts, FileSize(info.Size()))
	}
	return strings.Join(parts, ", ")
}

// FileSize is a size the way people say it.
func FileSize(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d bytes", n)
	case n < 1e6:
		return fmt.Sprintf("%.0f KB", float64(n)/1e3)
	case n < 1e9:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

func stat(path string) os.FileInfo {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return info
}

func nothingThere(inputPath string, options Options) error {
	name := filepath.Base(inputPath)
	if options.HasAt {
		return fmt.Errorf("there is no picture at %s in %s", Clock(options.AtSeconds), name)
	}
	return fmt.Errorf("there is no picture in %s", name)
}

func exportSingleFrameMedia(ctx context.Context, inputPath string, outputPath string, stderr io.Writer, options Options, format OutputFormat) error {
	options.Format = format
	options.Recipe = recipeOrDefault(options.Recipe)
	info, err := probe(ctx, inputPath, options)
	if err != nil {
		return err
	}
	layout, err := ResolveLayout(InputInfo{Width: info.Width, Height: info.Height, FPS: 1}, options)
	if err != nil {
		return err
	}
	raw, err := renderSingleRawFrame(ctx, inputPath, info, layout, options)
	if err != nil {
		return err
	}
	encodeFormat, err := encodeFormatForOutput(format)
	if err != nil {
		return err
	}
	out, err := newOutput(outputPath, options)
	if err != nil {
		return err
	}
	defer out.drop()
	encodeCmd, encodePipe, err := media.StartRawVideoEncoderContext(ctx, media.RawVideoEncodeOptions{
		Format:     encodeFormat,
		OutputPath: out.part,
		Width:      layout.OutputWidth,
		Height:     layout.OutputHeight,
		FPS:        1,
		Overwrite:  true,
	})
	if err != nil {
		return err
	}
	_, writeErr := encodePipe.Write(raw)
	closeErr := encodePipe.Close()
	if err := encodeCmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return out.cantWrite(media.Failed(encodeCmd, err))
	}
	if err := errors.Join(writeErr, closeErr); err != nil {
		return out.cantWrite(err)
	}
	if err := out.keep(); err != nil {
		return err
	}
	fmt.Fprintln(stderr, made(outputPath, layout, 0))
	return nil
}

func exportText(ctx context.Context, inputPath string, outputPath string, stderr io.Writer, options Options, format OutputFormat) error {
	options.Format = format
	options.Recipe = recipeOrDefault(options.Recipe)
	info, err := probe(ctx, inputPath, options)
	if err != nil {
		return err
	}
	layout, err := ResolveLayout(InputInfo{Width: info.Width, Height: info.Height, FPS: 1}, options)
	if err != nil {
		return err
	}
	charFrame, err := renderSingleCharacterFrame(ctx, inputPath, info, layout, options)
	if err != nil {
		return err
	}
	text, err := SerializeTextFrame(charFrame, format)
	if err != nil {
		return err
	}
	out, err := newOutput(outputPath, options)
	if err != nil {
		return err
	}
	defer out.drop()
	if err := os.WriteFile(out.part, []byte(text), 0o666); err != nil {
		return out.cantWrite(err)
	}
	if err := out.keep(); err != nil {
		return err
	}
	fmt.Fprintln(stderr, made(outputPath, layout, -1))
	return nil
}

func exportSingleTextFrameForTest(frame render.RGBFrame, outputPath string, options Options) error {
	layout, err := ResolveLayout(InputInfo{Width: frame.Width, Height: frame.Height, FPS: 1}, options)
	if err != nil {
		return err
	}
	charFrame := render.NewRenderer(options.Recipe).Render(frame, layout.Grid)
	text, err := SerializeTextFrame(charFrame, options.Format)
	if err != nil {
		return err
	}
	return os.WriteFile(outputPath, []byte(text), 0o644)
}

func renderSingleRawFrame(ctx context.Context, inputPath string, info media.Info, layout Layout, options Options) ([]byte, error) {
	charFrame, err := renderSingleCharacterFrame(ctx, inputPath, info, layout, options)
	if err != nil {
		return nil, err
	}
	if options.Recipe.Painter != "" {
		scr, err := newExportScreen(layout)
		if err != nil {
			return nil, err
		}
		return scr.Draw(nil, charFrame), nil
	}
	face, err := fonts.DefaultFace()
	if err != nil {
		return nil, fmt.Errorf("load export font: %w", err)
	}
	raw, err := NewRasterizer(face).Rasterize(charFrame, layout)
	if err != nil {
		return nil, fmt.Errorf("rasterize frame: %w", err)
	}
	return raw, nil
}

func renderSingleCharacterFrame(ctx context.Context, inputPath string, info media.Info, layout Layout, options Options) (render.CharacterFrame, error) {
	var painter render.Painter
	if options.Recipe.Painter != "" {
		var err error
		if painter, err = newPainter(options.Recipe, layout); err != nil {
			return render.CharacterFrame{}, err
		}
	}
	width, height := decodeSize(painter, layout.Grid)
	decodeCmd, decodePipe, err := media.StartExportDecoderWithOptions(ctx, media.ExportDecodeOptions{
		Path:      inputPath,
		Width:     width,
		Height:    height,
		Exact:     painter != nil,
		Clear:     info.Clear,
		Animation: info.Animation,
		Tiles:     info.Tiles,
		HasAt:     options.HasAt,
		AtSeconds: options.AtSeconds,
	})
	if err != nil {
		return render.CharacterFrame{}, err
	}
	defer func() {
		_ = cleanupProcess(decodeCmd, decodePipe)
	}()
	rgbFrame, err := media.ReadRawFrame(decodePipe, width, height)
	if ctx.Err() != nil {
		return render.CharacterFrame{}, ctx.Err()
	}
	if err != nil {
		return render.CharacterFrame{}, nothingThere(inputPath, options)
	}
	if painter != nil {
		return painter.Paint(rgbFrame, layout.Grid), nil
	}
	return render.NewRenderer(options.Recipe).Render(rgbFrame, layout.Grid), nil
}

func recipeOrDefault(recipe render.Recipe) render.Recipe {
	if recipe.Name == "" {
		return render.DefaultRecipe()
	}
	return recipe
}

// newPainter makes the painter for a recipe that has one, for a grid of cells drawn by us, so
// every shape can be used.
func newPainter(recipe render.Recipe, layout Layout) (render.Painter, error) {
	return paint.New(recipe.Painter, paint.Options{CellW: layout.CellWidth, CellH: layout.CellHeight})
}

func newExportScreen(layout Layout) (*screen.Screen, error) {
	f, err := opentype.Parse(fonts.LettersTTF())
	if err != nil {
		return nil, fmt.Errorf("load export font: %w", err)
	}
	scr, err := screen.New(layout.CellWidth, layout.CellHeight, f)
	if err != nil {
		return nil, err
	}
	scr.Background = [3]uint8{defaultBackground.R, defaultBackground.G, defaultBackground.B}
	return scr, nil
}

func encodeFormatForOutput(format OutputFormat) (media.EncodeFormat, error) {
	switch format.Extension {
	case ".mp4":
		return media.EncodeFormatMP4, nil
	case ".webm":
		return media.EncodeFormatWebM, nil
	case ".mov":
		return media.EncodeFormatMOV, nil
	case ".gif":
		return media.EncodeFormatGIF, nil
	case ".apng":
		return media.EncodeFormatAPNG, nil
	case ".png":
		return media.EncodeFormatPNG, nil
	case ".jpg", ".jpeg":
		return media.EncodeFormatJPEG, nil
	default:
		return "", fmt.Errorf("unsupported media export format %q", format.Extension)
	}
}

func progressDuration(sourceDuration float64, options Options) float64 {
	if options.HasAt && sourceDuration > 0 {
		remaining := sourceDuration - options.AtSeconds
		if remaining <= 0 {
			return 0
		}
		if options.HasDuration && options.DurationSeconds < remaining {
			return options.DurationSeconds
		}
		return remaining
	}
	if options.HasDuration && (sourceDuration <= 0 || options.DurationSeconds < sourceDuration) {
		return options.DurationSeconds
	}
	return sourceDuration
}

func exportMetricsClock(options Options) exportClock {
	if options.MetricsClock != nil {
		return exportClockFunc(options.MetricsClock)
	}
	return realExportClock{}
}

func printExportStats(w io.Writer, options Options, metrics *exportMetrics) {
	if !options.Stats || metrics == nil || w == nil {
		return
	}
	fmt.Fprintln(w, metrics.Line())
	if options.AllStats {
		fmt.Fprint(w, "\n"+metrics.Summary())
	}
}

func CheckOutputPath(outputPath string, options Options) error {
	if outputPath == "" {
		return fmt.Errorf("missing output path")
	}
	format, err := resolveOptionsFormat(outputPath, options)
	if err != nil {
		return err
	}
	if options.HasDuration && format.SingleFrame {
		return ErrNoDuration
	}
	switch info, err := os.Stat(outputPath); {
	case err == nil && info.IsDir():
		return fmt.Errorf("%s is a folder", outputPath)
	case err == nil && !options.Overwrite:
		return isThere(outputPath)
	case errors.Is(err, os.ErrNotExist):
		if dir := filepath.Dir(outputPath); stat(dir) == nil {
			return fmt.Errorf("there is no folder %s", dir)
		}
	case err != nil:
		return fmt.Errorf("can't write %s: %w", outputPath, err)
	}
	return nil
}

func resolveOptionsFormat(outputPath string, options Options) (OutputFormat, error) {
	if options.Format.Extension != "" {
		return options.Format, nil
	}
	return ResolveOutputFormat(outputPath)
}

func checkOutputPath(outputPath string, options Options) error {
	return CheckOutputPath(outputPath, options)
}

func cleanupProcess(cmd *exec.Cmd, pipe io.Closer) error {
	_ = pipe.Close()
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	return cmd.Wait()
}
