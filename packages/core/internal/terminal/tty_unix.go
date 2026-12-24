//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package terminal

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	xterm "golang.org/x/term"
)

const (
	// escapeWait is how long an escape waits for the rest of a sequence before it counts as the key.
	// Long, because over ssh an arrow key can arrive in two pieces, and quitting on that would be rude.
	escapeWait = 150 * time.Millisecond
	// writeChunk bounds how much one system call can be stuck on.
	writeChunk = 16 << 10
)

// TTY is the terminal while a film plays: it puts it in raw mode on the alternate screen, reads keys,
// and puts everything back however the film ends.
type TTY struct {
	in, out *os.File
	owned   *os.File // in, when it had to be opened here
	fd      int      // where writes go
	closeFD bool

	events chan Event

	state   *xterm.State
	guard   *guard
	stop    chan struct{}
	reading sync.WaitGroup
	wake    [2]int // a pipe that interrupts a wait

	writing  sync.Mutex
	aborted  atomic.Bool
	cut      bool // a write was aborted half way
	asked    atomic.Int64
	answered atomic.Int64
}

// OpenTTY prepares the terminal on out. Keys come from in, or from the terminal itself when in is
// something else, as in a shell loop that reads a list of films.
func OpenTTY(in, out *os.File) (*TTY, error) {
	if out == nil || !xterm.IsTerminal(int(out.Fd())) {
		return nil, errors.New("not a terminal")
	}
	t := &TTY{in: in, out: out, events: make(chan Event, 64)}
	if in == nil || !xterm.IsTerminal(int(in.Fd())) {
		f, err := os.OpenFile("/dev/tty", os.O_RDWR|unix.O_NOCTTY, 0)
		if err != nil {
			return nil, fmt.Errorf("there is no keyboard to listen to: %w", err)
		}
		t.in, t.owned = f, f
	}
	if int(t.in.Fd()) >= unix.FD_SETSIZE {
		return nil, errors.New("too many open files")
	}
	t.fd, t.closeFD = writeEnd(out)
	return t, nil
}

// Close lets go of everything. Call Stop first.
func (t *TTY) Close() {
	if t.closeFD {
		_ = unix.Close(t.fd)
	}
	if t.owned != nil {
		_ = t.owned.Close()
	}
}

// Events delivers keys and answers from Start to Stop, and again after the next Start.
func (t *TTY) Events() <-chan Event { return t.events }

// Size is the window in cells.
func (t *TTY) Size() (cols, rows int) {
	cols, rows, err := xterm.GetSize(int(t.out.Fd()))
	if err != nil || cols <= 0 || rows <= 0 {
		return 80, 24
	}
	return cols, rows
}

// Start takes over the screen. early is input that was read before, by the probe.
func (t *TTY) Start(early []byte) error {
	saved, _ := sttyWords(int(t.in.Fd()))
	state, err := xterm.MakeRaw(int(t.in.Fd()))
	if err != nil {
		return fmt.Errorf("can't take over the terminal: %w", err)
	}
	t.state = state
	if err := unix.Pipe(t.wake[:]); err != nil {
		_ = xterm.Restore(int(t.in.Fd()), state)
		return err
	}
	for _, fd := range t.wake {
		unix.CloseOnExec(fd)
	}
	t.aborted.Store(false)
	t.cut = false
	t.asked.Store(0)
	t.answered.Store(0)
	t.guard = startGuard(t.in, t.out, saved)
	t.stop = make(chan struct{})
	t.reading.Add(1)
	go t.read(early, t.stop)
	if _, err := t.Write([]byte(enterFilm)); err != nil {
		t.Stop()
		return err
	}
	return nil
}

// Watch names a process to be ended if mojify is killed outright. 0 forgets it.
func (t *TTY) Watch(pid int) { t.guard.watch(pid) }

