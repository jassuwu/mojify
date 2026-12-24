//go:build darwin || linux

// Command playlab plays a film in a pseudo-terminal of a chosen size and speed and measures what
// arrives there: bytes, pace, and how far the picture is from the sound.
//
//	playlab [flags] film.mp4
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jass/mojify/packages/core/internal/screen"
	"github.com/jass/mojify/packages/core/internal/terminal/ptytest"
	"github.com/jass/mojify/packages/core/internal/vt"
)

func main() {
	program := flag.String("mojify", "mojify", "the program to run")
	cols := flag.Int("cols", 200, "")
	rows := flag.Int("rows", 56, "")
	speed := flag.Int("speed", 0, "bytes a second the terminal reads, 0 for no limit")
	seconds := flag.Float64("t", 10, "press q after so many seconds")
	keys := flag.String("keys", "", "what to press when, such as '2: ;4: ;6:\\x1b[C'; also 'size 90 30' and 'speed -1'")
	env := flag.String("env", "", "more environment, separated by commas")
	args := flag.String("args", "--stats=all", "more arguments for mojify play")
	run := flag.String("run", "", "a shell command to run instead, for example one that starts tmux")
	persona := flag.String("persona", "ghostty", "which terminal to be")
	shot := flag.String("shot", "", "write what the screen shows before the q to this file, a png")
	flag.Parse()
	if flag.NArg() != 1 && *run == "" {
		flag.Usage()
		os.Exit(2)
	}

	t, err := ptytest.New(*cols, *rows, *persona)
	check(err)
	type arrival struct {
		at time.Time
		n  int
	}
	var frames []arrival
	var held []byte
	size := 0
	var back time.Time
	end := []byte("\x1b[?2026l")
	t.OnRead = func(p []byte, at time.Time) {
		size += len(p)
		held = append(held, p...)
		if bytes.Contains(held, []byte("\x1b[?1049l")) {
			back = at
		}
		for {
			i := bytes.Index(held, end)
			if i < 0 {
				break
			}
			rest := len(held) - i - len(end)
			frames = append(frames, arrival{at, size - rest})
			size = rest
			held = held[i+len(end):]
		}
		if len(held) > 16 {
			held = append(held[:0], held[len(held)-16:]...)
		}
	}
	t.Speed(*speed)
	go t.Serve()

	arguments := append([]string{"play"}, strings.Fields(*args)...)
	cmd := exec.Command(*program, append(arguments, flag.Arg(0))...)
	if *run != "" {
		cmd = exec.Command("/bin/sh", "-c", *run)
	}
	cmd.Env = append(append(os.Environ(), t.Env()...), strings.Split(*env, ",")...)
	start := time.Now()
	check(t.Start(cmd))
	for _, k := range strings.Split(*keys, ";") {
		at, press, ok := strings.Cut(k, ":")
		if !ok {
			continue
		}
		s, err := strconv.ParseFloat(at, 64)
		check(err)
		press, err = strconv.Unquote(`"` + press + `"`)
		check(err)
		time.AfterFunc(time.Duration(s*float64(time.Second)), func() {
			if size, ok := strings.CutPrefix(press, "size "); ok {
				var c, r int
				_, _ = fmt.Sscan(size, &c, &r)
				check(t.Resize(c, r))
				return
			}
			if speed, ok := strings.CutPrefix(press, "speed "); ok {
				n, _ := strconv.Atoi(speed)
				t.Speed(n)
				return
			}
			t.Type(press)
		})
	}
	var asked time.Time
	quit := time.AfterFunc(time.Duration(*seconds*float64(time.Second)), func() {
		if *shot != "" {
			t.Look(func(v *vt.Terminal) { check(picture(*shot, v)) })
		}
		asked = time.Now()
		t.Type("q")
	})
	err = cmd.Wait()
	quit.Stop()
	took := time.Since(start)
	time.Sleep(100 * time.Millisecond)

	load, _ := exec.Command("uptime").Output()
	fmt.Printf("%s at %dx%d, %s, load %s\n", filepath.Base(flag.Arg(0)+*run), *cols, *rows, rate(*speed), lastFields(string(load), 3))
	if err != nil {
		fmt.Println("exit:", err)
	}
	if !asked.IsZero() {
		fmt.Printf("screen given back after %.0f ms, gone after %.0f\n", back.Sub(asked).Seconds()*1000, took.Seconds()*1000-asked.Sub(start).Seconds()*1000)
	}
	usage := cmd.ProcessState.SysUsage().(*syscall.Rusage)
	fmt.Printf("cpu: %.0f%% of a core in mojify and all it started\n",
		100*(cmd.ProcessState.UserTime()+cmd.ProcessState.SystemTime()).Seconds()/took.Seconds())
	fmt.Printf("memory: %.0f MB\n", float64(usage.Maxrss)/(1<<20))
	if n := len(frames); n > 2 {
		var gaps []float64
		total := 0
		for i := 1; i < n; i++ {
			gaps = append(gaps, frames[i].at.Sub(frames[i-1].at).Seconds()*1000)
			total += frames[i].n
		}
		span := frames[n-1].at.Sub(frames[0].at).Seconds()
		sort.Float64s(gaps)
		fmt.Printf("first frame after %.0f ms\n", frames[0].at.Sub(start).Seconds()*1000)
		fmt.Printf("%d frames, %.1f a second, %.0f bytes each, %.2f MB/s\n", n, float64(n-1)/span, float64(total)/float64(n-1), float64(total)/1e6/span)
		fmt.Printf("between frames: half within %.1f ms, 95%% within %.1f, longest %.1f\n", gaps[len(gaps)/2], gaps[len(gaps)*95/100], gaps[len(gaps)-1])
	}
	t.Look(func(v *vt.Terminal) {
		if err := v.Check(); err != nil {
			fmt.Println("terminal:", err)
		}
		fmt.Print(strings.TrimSpace(string(text(v))), "\n")
	})
	t.Close()
}

func picture(path string, v *vt.Terminal) error {
	const cellW, cellH = 8, 16
	regular, bold, more := screen.SystemFonts()
	s, err := screen.New(cellW, cellH, regular)
	if err != nil {
		return err
	}
	if err := s.SetFonts(regular, bold, more...); err != nil {
		return err
	}
	frame := v.Frame()
	w, h := s.Size(frame)
	pixels := s.Draw(nil, frame)
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		copy(img.Pix[i*4:], pixels[i*3:i*3+3])
		img.Pix[i*4+3] = 255
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func text(v *vt.Terminal) []byte {
	f := v.Frame()
	var b strings.Builder
	for y := 0; y < f.Height; y++ {
		var line strings.Builder
		for _, c := range f.Cells[y*f.Width : (y+1)*f.Width] {
			if !c.Cont {
				line.WriteRune(max(' ', c.Ch))
			}
		}
		b.WriteString(strings.TrimRight(line.String(), " ") + "\n")
	}
	return []byte(b.String())
}

func rate(n int) string {
	if n == 0 {
		return "terminal as fast as it goes"
	}
	return fmt.Sprintf("terminal reads %d KB/s", n/1000)
}

func lastFields(s string, n int) string {
	f := strings.Fields(s)
	return strings.Join(f[max(0, len(f)-n):], " ")
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
