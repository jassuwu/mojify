package cli

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

// tmuxCellRoom is how many bytes a cell tmux holds for its terminal. One more and it throws all of them
// away, waits a tenth of a second and draws the screen again: a stutter, however fast everything is.
const tmuxCellRoom = 8

// watchTmux finds out what tmux itself won't say. tmux answers for the terminal as soon as it has
// read a frame, and when the real terminal can't keep up it throws output away and draws the screen
// again later. It does count what it threw away. Reports are the share that got through.
func watchTmux(done <-chan struct{}) <-chan float64 {
	reports := make(chan float64)
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var written, discarded float64
		first := true
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			w, d, err := tmuxOutput(ctx)
			if err != nil {
				return // an old tmux, or none
			}
			if kept, lost := w-written, d-discarded; !first && lost > 0 && kept >= 0 {
				select {
				case reports <- kept / (kept + lost):
				case <-done:
					return
				}
			}
			written, discarded, first = w, d, false
			select {
			case <-tick.C:
			case <-done:
				return
			}
		}
	}()
	return reports
}

func tmuxOutput(ctx context.Context) (written, discarded float64, err error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "tmux", "display-message", "-p", "#{client_written} #{client_discarded}").Output()
	if err != nil {
		return 0, 0, err
	}
	_, err = fmt.Sscan(string(out), &written, &discarded)
	return written, discarded, err
}
