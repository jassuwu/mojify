package cli

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

// flag is one option of a command.
type flag struct {
	name string
	// wants says what kind of value goes with it. Empty for a plain flag.
	wants string
	// may are the values a plain flag can still carry, as in --stats=all.
	may []string
	set func(value string) error
}

// split sorts a command's arguments into paths and flags, in any order. help is true if somebody
// asked for it on the way.
func split(command string, args []string, flags []flag) (paths []string, help bool, err error) {
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return append(paths, args[i+1:]...), false, nil
		}
		if arg == "-h" || arg == "--help" {
			return nil, true, nil
		}
		if !isFlag(arg) {
			paths = append(paths, arg)
			continue
		}
		name, value, hasValue := strings.Cut(arg, "=")
		at := slices.IndexFunc(flags, func(f flag) bool { return f.name == name })
		if at < 0 {
			return nil, false, unknownFlag(command, name, flags)
		}
		f := flags[at]
		switch {
		case f.wants != "":
			if !hasValue {
				if i++; i >= len(args) {
					return nil, false, fmt.Errorf("%s needs %s", name, f.wants)
				}
				value = args[i]
			}
		case seen[name]:
			return nil, false, fmt.Errorf("%s is there twice", name)
		case hasValue && !slices.Contains(f.may, value):
			return nil, false, fmt.Errorf("%s doesn't take %q", name, value)
		}
		seen[name] = true
		if err := f.set(value); err != nil {
			return nil, false, err
		}
	}
	return paths, false, nil
}

// isFlag: a dash on its own is stdin, and a file is a file, whatever it is called.
func isFlag(arg string) bool {
	return strings.HasPrefix(arg, "-") && arg != "-" && (strings.HasPrefix(arg, "--") || !exists(arg))
}

func unknownFlag(command, name string, flags []flag) error {
	var names []string
	for _, f := range flags {
		names = append(names, f.name)
	}
	if near := nearest(name, names); near != "" {
		return fmt.Errorf("there is no %s. did you mean %s?", name, near)
	}
	for _, other := range []string{"play", "export"} {
		var c Command
		if other != command && slices.ContainsFunc(flagsOf(other, &c), func(f flag) bool { return f.name == name }) {
			return fmt.Errorf("%s has no %s, that is for %s", command, name, other)
		}
	}
	return fmt.Errorf("there is no %s. mojify --help lists what there is", name)
}

// nearest finds what somebody meant to type, or nothing if it isn't close to anything.
func nearest(word string, words []string) string {
	best, distance := "", 3
	for _, w := range words {
		if d := typos(strings.ToLower(word), w); d < distance && d*2 < len(w) {
			best, distance = w, d
		}
	}
	return best
}

// typos counts the letters to add, drop or change to get from a to b. Two swapped ones count as one.
func typos(a, b string) int {
	var before []int
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		next := make([]int, len(b)+1)
		next[0] = i
		for j := 1; j <= len(b); j++ {
			next[j] = row[j-1]
			if a[i-1] != b[j-1] {
				next[j] = 1 + min(row[j-1], row[j], next[j-1])
				if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
					next[j] = min(next[j], before[j-2]+1)
				}
			}
		}
		before, row = row, next
	}
	return row[len(b)]
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

const aTime = "a time, like 90, 1:30 or 01:02:03.5"

// parseTime reads 10, 10s, 1:23 and 01:02:03.250.
func parseTime(value string) (seconds float64, ok bool) {
	value = strings.TrimSpace(value)
	parts := strings.Split(value, ":")
	if len(parts) == 1 {
		parts[0] = strings.TrimSuffix(value, "s")
	}
	if len(parts) > 3 {
		return 0, false
	}
	for i, part := range parts {
		number, err := strconv.ParseFloat(part, 64)
		if err != nil || number < 0 || math.IsNaN(number) || math.IsInf(number, 0) {
			return 0, false
		}
		if i < len(parts)-1 && number >= 60 {
			return 0, false
		}
		seconds = seconds*60 + number
	}
	return seconds, true
}