// Stop gives the terminal back as it was. It never waits for a terminal that has stopped reading: what
// was still under way is thrown away.
func (t *TTY) Stop() {
	if t.state == nil {
		return
	}
	t.Abort()
	locked := t.writing.TryLock()
	for end := time.Now().Add(time.Second); !locked && time.Now().Before(end); locked = t.writing.TryLock() {
		_ = flush(t.fd, true) // a write that is stuck in the kernel moves on when the queue is emptied
		time.Sleep(time.Millisecond)
	}
	if !locked || t.cut {
		_ = flush(t.fd, true)
	}
	t.aborted.Store(false)
	_ = t.write([]byte(leaveFilm), time.Now().Add(300*time.Millisecond))
	t.aborted.Store(true)
	if locked {
		t.writing.Unlock()
	}

	// Answers still on their way would be typed into the shell. The screen is already back, so nobody
	// sees this wait.
	patience := 250 * time.Millisecond
	if t.cut {
		patience = 60 * time.Millisecond // some of the questions were thrown away
	}
	for end := time.Now().Add(patience); time.Now().Before(end) && t.answered.Load() < t.asked.Load(); {
		time.Sleep(2 * time.Millisecond)
	}
	close(t.stop)
	t.interrupt()
	t.reading.Wait()
	_ = flush(int(t.in.Fd()), false)
	_ = xterm.Restore(int(t.in.Fd()), t.state)
	t.guard.dismiss()
	_ = unix.Close(t.wake[0])
	_ = unix.Close(t.wake[1])
	t.state = nil
}

// Suspend gives the terminal back and stops the process, as ctrl-z does. It returns when the user
// brings it back to the front, with the screen taken over again and empty.
func (t *TTY) Suspend() error {
	t.Stop()
	stopSelf()
	return t.Start(nil)
}

// Abort makes a Write in progress, and all later ones, return ErrAborted.
func (t *TTY) Abort() {
	t.aborted.Store(true)
	if t.state != nil {
		t.interrupt()
	}
}

func (t *TTY) interrupt() { _, _ = unix.Write(t.wake[1], []byte{0}) }

// Write sends p and returns when the terminal's side of the line has taken all of it.
func (t *TTY) Write(p []byte) (int, error) {
	t.writing.Lock()
	defer t.writing.Unlock()
	if bytes.HasSuffix(p, []byte(AreYouThere)) {
		t.asked.Add(1)
	}
	if err := t.write(p, time.Time{}); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (t *TTY) write(p []byte, deadline time.Time) error {
	for total := len(p); len(p) > 0; {
		if t.aborted.Load() {
			t.cut = t.cut || len(p) < total
			return ErrAborted
		}
		n, err := unix.Write(t.fd, p[:min(len(p), writeChunk)])
		if n > 0 {
			p = p[n:]
			continue
		}
		switch {
		case errors.Is(err, unix.EINTR):
		case errors.Is(err, unix.EAGAIN):
			if !deadline.IsZero() && time.Now().After(deadline) {
				return ErrAborted
			}
			if err := t.wait(t.fd, true, 100*time.Millisecond); err != nil && !errors.Is(err, errQuiet) {
				return err
			}
		case err != nil:
			return err
		default:
			return errors.New("the terminal has stopped taking anything")
		}
	}
	return nil
}

var errQuiet = errors.New("nothing happened")

// wait sleeps until fd is ready or somebody calls interrupt. select, because poll and kqueue don't work
// on every tty on macOS.
func (t *TTY) wait(fd int, write bool, limit time.Duration) error {
	var r, w unix.FdSet
	if write {
		w.Set(fd)
	} else {
		r.Set(fd)
	}
	r.Set(t.wake[0])
	var tv *unix.Timeval
	if limit > 0 {
		v := unix.NsecToTimeval(limit.Nanoseconds())
		tv = &v
	}
	n, err := unix.Select(max(fd, t.wake[0])+1, &r, &w, nil, tv)
	if err != nil && !errors.Is(err, unix.EINTR) {
		return err
	}
	if n <= 0 || !write && !r.IsSet(fd) {
		return errQuiet
	}
	return nil
}

func (t *TTY) read(early []byte, stop chan struct{}) {
	defer t.reading.Done()
	in := NewInput(func(e Event) {
		if e.Key == Answer {
			t.answered.Add(1)
		}
		select {
		case t.events <- e:
		case <-stop:
		}
	})
	in.Feed(early, time.Now())
	fd := int(t.in.Fd())
	buf := make([]byte, 1024)
	for {
		limit := time.Duration(0)
		if in.Waiting() {
			limit = escapeWait
		}
		err := t.wait(fd, false, limit)
		select {
		case <-stop:
			return
		default:
		}
		if errors.Is(err, errQuiet) {
			if in.Waiting() && limit > 0 {
				in.Idle()
			} else if t.aborted.Load() {
				time.Sleep(time.Millisecond) // the wake-up stays readable; don't spin until Stop
			}
			continue
		}
		if err != nil {
			return
		}
		if cooked(fd) {
			// Somebody stopped us from outside and the shell changed the mode back. A read would now
			// wait for a whole line, and nobody could wake it.
			time.Sleep(5 * time.Millisecond)
			continue
		}
		n, err := unix.Read(fd, buf)
		if n > 0 {
			in.Feed(buf[:n], time.Now())
			continue
		}
		if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) {
			continue
		}
		// The terminal is gone. That is a wish to quit if there ever was one.
		in.emit(Event{Rune: 3, At: time.Now()})
		return
	}
}

