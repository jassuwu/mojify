package vt

import (
	"unicode"

	"golang.org/x/text/width"
)

// RuneWidth is how many columns a terminal gives r: 0, 1 or 2. Ambiguous characters are one wide, which
// is every terminal's default outside East Asian setups.
func RuneWidth(r rune) int {
	switch {
	case r >= 0x20 && r < 0x7F:
		return 1
	case r < 0xA0:
		return 0
	case r == 0xAD: // a soft hyphen shows as a hyphen
		return 1
	case r >= 0x2500 && r < 0x25A0, r >= 0x2800 && r < 0x2900, r >= 0x1CC00 && r < 0x1CEC0, r >= 0x1FB00 && r < 0x1FC00:
		return 1 // what pictures are drawn with; the newest are missing from older width tables
	case r >= 0x1F1E6 && r <= 0x1F1FF: // half of a flag
		return 1
	}
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) || r >= 0x1160 && r <= 0x11FF {
		return 0
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}
