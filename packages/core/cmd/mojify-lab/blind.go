package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
)

// disguise shuffles the painters and gives them letters. It returns the painters in their new order
// and the names to write on the picture. Without -blind nothing changes.
func (o options) disguise() (painters, names []string) {
	painters = append(painters, o.painters...)
	if !o.blind {
		return painters, o.painters
	}
	rand.Shuffle(len(painters), func(i, j int) { painters[i], painters[j] = painters[j], painters[i] })
	for i := range painters {
		names = append(names, string(rune('A'+i)))
	}
	return painters, names
}

// keep writes who was who next to the picture, for whoever isn't judging.
func keep(o options, out string, painters, names []string) error {
	if !o.blind {
		return nil
	}
	var b strings.Builder
	for i := range names {
		fmt.Fprintf(&b, "%s = %s\n", names[i], painters[i])
	}
	path := strings.TrimSuffix(out, filepath.Ext(out)) + ".key.txt"
	fmt.Println("who is who:", path)
	return os.WriteFile(path, []byte(b.String()), 0o644)
}