// stopSelf stops the whole job the way the shell expects, and returns when it runs again. It only works
// as long as nobody has called signal.Notify for SIGTSTP: Go keeps its handler after that, even after
// a Reset. SIGSTOP would always work, but without a shell to say "fg" nothing would ever wake us.
func stopSelf() {
	_ = unix.Kill(0, unix.SIGTSTP)
	time.Sleep(20 * time.Millisecond) // the signal arrives when it arrives
}

// guard is a small shell that outlives mojify. When mojify dies without a word, killed or crashed in
// some goroutine nobody could catch, it puts the terminal back and silences the sound.
//
// A crash has to wait for that. zsh takes the terminal the way it finds it when a program ends, so after
// that it is too late. Go writes what went wrong to the guard, and the line between them holds so little
// that it can't get to the end before the guard has done its work and reads on.
type guard struct {
	mu   sync.Mutex
	line *os.File
	cmd  *exec.Cmd
}

const guardScript = `trap '' HUP INT TERM TSTP TTOU TTIN
p= crash=
while read -r w v; do
	case $w in
	bye) exit 0 ;;
	pid) p=$v ;;
	?*) crash="$w $v"; break ;;
	esac
done
[ -n "$p" ] && [ "$p" != 0 ] && kill -9 "$p"
printf '%b' "$1"
stty "$2" <&3 2>/dev/null || stty sane <&3
[ -z "$crash" ] || { printf '%s\n' "$crash"; cat >/dev/null; }
`

// startGuard needs the terminal's mode as `stty` wrote it down before raw mode.
func startGuard(in, out *os.File, saved string) *guard {
	r, w, err := narrowLine()
	if err != nil {
		return nil
	}
	defer r.Close()
	cmd := exec.Command("/bin/sh", "-c", guardScript, "mojify-guard", `\033[?2026l\033[0m\033[?7h\033[?25h\033[?1049l`, saved)
	cmd.Stdin, cmd.Stdout, cmd.ExtraFiles = r, out, []*os.File{in}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // out of reach of ctrl-c and kill -group
	if cmd.Start() != nil {
		w.Close()
		return nil
	}
	_ = debug.SetCrashOutput(w, debug.CrashOptions{})
	return &guard{line: w, cmd: cmd}
}

// narrowLine is a pipe that takes a few hundred bytes, or a few writes, and then waits for its reader.
func narrowLine() (r, w *os.File, err error) {
	syscall.ForkLock.RLock()
	ends, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err == nil {
		unix.CloseOnExec(ends[0])
		unix.CloseOnExec(ends[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, nil, err
	}
	_ = unix.SetsockoptInt(ends[0], unix.SOL_SOCKET, unix.SO_RCVBUF, 256)
	_ = unix.SetsockoptInt(ends[1], unix.SOL_SOCKET, unix.SO_SNDBUF, 256)
	return os.NewFile(uintptr(ends[0]), "guard"), os.NewFile(uintptr(ends[1]), "guard"), nil
}

func (g *guard) tell(s string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	_, _ = g.line.WriteString(s)
}

func (g *guard) watch(pid int) { g.tell(fmt.Sprintf("pid %d\n", pid)) }

func (g *guard) dismiss() {
	if g == nil {
		return
	}
	_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
	g.tell("bye\n")
	g.line.Close()
	_ = g.cmd.Wait()
}
