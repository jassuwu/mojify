package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"strings"
	"time"
)

// renderVideo draws the film and every painter side by side, into a video or, for .png, its last moment.
func renderVideo(o options, clip, out string) error {
	painters, names := o.disguise()
	st, err := newStage(o, clip, o.cols[0], painters)
	if err != nil {
		return err
	}
	n := len(st.acts)
	if !o.noSource {
		n++
	}
	across := 1
	if n > 1 {
		across = 2
	}
	down := (n + across - 1) / across
	head := 0 // room for a name over each picture
	if o.labels || o.blind {
		head = bar
	}
	tw, th := across*st.w+(across-1)*gap, down*(st.h+head)+(down-1)*gap
	tw, th = tw+tw%2, th+th%2
	c := newCanvas(tw, th)
	if head == 0 {
		clear(c.pix)
	}
	buf := c.pix
	for k := range n {
		if head == 0 {
			break
		}
		name, colour := "film", dim
		if i := k - (n - len(names)); i >= 0 {
			name, colour = fmt.Sprintf("%s   %d columns", names[i], o.cols[0]), bright
		}
		if err := c.write((k%across)*(st.w+gap), (k/across)*(st.h+head+gap)+4, st.w, name, colour); err != nil {
			return err
		}
	}
	still := strings.HasSuffix(out, ".png")
	var enc *encoder
	if !still {
		if enc, err = newEncoder(out, tw, th, st.fps); err != nil {
			return err
		}
	}
	err = st.play(o, clip, !o.noSource, func(_ int, some []moment) error {
		if still {
			some = some[len(some)-1:]
		}
		pics := make([][]uint8, len(some)*len(st.acts))
		spread(len(pics), func(k int) { pics[k] = st.picture(nil, k%len(st.acts), some[k/len(st.acts)]) })
		for t, m := range some {
			row := pics[t*len(st.acts) : (t+1)*len(st.acts)]
			if !o.noSource {
				row = append([][]uint8{m.film}, row...)
			}
			for k, p := range row {
				c.paste((k%across)*(st.w+gap), (k/across)*(st.h+head+gap)+head, p, st.w, st.h)
			}
			if enc != nil {
				if err := enc.write(buf); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if enc != nil {
		if e := enc.close(); err == nil {
			err = e
		}
	}
	if err != nil {
		return err
	}
	for _, a := range st.acts {
		if a.painter == nil || o.blind {
			continue
		}
		per := time.Duration(max(1, a.frames-1))
		fmt.Printf("%-18s %4d frames  %5.1f ms/frame (%.1f of processor)  %4.1f%% cells changed  %s\n", a.name, a.frames,
			millis(a.wall/per), millis(a.cpu/per), 100*float64(a.changed)/float64(max(1, a.cells)), a.remarks())
	}
	if still {
		if err := writePNG(out, buf, tw, th); err != nil {
			return err
		}
	}
	return keep(o, out, painters, names)
}

func millis(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func writePNG(path string, rgb []uint8, w, h int) error {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		copy(img.Pix[i*4:], rgb[i*3:i*3+3])
		img.Pix[i*4+3] = 255
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// encoder writes raw pictures to a video, sharp enough to judge from.
type encoder struct {
	cmd *exec.Cmd
	in  interface {
		Write([]byte) (int, error)
		Close() error
	}
}

func newEncoder(out string, w, h int, fps float64) (*encoder, error) {
	return startEncoder([]string{"-f", "rawvideo", "-pix_fmt", "rgb24", "-s", fmt.Sprintf("%dx%d", w, h), "-r", fmt.Sprint(fps), "-i", "-",
		"-vf", "scale=out_color_matrix=bt709:out_range=tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "iec61966-2-1",
		"-c:v", "libx264", "-threads", "4", "-crf", "12", "-preset", "veryfast", "-pix_fmt", "yuv444p", out})
}

func startEncoder(args []string) (*encoder, error) {
	cmd := exec.Command("ffmpeg", append([]string{"-v", "error", "-y"}, args...)...)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	return &encoder{cmd, in}, cmd.Start()
}

func (e *encoder) write(p []byte) error {
	_, err := e.in.Write(p)
	return err
}

func (e *encoder) close() error {
	_ = e.in.Close()
	return e.cmd.Wait()
}
