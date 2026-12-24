package media

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"

	"github.com/jass/mojify/packages/core/internal/render"
)

func ExportDecodeArgs(path string, width int, height int, fps float64) []string {
	return ExportDecodeArgsWithOptions(ExportDecodeOptions{Path: path, Width: width, Height: height, FPS: fps})
}

type ExportDecodeOptions struct {
	Path   string
	Width  int
	Height int
	// Exact squeezes the whole picture into Width by Height, whatever its shape, averaging as it
	// shrinks. Painters sample cells, and cells aren't square.
	Exact bool
	// Clear: the picture has parts that are see-through. They come out black.
	Clear bool
	// Tiles puts a photo together that is stored in pieces, see Info.
	Tiles string
	// Animation: a gif or its like, where not every kind can be searched.
	Animation       bool
	FPS             float64
	HasAt           bool
	AtSeconds       float64
	HasDuration     bool
	DurationSeconds float64
}

// exact keeps ffmpeg's scaler from its shortcuts, which make every picture 2 or 3 levels of 255 too dark.
const exact = "+accurate_rnd+full_chroma_int"

func ExportDecodeArgsWithOptions(options ExportDecodeOptions) []string {
	widthText := strconv.Itoa(options.Width)
	heightText := strconv.Itoa(options.Height)
	filter := "scale=" + widthText + ":" + heightText + ":force_original_aspect_ratio=decrease,pad=" + widthText + ":" + heightText + ":(ow-iw)/2:(oh-ih)/2"
	if options.Exact {
		filter = "scale=" + widthText + ":" + heightText + ":flags=area" + exact
	}
	if options.Clear {
		filter = premultiply + "," + filter
	}
	if options.FPS > 0 {
		filter += ",fps=" + formatFPS(options.FPS)
	}
	skip := options.HasAt && options.Animation
	if skip {
		filter += ",trim=start=" + formatFPS(options.AtSeconds) + ",setpts=PTS-STARTPTS"
	}

	args := []string{"-v", "error"}
	if options.HasAt && !skip {
		args = append(args, "-ss", formatFPS(options.AtSeconds))
	}
	how := "-vf"
	if options.Tiles != "" {
		args = append(args, "-noautorotate")
		how, filter = "-filter_complex", options.Tiles+","+filter
	}
	args = append(args, "-i", FilePath(options.Path))
	if options.HasDuration {
		args = append(args, "-t", formatFPS(options.DurationSeconds))
	}
	args = append(args,
		how, filter,
		"-f", "rawvideo",
		"-pix_fmt", "rgb24",
		"-",
	)
	return args
}

func StartExportDecoderContext(ctx context.Context, path string, width int, height int, fps float64) (*exec.Cmd, io.ReadCloser, error) {
	return StartExportDecoderWithOptions(ctx, ExportDecodeOptions{Path: path, Width: width, Height: height, FPS: fps})
}

func StartExportDecoderWithOptions(ctx context.Context, options ExportDecodeOptions) (*exec.Cmd, io.ReadCloser, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", ExportDecodeArgsWithOptions(options)...)
	cmd.Stderr = &tail{}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, formatToolStartError("ffmpeg", err)
	}
	return cmd, stdout, nil
}

func ReadRawFrame(r io.Reader, width int, height int) (render.RGBFrame, error) {
	size, err := frameByteSize(width, height)
	if err != nil {
		return render.RGBFrame{}, err
	}
	buf := make([]byte, size)
	_, err = io.ReadFull(r, buf)
	if err != nil {
		return render.RGBFrame{}, err
	}
	return render.NewRGBFrame(width, height, buf), nil
}

func frameByteSize(width int, height int) (int, error) {
	if width <= 0 || height <= 0 {
		return 0, fmt.Errorf("invalid frame dimensions %dx%d", width, height)
	}
	if width > int(^uint(0)>>1)/height/3 {
		return 0, fmt.Errorf("frame dimensions overflow %dx%d", width, height)
	}
	return width * height * 3, nil
}

func formatFPS(fps float64) string {
	return strconv.FormatFloat(fps, 'f', -1, 64)
}
