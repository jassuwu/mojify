package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// outsider asks ffmpeg what it thinks of a screen: VMAF (0 to 100, trained on compressed television) and
// XPSNR (in decibels). Neither was made for mosaics. They are a second opinion.
type outsider struct {
	cmd          *exec.Cmd
	film, screen *os.File
	said         strings.Builder
}

func askOutside(w, h int, fps float64) (*outsider, error) {
	o := &outsider{}
	fr, fw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	sr, sw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	in := func(n int) []string {
		return []string{"-f", "rawvideo", "-pix_fmt", "rgb24", "-s", fmt.Sprintf("%dx%d", w, h), "-r", fmt.Sprint(fps), "-i", fmt.Sprintf("pipe:%d", n)}
	}
	args := append([]string{"-hide_banner", "-nostdin"}, append(in(4), in(3)...)...)
	args = append(args, "-lavfi", "[0:v]format=yuv420p,split[a][b];[1:v]format=yuv420p,split[c][d];[a][c]libvmaf=n_threads=2[v];[b][d]xpsnr[x]",
		"-map", "[v]", "-f", "null", "-", "-map", "[x]", "-f", "null", "-")
	o.cmd = exec.Command("ffmpeg", args...)
	o.cmd.ExtraFiles = []*os.File{fr, sr}
	o.cmd.Stderr = &o.said
	o.film, o.screen = fw, sw
	err = o.cmd.Start()
	fr.Close()
	sr.Close()
	return o, err
}

func (o *outsider) look(film, screen []uint8) error {
	// ffmpeg reads one and then the other, so writing them in turn could wait for ever.
	done := make(chan error, 1)
	go func() {
		_, err := o.film.Write(film)
		done <- err
	}()
	_, err := o.screen.Write(screen)
	if e := <-done; err == nil {
		err = e
	}
	if err != nil {
		return fmt.Errorf("%w: %s", err, o.said.String())
	}
	return nil
}

var (
	vmafSaid  = regexp.MustCompile(`VMAF score: ([0-9.]+)`)
	xpsnrSaid = regexp.MustCompile(`XPSNR\s+y: ([0-9.]+|inf)`)
)

func (o *outsider) verdict() (vmaf, xpsnr float64, err error) {
	o.film.Close()
	o.screen.Close()
	if err := o.cmd.Wait(); err != nil {
		return 0, 0, fmt.Errorf("ffmpeg: %w: %s", err, o.said.String())
	}
	find := func(re *regexp.Regexp) (float64, error) {
		m := re.FindStringSubmatch(o.said.String())
		if m == nil {
			return 0, fmt.Errorf("this ffmpeg has no libvmaf or xpsnr")
		}
		return strconv.ParseFloat(m[1], 64)
	}
	if vmaf, err = find(vmafSaid); err != nil {
		return
	}
	xpsnr, err = find(xpsnrSaid)
	return
}
