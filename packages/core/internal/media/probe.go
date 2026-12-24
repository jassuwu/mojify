package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type Info struct {
	// Width and Height are the picture as it is meant to be seen: upright, in square pixels.
	Width           int
	Height          int
	FPS             float64
	FrameCount      int
	DurationSeconds float64
	HasAudio        bool

	// Stream is the index of the picture among the file's streams.
	Stream int
	// Rate is how many frames a second to ask for. It differs from FPS, the average, where frames
	// come at uneven times.
	Rate Rate
	// HDR is the brightness curve of a high dynamic range film: "pq", "hlg" or "".
	HDR string
	// GuessHD: the file doesn't say how its colours were made, and its size says high definition.
	GuessHD bool
	// Still: a picture that doesn't move. Animation: a gif, apng or webp, made to go round and round.
	Still, Animation bool
	// Clear: some of it may be see-through.
	Clear bool
	// Tiles is how to put a photo together that is stored in pieces, as phones do it: the beginning of a
	// filter graph. Empty for everything else.
	Tiles string
}

// Rate is a frame rate, exact: film runs at 24000/1001.
type Rate struct{ Num, Den int }

func (r Rate) Float() float64 {
	if r.Den == 0 {
		return 0
	}
	return float64(r.Num) / float64(r.Den)
}

func (r Rate) String() string { return fmt.Sprintf("%d/%d", r.Num, r.Den) }

// ErrNoPicture is what Probe returns for a file that holds no film.
var ErrNoPicture = errors.New("missing video stream")

// maxRate is as fast as a terminal is worth feeding.
const maxRate = 60

// playRate settles on one steady rate. avg is frames divided by time; base is the smallest step the
// frame times fit on, which is the true rate of a steady film and an upper bound for an uneven one.
func playRate(avg, base Rate) Rate {
	a, b := avg.Float(), base.Float()
	pick := base
	switch {
	case a <= 0 && b <= 0:
		return Rate{25, 1}
	case b <= 0 || b > 4*maxRate && a > 0: // a base of 90000 only says that nobody knows
		pick = avg
		if b > 0 && a < 24 {
			return Rate{30, 1}
		}
	}
	if pick.Float() > maxRate+0.5 {
		// 120 and 240 halve cleanly, anything else is resampled.
		for pick.Float() > maxRate+0.5 && pick.Den < 1<<20 {
			pick.Den *= 2
		}
		if pick.Float() < 40 {
			return Rate{maxRate, 1}
		}
	}
	return pick
}

func Probe(path string) (Info, error) {
	return ProbeContext(context.Background(), path)
}

func ProbeContext(ctx context.Context, path string) (Info, error) {
	args := []string{"-show_streams", "-show_format"}
	if isPhotoFile(path) {
		return probePhoto(ctx, path, args)
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".webp", ".tif", ".tiff":
		// Which way up a photo goes is only said with the picture itself.
		args = append(args, "-show_frames", "-read_intervals", "%+#1")
	}
	output, err := ffprobe(ctx, path, args...)
	if err != nil {
		return Info{}, err
	}
	info, err := ParseProbeJSON(output)
	if err != nil || !info.Animation {
		return info, err
	}
	// These files say little about their length and nothing about their pace, so read their times.
	output, err = ffprobe(ctx, path, "-select_streams", strconv.Itoa(info.Stream), "-show_entries", "packet=pts_time,duration_time")
	if err != nil {
		return Info{}, err
	}
	var times struct {
		Packets []struct {
			At  string `json:"pts_time"`
			For string `json:"duration_time"`
		} `json:"packets"`
	}
	if err := json.Unmarshal(output, &times); err != nil {
		return Info{}, fmt.Errorf("parse ffprobe json: %w", err)
	}
	var starts, lengths []float64
	for _, p := range times.Packets {
		at, _ := parseOptionalFloat(p.At)
		length, _ := parseOptionalFloat(p.For)
		starts, lengths = append(starts, at), append(lengths, length)
	}
	info.pace(starts, lengths)
	return info, nil
}

func probePhoto(ctx context.Context, path string, args []string) (Info, error) {
	output, err := ffprobe(ctx, path, append(args, "-show_stream_groups")...)
	old := err != nil && strings.Contains(err.Error(), "show_stream_groups")
	if old { // it doesn't know what that is, but it may do without
		output, err = ffprobe(ctx, path, args...)
	}
	if err != nil {
		if old {
			err = ErrOldFFmpeg
		}
		return Info{}, err
	}
	var probe probeJSON
	if err := json.Unmarshal(output, &probe); err != nil {
		return Info{}, fmt.Errorf("parse ffprobe json: %w", err)
	}
	probe.turnTiles(path)
	return probe.info()
}

