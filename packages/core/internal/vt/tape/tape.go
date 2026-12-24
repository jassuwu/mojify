// Package tape keeps what a program sent to its terminal, and when, in a file.
//
// The file is an asciicast, version 2, so `asciinema play` can show it: lines of JSON, first an object with
// the size, then arrays of seconds since the start, a kind and some text. The kind is "o" for what the
// program sent and "i" for what the terminal answered or the user typed. JSON holds text and not bytes, so a
// character cut in half by the reader waits for its other half; bytes that aren't UTF-8 at all can't be kept
// and are counted. A name that ends in .gz is compressed.
package tape

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// Header is the first line. Lab is ours; other players skip it.
type Header struct {
	Version   int               `json:"version"`
	Width     int               `json:"width"`
	Height    int               `json:"height"`
	Timestamp int64             `json:"timestamp,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Lab       *Lab              `json:"mojify_lab,omitempty"`
}

// Lab says which film was playing, so that a tape can be scored later.
type Lab struct {
	Start   float64 `json:"start"`   // where in the clip it began, in seconds
	Seconds float64 `json:"seconds"` // how much of the clip was given, 0 for all
	Card    int     `json:"card"`    // white frames put before it
	Rate    float64 `json:"rate"`    // kilobytes a second the terminal took, 0 for as fast as it could
}

// Chunk is what came at one moment.
type Chunk struct {
	At   time.Duration
	Kind byte // 'o' or 'i'
	Data []byte
}

// Tape is a whole recording.
type Tape struct {
	Header
	Chunks []Chunk
	// Spoiled counts bytes that weren't UTF-8 and were replaced when saving.
	Spoiled int
}

// Save writes the tape to a file.
func (t *Tape) Save(path string) (err error) {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	var w io.Writer = f
	if strings.HasSuffix(path, ".gz") {
		z := gzip.NewWriter(f)
		defer func() { err = errors.Join(err, z.Close()) }()
		w = z
	}
	b := bufio.NewWriter(w)
	defer func() { err = errors.Join(err, b.Flush()) }()
	return t.write(b)
}

func (t *Tape) write(w io.Writer) error {
	h := t.Header
	h.Version = 2
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(h); err != nil {
		return err
	}
	t.Spoiled = 0
	half := map[byte][]byte{}
	put := func(at time.Duration, kind byte, data []byte) error {
		for rest := data; len(rest) > 0; {
			r, n := utf8.DecodeRune(rest)
			if r == utf8.RuneError && n == 1 {
				t.Spoiled++
			}
			rest = rest[n:]
		}
		return enc.Encode([]any{json.RawMessage(fmt.Sprintf("%.6f", at.Seconds())), string(kind), string(data)})
	}
	for _, c := range t.Chunks {
		data := append(half[c.Kind], c.Data...)
		cut := len(data) - unfinished(data)
		half[c.Kind] = append([]byte(nil), data[cut:]...)
		if cut > 0 {
			if err := put(c.At, c.Kind, data[:cut]); err != nil {
				return err
			}
		}
	}
	for kind, data := range half {
		if len(data) > 0 {
			if err := put(t.Chunks[len(t.Chunks)-1].At, kind, data); err != nil {
				return err
			}
		}
	}
	return nil
}

// unfinished is how many bytes at the end begin a character that isn't complete.
func unfinished(b []byte) int {
	for n := 1; n <= min(3, len(b)); n++ {
		c := b[len(b)-n]
		if utf8.RuneStart(c) {
			if c >= 0xC0 && !utf8.FullRune(b[len(b)-n:]) {
				return n
			}
			return 0
		}
	}
	return 0
}

// Load reads a tape, ours or any other asciicast of version 2.
func Load(path string) (*Tape, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		z, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		r = z
	}
	t, err := read(r)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return t, nil
}

func read(r io.Reader) (*Tape, error) {
	dec := json.NewDecoder(r)
	t := &Tape{}
	if err := dec.Decode(&t.Header); err != nil {
		return nil, err
	}
	if t.Version != 2 {
		return nil, fmt.Errorf("asciicast version %d; only 2 can be read", t.Version)
	}
	for {
		var line []json.RawMessage
		if err := dec.Decode(&line); err == io.EOF {
			return t, nil
		} else if err != nil {
			return nil, err
		}
		var at float64
		var kind, data string
		if len(line) != 3 {
			return nil, fmt.Errorf("event %d has %d parts, not 3", len(t.Chunks)+1, len(line))
		}
		if err := errors.Join(json.Unmarshal(line[0], &at), json.Unmarshal(line[1], &kind), json.Unmarshal(line[2], &data)); err != nil {
			return nil, err
		}
		if kind != "o" && kind != "i" {
			continue // markers and resizes
		}
		t.Chunks = append(t.Chunks, Chunk{time.Duration(at * float64(time.Second)), kind[0], []byte(data)})
	}
}
