package tape

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"
)

func TestATapeComesBackAsItWas(t *testing.T) {
	for _, name := range []string{"a.cast", "a.cast.gz"} {
		in := &Tape{Header: Header{Width: 80, Height: 24, Env: map[string]string{"TERM": "x"}, Lab: &Lab{Seconds: 2, Card: 6}}}
		whole := []byte("\x1b[?2026h\x1b[38;2;1;2;3m𜴀▀<&>\"\\\x1b[?2026l")
		// Cut inside the first octant, four bytes long.
		at := bytes.IndexByte(whole, 0xF0) + 2
		in.Chunks = []Chunk{
			{time.Millisecond, 'o', whole[:at]},
			{1500 * time.Microsecond, 'i', []byte("\x1b[?62c")},
			{2 * time.Millisecond, 'o', whole[at:]},
		}
		path := filepath.Join(t.TempDir(), name)
		if err := in.Save(path); err != nil {
			t.Fatal(err)
		}
		if in.Spoiled != 0 {
			t.Errorf("%d bytes spoiled by a cut", in.Spoiled)
		}
		out, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		var sent []byte
		for _, c := range out.Chunks {
			if c.Kind == 'o' {
				sent = append(sent, c.Data...)
			}
		}
		if !bytes.Equal(sent, whole) {
			t.Errorf("%q came back as %q", whole, sent)
		}
		if n := len(out.Chunks); n != 3 || out.Chunks[2].At != 2*time.Millisecond || out.Lab == nil || out.Lab.Card != 6 || out.Width != 80 {
			t.Errorf("%+v", out)
		}
	}
}

func TestBytesThatAreNotTextAreCounted(t *testing.T) {
	in := &Tape{Header: Header{Width: 1, Height: 1}, Chunks: []Chunk{{0, 'o', []byte("a\xff\xfeb")}, {0, 'o', []byte("\xe2\x96")}}}
	if err := in.Save(filepath.Join(t.TempDir(), "x")); err != nil {
		t.Fatal(err)
	}
	if in.Spoiled != 4 {
		t.Errorf("counted %d, want 4", in.Spoiled)
	}
}
