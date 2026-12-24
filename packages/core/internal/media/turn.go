package media

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// The most that is read of what a photo file says about itself. It is a few KB, even with a hundred tiles.
const mostMeta = 4 << 20

// turnTiles adds which way up a photo in tiles goes. ffprobe 8.0 leaves that out, so then it is
// read from the file.
func (probe *probeJSON) turnTiles(path string) {
	var meta []byte
	for i := range probe.Groups {
		g := &probe.Groups[i]
		said := false
		for _, d := range g.SideData {
			said = said || d.Matrix != ""
		}
		item, err := strconv.ParseUint(strings.TrimPrefix(g.ID, "0x"), 16, 32)
		if said || err != nil || g.Type != "Tile Grid" {
			continue
		}
		if meta == nil {
			if meta = readMeta(path); meta == nil {
				return
			}
		}
		if turn, ok := itemTurn(meta, uint32(item)); ok {
			g.SideData = append(g.SideData, turn)
		}
	}
}

// readMeta reads the box of a heic, heif or avif that describes what is in it, without its head.
func readMeta(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	for at, n := int64(0), 0; n < 100; n++ {
		var head [16]byte
		if _, err := f.ReadAt(head[:8], at); err != nil {
			return nil
		}
		size, from := int64(binary.BigEndian.Uint32(head[:])), int64(8)
		if size == 1 {
			if _, err := f.ReadAt(head[8:], at+8); err != nil {
				return nil
			}
			size, from = int64(binary.BigEndian.Uint64(head[8:])), 16
		}
		if string(head[4:8]) == "meta" {
			if size < from || size > mostMeta {
				return nil
			}
			meta := make([]byte, size-from)
			if _, err := f.ReadAt(meta, at+from); err != nil && err != io.EOF {
				return nil
			}
			return meta
		}
		if size < from {
			return nil
		}
		at += size
	}
	return nil
}

// box is a piece of such a file: four letters that say what it is, and what is in it.
type box struct {
	kind string
	data []byte
}

func boxes(data []byte) (list []box) {
	for len(data) >= 8 {
		size := int64(binary.BigEndian.Uint32(data))
		if size < 8 || size > int64(len(data)) {
			break
		}
		list = append(list, box{string(data[4:8]), data[8:size]})
		data = data[size:]
	}
	return list
}

// itemTurn is how a picture in the file is turned and mirrored, the way ffprobe would say it.
func itemTurn(meta []byte, item uint32) (turn sideDataJSON, ok bool) {
	if len(meta) < 4 {
		return turn, false
	}
	var properties []box // what can be said about a picture
	var said []int       // which of them, counted from 1, are said about this one, in the order they count
	for _, b := range boxes(meta[4:]) {
		if b.kind != "iprp" {
			continue
		}
		for _, p := range boxes(b.data) {
			switch p.kind {
			case "ipco":
				properties = boxes(p.data)
			case "ipma":
				said = append(said, propertiesOf(p.data, item)...)
			}
		}
	}
	// Where a step to the right and a step down in the file go on the screen.
	right, down := [2]int{1, 0}, [2]int{0, 1}
	for _, n := range said {
		if n < 1 || n > len(properties) || len(properties[n-1].data) == 0 {
			continue
		}
		how := properties[n-1].data[0]
		switch properties[n-1].kind {
		case "irot": // quarter turns to the left
			for range how & 3 {
				right, down = [2]int{right[1], -right[0]}, [2]int{down[1], -down[0]}
			}
		case "imir": // 0 swaps top and bottom, 1 left and right
			axis := 1 - int(how&1)
			right[axis], down[axis] = -right[axis], -down[axis]
		}
	}
	if right == [2]int{1, 0} && down == [2]int{0, 1} {
		return turn, false
	}
	if right[0] == 0 {
		turn.Rotation = float64(90 * right[1] * -1)
	}
	turn.Matrix = fmt.Sprintf("\n0: %d %d 0\n1: %d %d 0\n2: 0 0 1\n", right[0], right[1], down[0], down[1])
	return turn, true
}

// propertiesOf reads the list that says which properties a picture has.
func propertiesOf(data []byte, item uint32) (list []int) {
	if len(data) < 8 {
		return nil
	}
	version, wide := data[0], data[3]&1 == 1
	left := binary.BigEndian.Uint32(data[4:])
	data = data[8:]
	// next takes a number of n bytes.
	next := func(n int) (v uint32, ok bool) {
		if len(data) < n {
			return 0, false
		}
		for _, b := range data[:n] {
			v = v<<8 | uint32(b)
		}
		data = data[n:]
		return v, true
	}
	idSize, size, most := 2, 1, uint32(0x7f) // the highest bit says that a reader has to know the property
	if version > 0 {
		idSize = 4
	}
	if wide {
		size, most = 2, 0x7fff
	}
	for ; left > 0; left-- {
		id, _ := next(idSize)
		count, ok := next(1)
		if !ok {
			return list
		}
		for ; count > 0; count-- {
			n, ok := next(size)
			if !ok {
				return list
			}
			if id == item {
				list = append(list, int(n&most))
			}
		}
	}
	return list
}
