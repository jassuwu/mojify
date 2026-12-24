package media

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"strconv"
	"sync"
	"time"
)

// Position is where the sound was at a moment, in seconds of the film.
type Position struct {
	Seconds float64
	At      time.Time
}

// Sound is a film's sound, playing. ffmpeg cuts it to start exactly where asked, ffplay plays it and
// says many times a second how far it has got. ffplay alone would start a film at the nearest key
// frame, which can be ten seconds away.
type Sound struct {
	decode, play *exec.Cmd
	from         float64
	positions    chan Position
	done         chan struct{}
	stderr       tail
	err          error
	stopOnce     sync.Once
	playOnce     sync.Once
	begin        chan struct{}
}

func soundDecodeArgs(path string, at float64) []string {
	args := []string{"-v", "error", "-nostdin"}
	if at > 0 {
		args = append(args, "-ss", strconv.FormatFloat(at, 'f', 6, 64))
	}
	return append(args, "-i", FilePath(path), "-map", "0:a:0", "-vn", "-sn", "-dn",
		// Silence where the sound starts late or has holes, so that time in the sound is time in the film.
		"-af", "aresample=async=1:first_pts=0",
		"-ac", "2", "-ar", "48000", "-c:a", "pcm_s16le", "-f", "wav", "-")
}

func soundPlayArgs() []string {
	return []string{"-nodisp", "-autoexit", "-loglevel", "error", "-stats", "-vn", "-sn", "-f", "wav", "-i", "pipe:0"}
}

// OpenSound gets the sound of a film ready at a point in time and waits there for Play. Both programs
// are running by then and only the sound itself is held back, so little is left to wait for.
//
// There is no pause. Stopping ffplay with a signal looks like one, but when it goes on it swallows as
// much sound as it slept through. To pause, Stop and open another where the film stands.
func OpenSound(ctx context.Context, path string, at float64) (*Sound, error) {
	s := &Sound{from: at, positions: make(chan Position, 16), done: make(chan struct{}), begin: make(chan struct{})}
	s.decode = exec.CommandContext(ctx, "ffmpeg", soundDecodeArgs(path, at)...)
	from, err := s.decode.StdoutPipe()
	if err != nil {
		return nil, err
	}
	s.play = exec.CommandContext(ctx, "ffplay", soundPlayArgs()...)
	to, err := s.play.StdinPipe()
	if err != nil {
		return nil, err
	}
	stats, err := s.play.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := s.play.Start(); err != nil {
		return nil, formatToolStartError("ffplay", err)
	}
	if err := s.decode.Start(); err != nil {
		_ = s.play.Process.Kill()
		_ = s.play.Wait()
		return nil, formatToolStartError("ffmpeg", err)
	}
	go func() {
		select {
		case <-s.begin:
			_, _ = io.Copy(to, from)
		case <-s.done:
		}
		_ = to.Close() // ffplay plays what it has and ends
		_ = s.decode.Process.Kill()
		_ = s.decode.Wait()
	}()
	go func() {
		defer close(s.done)
		defer close(s.positions)
		s.listen(stats)
		if err := s.play.Wait(); err != nil {
			s.err = formatToolFailure("ffplay", err, s.stderr.first())
		}
	}()
	return s, nil
}

// Play lets the sound begin. It takes a moment until it can be heard: that is when Positions begins to
// report.
func (s *Sound) Play() { s.playOnce.Do(func() { close(s.begin) }) }

// PID is the player's process.
func (s *Sound) PID() int { return s.play.Process.Pid }

// Positions reports where the sound is, about thirty times a second, from the moment it can be heard.
// It is closed when the sound ends. Reports nobody takes are dropped.
func (s *Sound) Positions() <-chan Position { return s.positions }

// Done is closed when the sound has ended, by itself or not. Err then says whether something went wrong.
func (s *Sound) Done() <-chan struct{} { return s.done }

func (s *Sound) Err() error {
	<-s.done
	return s.err
}

// Stop ends the sound at once.
func (s *Sound) Stop() {
	s.stopOnce.Do(func() {
		_ = s.play.Process.Kill()
		_ = s.decode.Process.Kill()
	})
}

// listen reads ffplay's status line, which it writes over and over with carriage returns between.
func (s *Sound) listen(r io.Reader) {
	buf := make([]byte, 4096)
	var line []byte
	for {
		n, err := r.Read(buf)
		now := time.Now()
		for _, b := range buf[:n] {
			if b != '\r' && b != '\n' {
				if len(line) < 1024 {
					line = append(line, b)
				}
				continue
			}
			if at, ok := parseStatus(line); ok {
				select {
				case s.positions <- Position{Seconds: s.from + at, At: now}:
				default:
				}
			} else if !bytes.Contains(line, []byte("aq=")) && len(bytes.TrimSpace(line)) > 0 {
				_, _ = s.stderr.Write(append(line, '\n'))
			}
			line = line[:0]
		}
		if err != nil {
			return
		}
	}
}

// parseStatus reads the audio clock from a line such as "   3.42 M-A:  0.000 fd=   0 aq=   20KB …".
// Before the first sound it says nan.
func parseStatus(line []byte) (float64, bool) {
	f := bytes.Fields(line)
	if len(f) < 2 || !bytes.HasPrefix(f[1], []byte("M-A:")) {
		return 0, false
	}
	v, err := strconv.ParseFloat(string(f[0]), 64)
	if err != nil || v != v {
		return 0, false
	}
	return v, true
}
