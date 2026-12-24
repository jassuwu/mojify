package media

import (
	"context"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

// Area is a part of the picture, in fractions of its width and height. The zero Area is all of it.
type Area struct{ X, Y, W, H float64 }

func (a Area) whole() bool { return a == Area{} || a.X == 0 && a.Y == 0 && a.W == 1 && a.H == 1 }

// PictureOptions describe one run of frames.
type PictureOptions struct {
	Path string
	Info Info
	At   float64 // seconds from the start
	Area Area
	// Width and Height are the size of each frame. The area is squeezed into exactly that.
	Width, Height int
	// Far adds the whole picture below the area in every frame, as wide and this many rows high.
	Far int
	// Behind is what shows through where the picture is clear.
	Behind [3]uint8
	// Hurry is for a machine that can't decode this film in time: 1 leaves out frames that no other
	// frame needs, 2 shows only key frames.
	Hurry int
}

// PictureArgs are ffmpeg's arguments for a run of raw frames at a steady rate. Frame n belongs at n
// divided by the rate, counted from At, whatever the times in the file were.
func PictureArgs(o PictureOptions) []string {
	args := []string{"-v", "error", "-nostdin"}
	switch {
	case o.Hurry == 1:
		args = append(args, "-skip_frame", "noref")
	case o.Hurry > 1:
		args = append(args, "-skip_frame", "nokey")
	}
	var filters []string
	if !o.Info.Still {
		filters = append(filters, "fps="+o.Info.Rate.String()+":start_time=0")
	}
	switch {
	case o.At <= 0 || o.Info.Still:
	case o.Info.Animation: // not all of these can be searched, and they are short
		filters = append(filters, "trim=start_frame="+strconv.Itoa(int(math.Round(o.At*o.Info.Rate.Float()))))
	default:
		args = append(args, "-ss", strconv.FormatFloat(o.At, 'f', 6, 64))
	}
	format := "rgb24"
	switch {
	case o.Info.HDR != "":
		format = "rgb48le" // eight bits aren't enough for a curve that goes up to 10000 nits
	case o.Info.Clear:
		format = "rgba"
		filters = append(filters, premultiply)
	}
	scale := func(seen float64, height int) string {
		flags := "area"
		if int(seen) < o.Width { // averaging only makes sense on the way down
			flags = "bicubic"
		}
		s := fmt.Sprintf("scale=%d:%d:flags=%s", o.Width, height, flags+exact)
		if o.Info.GuessHD {
			s += ":in_color_matrix=bt709"
		}
		return s
	}
	width := float64(o.Info.Width)
	near := scale(width, o.Height)
	if !o.Area.whole() {
		near = fmt.Sprintf("crop=w=iw*%.6f:h=ih*%.6f:x=iw*%.6f:y=ih*%.6f:exact=1,", o.Area.W, o.Area.H, o.Area.X, o.Area.Y) + scale(width*o.Area.W, o.Height)
	}
	if o.Far > 0 {
		near = fmt.Sprintf("split[a][b];[a]%s,format=%s[near];[b]%s,format=%s[far];[near][far]vstack", near, format, scale(width, o.Far), format)
	}
	if o.Info.Tiles != "" {
		args = append(args, "-noautorotate")
	}
	args = append(args, "-i", FilePath(o.Path))
	filters = append(filters, near)
	if o.Info.Tiles != "" {
		args = append(args, "-an", "-sn", "-dn", "-filter_complex", strings.Join(append([]string{o.Info.Tiles}, filters...), ","))
	} else {
		args = append(args, "-map", "0:"+strconv.Itoa(o.Info.Stream), "-an", "-sn", "-dn", "-vf", strings.Join(filters, ","))
	}
	if o.Info.Still {
		args = append(args, "-frames:v", "1")
	}
	return append(args, "-f", "rawvideo", "-pix_fmt", format, "-")
}

// premultiply darkens what is clear, so that a colour nobody is meant to see doesn't bleed into its
// neighbours when the picture is made smaller. With nothing behind it that is also the picture on black.
const premultiply = "format=gbrap,premultiply=inplace=1"

// lay puts a premultiplied RGBA picture on a colour.
func lay(rgb, rgba []byte, behind [3]uint8) {
	for i, j := 0, 0; j+3 < len(rgba); i, j = i+3, j+4 {
		through := 255 - int(rgba[j+3])
		for c := 0; c < 3; c++ {
			rgb[i+c] = uint8(min(255, int(rgba[j+c])+(int(behind[c])*through+127)/255))
		}
	}
}

// Picture is a running decoder.
type Picture struct {
	cmd    *exec.Cmd
	out    io.ReadCloser
	stderr tail
	size   int
	tone   *toneMap
	raw    []byte // a frame as ffmpeg gives it, when that isn't plain RGB
	behind [3]uint8
	once   sync.Once
	failed error
}

// OpenPicture starts decoding.
func OpenPicture(ctx context.Context, o PictureOptions) (*Picture, error) {
	size, err := frameByteSize(o.Width, o.Height+o.Far)
	if err != nil {
		return nil, err
	}
	p := &Picture{size: size}
	switch {
	case o.Info.HDR != "":
		p.tone = newToneMap(o.Info.HDR)
		p.raw = make([]byte, size*2)
	case o.Info.Clear:
		p.raw, p.behind = make([]byte, size/3*4), o.Behind
	}
	p.cmd = exec.CommandContext(ctx, "ffmpeg", PictureArgs(o)...)
	p.cmd.Stderr = &p.stderr
	if p.out, err = p.cmd.StdoutPipe(); err != nil {
		return nil, err
	}
	if err := p.cmd.Start(); err != nil {
		return nil, formatToolStartError("ffmpeg", err)
	}
	return p, nil
}

// Read returns the next frame, in buf if it is big enough. io.EOF is the end of the film; any other
// error says in ffmpeg's words why it stopped.
func (p *Picture) Read(buf []byte) ([]byte, error) {
	if cap(buf) < p.size {
		buf = make([]byte, p.size)
	}
	buf = buf[:p.size]
	into := buf
	if p.raw != nil {
		into = p.raw
	}
	if _, err := io.ReadFull(p.out, into); err != nil {
		if err := p.wait(); err != nil {
			return nil, err
		}
		return nil, io.EOF
	}
	switch {
	case p.tone != nil:
		p.tone.apply(buf, p.raw)
	case p.raw != nil:
		lay(buf, p.raw, p.behind)
	}
	return buf, nil
}

func (p *Picture) wait() error {
	p.once.Do(func() {
		if err := p.cmd.Wait(); err != nil {
			p.failed = formatToolFailure("ffmpeg", err, p.stderr.String())
		}
	})
	return p.failed
}

// Complaint is the last thing ffmpeg said, if it said anything. It carries on after most errors.
func (p *Picture) Complaint() string { return p.stderr.String() }

// Close ends the decoder.
func (p *Picture) Close() {
	_ = p.cmd.Process.Kill()
	_ = p.wait()
}

// tail keeps the last thing a program said.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4096 {
		t.buf = append(t.buf[:0], t.buf[len(t.buf)-2048:]...)
	}
	return len(p), nil
}

// String is the last line. first is the first one: ffplay goes on to guess at reasons.
func (t *tail) String() string { l := t.lines(); return strings.TrimSpace(l[len(l)-1]) }
func (t *tail) first() string  { return strings.TrimSpace(t.lines()[0]) }

func (t *tail) lines() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.Split(strings.TrimSpace(address.ReplaceAllString(string(t.buf), "")), "\n")
}