func ffprobe(ctx context.Context, path string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ffprobe", append(append([]string{"-v", "error", "-print_format", "json"}, args...), FilePath(path))...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		return nil, formatToolFailure("ffprobe", err, stderr.String())
	}
	return output, nil
}

// FilePath is a path as ffmpeg has to get it: "a: b.mp4" would be a protocol and "-a.mp4" an option.
func FilePath(path string) string {
	first, _, _ := strings.Cut(path, "/")
	if strings.HasPrefix(path, "-") || strings.Contains(first, ":") {
		if _, err := os.Stat(path); err == nil {
			return "./" + path
		}
	}
	return path
}

// maxPace is the steady rate for an animation whose pictures come at times with nothing in common. Its
// times are hundredths of a second, so this is never off by more than one of those.
const maxPace = 50

// pace works out an animation's length and a steady rate its pictures fall on, from when each of them
// begins and how long it stays.
func (i *Info) pace(starts, lengths []float64) {
	n := len(starts)
	i.FrameCount = n
	if n <= 1 {
		i.Still, i.Animation, i.DurationSeconds = true, false, 0
		return
	}
	stay := make([]float64, n)
	for k := range stay[:n-1] {
		stay[k] = max(0, starts[k+1]-starts[k])
	}
	if stay[n-1] = lengths[n-1]; stay[n-1] <= 0 {
		stay[n-1] = stay[n-2]
	}
	i.DurationSeconds = starts[n-1] - starts[0] + stay[n-1]
	if i.DurationSeconds <= 0 {
		return
	}
	i.FPS = float64(n) / i.DurationSeconds

	shortest, longest := slices.Min(stay), slices.Max(stay)
	rate := i.Rate
	if longest-shortest > 0.0015 || math.Abs(rate.Float()*i.DurationSeconds/float64(n)-1) > 0.01 {
		step := 0
		for _, s := range stay {
			step = gcd(step, int(math.Round(s*1000)))
		}
		rate = Rate{1000, max(1, step)}
	}
	if rate.Float() > maxPace && longest-shortest > 0.0015 || rate.Float() > maxRate+0.5 {
		rate = Rate{maxPace, 1}
	}
	// A picture that stays for seconds is shown again and again, so that keys and captions don't wait.
	for rate.Float() < 10 {
		rate.Num *= 2
	}
	i.Rate = rate
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func ParseProbeJSON(data []byte) (Info, error) {
	var probe probeJSON
	if err := json.Unmarshal(data, &probe); err != nil {
		return Info{}, fmt.Errorf("parse ffprobe json: %w", err)
	}
	return probe.info()
}

func (probe *probeJSON) info() (Info, error) {
	hasAudio := false
	for _, stream := range probe.Streams {
		if stream.CodecType == "audio" {
			hasAudio = true
			break
		}
	}

	tiles := ""
	isPhoto := photoBrand(probe.Format.Tags.Brand) && !hasAudio
	if isPhoto {
		stream, how, err := probe.photo()
		if err != nil {
			return Info{}, err
		}
		probe.Streams, tiles = []probeStreamJSON{stream}, how
	}

	for _, stream := range probe.Streams {
		if stream.CodecType != "video" || stream.Disposition.AttachedPic != 0 { // cover art isn't a film
			continue
		}
		if stream.Width <= 0 || stream.Height <= 0 {
			return Info{}, fmt.Errorf("invalid video dimensions %dx%d", stream.Width, stream.Height)
		}

		fps, err := parseRate(stream.AvgFrameRate)
		if err != nil {
			return Info{}, fmt.Errorf("parse avg_frame_rate: %w", err)
		}

		frameCount, err := parseOptionalInt(stream.NBFrames)
		if err != nil {
			return Info{}, fmt.Errorf("parse nb_frames: %w", err)
		}

		duration, err := parseOptionalFloat(probe.Format.Duration)
		if err != nil {
			return Info{}, fmt.Errorf("parse duration: %w", err)
		}

		if duration <= 0 {
			duration, _ = parseOptionalFloat(stream.Duration)
		}

		if len(probe.Frames) > 0 && len(stream.SideData) == 0 {
			stream.SideData = probe.Frames[0].SideData
		}
		avg, base := parseRatio(stream.AvgFrameRate, "/"), parseRatio(stream.RFrameRate, "/")
		width, height := stream.shown()
		still := probe.Format.Name == "image2" || strings.HasSuffix(probe.Format.Name, "_pipe") || isPhoto && frameCount <= 1
		if still {
			duration = 0
		}
		return Info{
			Still:     still,
			Animation: slices.Contains([]string{"gif", "apng", "webp_anim"}, stream.CodecName),
			Clear:     seeThrough(stream.PixelFormat),
			Tiles:     tiles,

			Stream:  stream.Index,
			Rate:    playRate(avg, base),
			HDR:     map[string]string{"smpte2084": "pq", "arib-std-b67": "hlg"}[stream.ColorTransfer],
			GuessHD: (stream.ColorSpace == "" || stream.ColorSpace == "unknown") && max(stream.Width, stream.Height) >= 1280,

			Width:           width,
			Height:          height,
			FPS:             fps,
			FrameCount:      frameCount,
			DurationSeconds: duration,
			HasAudio:        hasAudio,
		}, nil
	}

	return Info{}, ErrNoPicture
}

// seeThrough reports whether a pixel format has an alpha channel.
func seeThrough(format string) bool {
	if format == "pal8" {
		return true
	}
	for _, p := range []string{"rgba", "argb", "bgra", "abgr", "ya8", "ya16", "yuva", "gbrap"} {
		if strings.HasPrefix(format, p) {
			return true
		}
	}
	return false
}

func parseRate(rate string) (float64, error) {
	rate = strings.TrimSpace(rate)
	if rate == "" || rate == "N/A" {
		return 0, nil
	}

	parts := strings.Split(rate, "/")
	if len(parts) == 1 {
		return strconv.ParseFloat(parts[0], 64)
	}
	if len(parts) != 2 {
		return 0, fmt.Errorf("invalid rate %q", rate)
	}

	numerator, err := strconv.ParseFloat(parts[0], 64)
	if err != nil {
		return 0, err
	}
	denominator, err := strconv.ParseFloat(parts[1], 64)
	if err != nil {
		return 0, err
	}
	if denominator == 0 {
		return 0, fmt.Errorf("invalid zero denominator in %q", rate)
	}

	return numerator / denominator, nil
}

func parseOptionalInt(value string) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "N/A" {
		return 0, nil
	}
	return strconv.Atoi(value)
}

