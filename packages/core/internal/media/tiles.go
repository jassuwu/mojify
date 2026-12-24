package media

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

// ErrOldFFmpeg is what Probe returns for a photo in tiles when the ffmpeg here doesn't say how they go
// together. Version 7 is the first that does.
var ErrOldFFmpeg = errors.New("the photo is in tiles, and this ffmpeg can't put them together")

// isPhotoFile reports whether a file is a heic, heif or avif. Its name doesn't have to say so.
func isPhotoFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 12)
	if n, _ := f.Read(head); n < len(head) || string(head[4:8]) != "ftyp" {
		return false
	}
	return photoBrand(string(head[8:]))
}

func photoBrand(brand string) bool {
	return slices.Contains([]string{"heic", "heix", "heim", "heis", "mif1", "mif2", "miaf", "avif"}, brand)
}

type streamGroupJSON struct {
	ID          string          `json:"id"`
	Type        string          `json:"type"`
	Disposition dispositionJSON `json:"disposition"`
	SideData    []sideDataJSON  `json:"side_data_list"`
	Components  []struct {
		Left   int `json:"horizontal_offset"`
		Top    int `json:"vertical_offset"`
		Width  int `json:"width"`
		Height int `json:"height"`
		Tiles  []struct {
			Stream int `json:"stream_index"`
			X      int `json:"tile_horizontal_offset"`
			Y      int `json:"tile_vertical_offset"`
		} `json:"subcomponents"`
	} `json:"components"`
}

// photo picks the photo from a heic, heif or avif, which can also hold small copies and maps of it, and
// makes one stream of it as it will come out of info.Tiles.
func (probe *probeJSON) photo() (stream probeStreamJSON, tiles string, err error) {
	size := func(width, height, chosen int) int64 {
		return int64(width)*int64(height) + int64(chosen)<<40 // the one the file calls its picture comes before any other
	}
	best := int64(0)
	for _, s := range probe.Streams {
		if n := size(s.Width, s.Height, s.Disposition.Default); s.CodecType == "video" && s.Disposition.Dependent == 0 && n > best {
			stream, best = s, n
		}
	}
	for _, g := range probe.Groups {
		if g.Type != "Tile Grid" || len(g.Components) == 0 || len(g.Components[0].Tiles) == 0 {
			continue
		}
		grid := g.Components[0]
		at := slices.IndexFunc(probe.Streams, func(s probeStreamJSON) bool { return s.Index == grid.Tiles[0].Stream })
		n := size(grid.Width, grid.Height, g.Disposition.Default)
		if at < 0 || n <= best {
			continue
		}
		best = n
		stream = probe.Streams[at]
		stream.Width, stream.Height = grid.Width, grid.Height
		if len(g.SideData) > 0 {
			stream.SideData = g.SideData
		}
		var from, to strings.Builder
		for i, t := range grid.Tiles {
			fmt.Fprintf(&from, "[0:%d]", t.Stream)
			if i > 0 {
				to.WriteByte('|')
			}
			fmt.Fprintf(&to, "%d_%d", t.X, t.Y)
		}
		tiles = from.String()
		if len(grid.Tiles) > 1 {
			tiles += fmt.Sprintf("xstack=inputs=%d:layout=%s,", len(grid.Tiles), to.String())
		}
		tiles += fmt.Sprintf("crop=%d:%d:%d:%d", grid.Width, grid.Height, grid.Left, grid.Top)
		for _, d := range stream.SideData {
			tiles += upright(d.Matrix)
		}
	}
	if best == 0 && len(probe.Streams) > 0 { // nothing but tiles
		return stream, "", ErrOldFFmpeg
	}
	return stream, tiles, nil
}

// upright is the filter that turns a picture the way its display matrix says. ffmpeg does that by itself
// for a stream, but it doesn't know what we make of several.
func upright(matrix string) string {
	var m []int
	for _, line := range strings.Split(strings.TrimSpace(matrix), "\n") {
		_, line, _ = strings.Cut(line, ":")
		for _, field := range strings.Fields(line) {
			n, _ := strconv.Atoi(field)
			m = append(m, n)
		}
	}
	if len(m) != 9 {
		return ""
	}
	sign := func(n int) int { return min(1, max(-1, n)) }
	// Where a step to the right and a step down in the file go on the screen.
	switch [4]int{sign(m[0]), sign(m[1]), sign(m[3]), sign(m[4])} {
	case [4]int{-1, 0, 0, 1}:
		return ",hflip"
	case [4]int{1, 0, 0, -1}:
		return ",vflip"
	case [4]int{-1, 0, 0, -1}:
		return ",hflip,vflip"
	case [4]int{0, 1, -1, 0}:
		return ",transpose=clock"
	case [4]int{0, -1, 1, 0}:
		return ",transpose=cclock"
	case [4]int{0, 1, 1, 0}:
		return ",transpose=cclock_flip"
	case [4]int{0, -1, -1, 0}:
		return ",transpose=clock_flip"
	}
	return ""
}
