package main

import (
	"slices"
	"testing"
)

func TestDamageIsNamed(t *testing.T) {
	name, d, err := parseDamage("recipe:shapes~blur:1.5")
	if name != "recipe:shapes" || d != (damage{"blur", 1.5}) || err != nil {
		t.Error(name, d, err)
	}
	if name, d, err := parseDamage("recipe:shapes"); name != "recipe:shapes" || d.kind != "" || err != nil {
		t.Error(name, d, err)
	}
	for _, bad := range []string{"eye~rust:1", "eye~blur:much", "eye~blur"} {
		if _, _, err := parseDamage(bad); err == nil {
			t.Errorf("%s is accepted", bad)
		}
	}
}

func TestDamageDoesWhatItSays(t *testing.T) {
	const w, h = 40, 12
	pix := make([]uint8, w*h*3)
	for i := range pix {
		if i/3%w < w/2 {
			pix[i] = 200
		} else {
			pix[i] = 40
		}
	}
	after := func(d damage, frame int) []uint8 {
		p := slices.Clone(pix)
		d.do(p, w, h, frame, 1)
		return p
	}
	at := func(p []uint8, x int) int { return int(p[(5*w+x)*3]) }
	if p := after(damage{"shift", 3}, 0); at(p, w/2+2) != 200 || at(p, w/2+3) != 40 {
		t.Error("shift")
	}
	if p := after(damage{"crawl", 3}, 0); !slices.Equal(p, pix) {
		t.Error("crawl moves even frames")
	}
	if p := after(damage{"crawl", 3}, 1); at(p, w/2+2) != 200 {
		t.Error("crawl leaves odd frames")
	}
	if p := after(damage{"blur", 2}, 0); at(p, 0) != 200 || at(p, w-1) != 40 || at(p, w/2) <= 60 || at(p, w/2) >= 180 {
		t.Error("blur", at(p, 0), at(p, w/2), at(p, w-1))
	}
	if p := after(damage{"bands", 2}, 0); at(p, 0) != 255 || at(p, w-1) != 0 {
		t.Error("bands")
	}
	if !slices.Equal(after(damage{"grain", 9}, 1), after(damage{"grain", 9}, 2)) {
		t.Error("grain moves")
	}
	if slices.Equal(after(damage{"snow", 9}, 1), after(damage{"snow", 9}, 2)) {
		t.Error("snow doesn't")
	}
}
