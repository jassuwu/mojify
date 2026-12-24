package exporter

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jass/mojify/packages/core/internal/media"
)

// output is a file on its way. It grows under another name and only takes the one it is for when all of
// it is there, so whatever has that name now is safe from ctrl-c, a full disk and a broken film.
type output struct {
	path string // as asked for, for people
	to   string // the file itself, where path is a link
	part string // what to write to
	old  os.FileInfo
	// replace: what is there may go.
	replace bool
	settled bool // nothing is left to clear away
}

// partMark is in the name of every unfinished file, followed by the process that makes it.
const partMark = ".mojify-"

// newOutput begins a file. keep ends it well; drop, which does nothing after that, clears it away.
func newOutput(path string, options Options) (*output, error) {
	o := &output{path: path, to: behindLinks(path), replace: options.Overwrite}
	o.old = stat(o.to)
	if o.old != nil && !o.old.Mode().IsRegular() { // a pipe, say. there is nothing to lose in it
		o.part = o.to
		return o, nil
	}
	if o.old != nil {
		f, err := os.OpenFile(o.to, os.O_WRONLY, 0)
		if err != nil {
			return nil, o.cantWrite(err)
		}
		f.Close()
	}
	dir, name := filepath.Split(o.to)
	removeDeadParts(dir, name)
	err := o.begin(dir, name)
	if o.old != nil && errors.Is(err, os.ErrPermission) { // the file may be written, its folder not
		err = o.begin(os.TempDir(), name)
	}
	if err != nil {
		return nil, o.cantWrite(err)
	}
	return o, nil
}

// begin makes an empty file with a name nobody else has.
func (o *output) begin(dir, name string) error {
	for n := 1; ; n++ {
		part := filepath.Join(dir, partName(name, os.Getpid(), n))
		f, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
		if err == nil {
			o.part = part
			return f.Close()
		}
		if !errors.Is(err, os.ErrExist) || n == 100 {
			return err
		}
	}
}

// partName is a hidden name with the same ending, because that is how ffmpeg knows what to make.
func partName(name string, pid, n int) string {
	ext := filepath.Ext(name)
	mark := partMark + strconv.Itoa(pid)
	if n > 1 {
		mark += "-" + strconv.Itoa(n)
	}
	return partStem(name) + mark + ext
}

func partStem(name string) string {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	for len(stem) > 200 { // a name can have 255 bytes
		_, size := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-size]
	}
	return "." + strings.ReplaceAll(stem, "%", "_") // ffmpeg would put a number there
}

// removeDeadParts clears away what earlier exports to the same name left when they were killed.
func removeDeadParts(dir, name string) {
	if dir == "" {
		dir = "."
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		rest, ok := strings.CutPrefix(entry.Name(), partStem(name)+partMark)
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		if rest, ok = strings.CutSuffix(rest, filepath.Ext(name)); !ok {
			continue
		}
		pid, n, more := strings.Cut(rest, "-")
		id, err := strconv.Atoi(pid)
		if _, notN := strconv.Atoi(n); err != nil || more && notN != nil || id <= 0 || !isDead(id) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, entry.Name()))
	}
}

// behindLinks is the file a link leads to in the end, whether that exists or not.
func behindLinks(path string) string {
	for i := 0; i < 40; i++ {
		to, err := os.Readlink(path)
		if err != nil {
			break
		}
		if !filepath.IsAbs(to) {
			to = filepath.Dir(path) + string(filepath.Separator) + to
		}
		path = to
	}
	return path
}

// keep gives the finished file its name.
func (o *output) keep() error {
	if o.part == o.to {
		return nil
	}
	if !o.replace && stat(o.to) != nil { // somebody was faster
		return isThere(o.path)
	}
	o.settled = true
	if o.old != nil {
		_ = os.Chmod(o.part, o.old.Mode().Perm())
	}
	err := os.Rename(o.part, o.to)
	if err != nil && o.old != nil { // another disk, or a file that has to stay the same one
		if err = copyOver(o.to, o.part); err == nil {
			_ = os.Remove(o.part)
		}
	}
	if err != nil {
		return fmt.Errorf("%w. it is finished, as %s", o.cantWrite(err), o.part)
	}
	return nil
}

func copyOver(to, from string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// drop takes away what didn't get finished.
func (o *output) drop() {
	if o.part != o.to && !o.settled {
		_ = os.Remove(o.part)
	}
}

// cantWrite says why there is no file, about the name that was asked for.
func (o *output) cantWrite(err error) error {
	var tool *media.ToolError
	if errors.As(err, &tool) {
		if strings.HasSuffix(tool.Said, "Permission denied") {
			err = os.ErrPermission
		} else {
			err = &media.ToolError{Tool: tool.Tool, Said: strings.ReplaceAll(tool.Said, o.part, o.path), Err: tool.Err}
		}
	}
	if errors.Is(err, os.ErrPermission) {
		return fmt.Errorf("no permission to write %s", o.path)
	}
	var file *os.PathError
	var link *os.LinkError
	switch {
	case errors.As(err, &file):
		err = file.Err
	case errors.As(err, &link):
		err = link.Err
	}
	return fmt.Errorf("can't write %s. %w", o.path, err)
}

func isThere(path string) error {
	return fmt.Errorf("%s is there already. --overwrite replaces it", path)
}
