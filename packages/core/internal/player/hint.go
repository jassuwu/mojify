package player

import (
	"strings"
	"unicode/utf8"
)

// tip is one key and what it does. The one with the highest need is the last to go when there is no
// room for all of them.
type tip struct {
	key, does string
	need      int
}

// A window with fewer columns than this would show a better film if its text were smaller.
const fewCols = 140

func (p *player) hints() []tip {
	var tips []tip
	add := func(key, does string, need int) { tips = append(tips, tip{key, does, need}) }
	if !p.Still {
		add("space", "pause", 5)
		if d := p.Info.DurationSeconds; d == 0 || d > 5 {
			add("←→", "seek", 3)
		}
	}
	add("+", "zoom", 2)
	if p.view.zoom > 1 {
		add("hjkl", "move", 3)
	}
	if len(p.Looks) > 1 {
		add("r", "look", 1)
	}
	if p.Smaller != "" && p.cols < max(fewCols, p.Looks[p.look].Wants) {
		add(p.Smaller, "sharper", 4)
	}
	add("q", "quit", 6)
	return tips
}

// hintLine writes the tips in one line no longer than cols, or nothing if not even one fits. draws
// says which characters the terminal has.
func hintLine(tips []tip, cols int, draws func(rune) bool) string {
	has := func(r rune) bool { return draws == nil || draws(r) }
	between := "  "
	if has('·') {
		between = " · "
	}
	for {
		var parts []string
		least := -1
		for i, t := range tips {
			key := t.key
			if key == "←→" && !has('▀') { // whoever has the blocks of the old pc has its arrows too
				key = "arrows"
			}
			parts = append(parts, key+" "+t.does)
			if least < 0 || t.need < tips[least].need {
				least = i
			}
		}
		line := " " + strings.Join(parts, between) + " "
		if len(tips) == 0 {
			return ""
		}
		if utf8.RuneCountInString(line) <= cols {
			return line
		}
		tips = append(append([]tip(nil), tips[:least]...), tips[least+1:]...)
	}
}