func parseOptionalFloat(value string) (float64, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "N/A" {
		return 0, nil
	}
	return strconv.ParseFloat(value, 64)
}

type probeJSON struct {
	Streams []probeStreamJSON `json:"streams"`
	Groups  []streamGroupJSON `json:"stream_groups"`
	Format  probeFormatJSON   `json:"format"`
	Frames  []struct {
		SideData []sideDataJSON `json:"side_data_list"`
	} `json:"frames"`
}

type sideDataJSON struct {
	Rotation float64 `json:"rotation"`
	Matrix   string  `json:"displaymatrix"`
}

type dispositionJSON struct {
	Default     int `json:"default"`
	Dependent   int `json:"dependent"` // no picture of its own
	AttachedPic int `json:"attached_pic"`
}

type probeStreamJSON struct {
	Index      int    `json:"index"`
	CodecType  string `json:"codec_type"`
	CodecName  string `json:"codec_name"`
	RFrameRate string `json:"r_frame_rate"`
	Duration   string `json:"duration"`
	PixelShape string `json:"sample_aspect_ratio"`

	PixelFormat   string `json:"pix_fmt"`
	ColorTransfer string `json:"color_transfer"`
	ColorSpace    string `json:"color_space"`
	Tags          struct {
		Rotate string `json:"rotate"`
	} `json:"tags"`
	Disposition dispositionJSON `json:"disposition"`
	SideData    []sideDataJSON  `json:"side_data_list"`

	Width        int    `json:"width"`
	Height       int    `json:"height"`
	AvgFrameRate string `json:"avg_frame_rate"`
	NBFrames     string `json:"nb_frames"`
}

type probeFormatJSON struct {
	Name     string `json:"format_name"`
	Duration string `json:"duration"`
	Tags     struct {
		Brand string `json:"major_brand"`
	} `json:"tags"`
}

// shown is the size of the picture after turning it upright and making its pixels square.
func (s probeStreamJSON) shown() (width, height int) {
	width, height = s.Width, s.Height
	if r := parseRatio(s.PixelShape, ":"); r.Num > 0 && r.Den > 0 && r.Num != r.Den {
		if shape := r.Float(); shape > 0.1 && shape < 10 {
			width = max(1, int(math.Round(float64(width)*shape)))
		}
	}
	turn, _ := strconv.ParseFloat(s.Tags.Rotate, 64) // before ffmpeg 5
	for _, d := range s.SideData {
		if d.Rotation != 0 {
			turn = d.Rotation
		}
	}
	if q := math.Mod(math.Abs(turn), 180); q > 45 && q < 135 {
		width, height = height, width
	}
	return width, height
}

// parseRatio reads "30000/1001" or "16:11". Anything else is zero.
func parseRatio(s, sep string) Rate {
	a, b, ok := strings.Cut(strings.TrimSpace(s), sep)
	if !ok {
		b = "1"
	}
	num, err1 := strconv.Atoi(a)
	den, err2 := strconv.Atoi(b)
	if err1 != nil || err2 != nil || num <= 0 || den <= 0 {
		return Rate{}
	}
	return Rate{num, den}
}
