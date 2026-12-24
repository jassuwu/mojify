// capsdump prints what termcaps makes of the terminal it runs in.
//
//	go run ./packages/core/internal/termcaps/cmd/capsdump
//	go run ./packages/core/internal/termcaps/cmd/capsdump -env   # don't ask the terminal
//	go run ./packages/core/internal/termcaps/cmd/capsdump -show  # draw a sample of each group
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/jass/mojify/packages/core/internal/termcaps"
)

func main() {
	envOnly := flag.Bool("env", false, "only read the environment")
	show := flag.Bool("show", false, "draw a sample of every group it promises")
	timeout := flag.Duration("timeout", 0, "how long to wait for the terminal (0 picks)")
	flag.Parse()

	var caps termcaps.Caps
	var unread []byte
	start := time.Now()
	if *envOnly {
		caps = termcaps.FromEnv(os.Getenv)
	} else {
		caps, unread = termcaps.Probe(os.Stdin, os.Stdout, os.Getenv, *timeout)
	}
	took := time.Since(start)

	fmt.Printf("terminal     %q %s\n", caps.Name, caps.Version)
	fmt.Printf("multiplexer  %q\n", caps.Multiplexer)
	fmt.Printf("remote       %v\n", caps.Remote)
	fmt.Printf("cells        %s\n", caps.Cells())
	fmt.Printf("sets         %s\n", caps.Sets)
	fmt.Printf("colours      %s\n", caps.Colors)
	fmt.Printf("sync, rep    %v, %v\n", caps.Sync, caps.REP)
	fmt.Printf("cell pixels  %dx%d\n", caps.CellW, caps.CellH)
	fmt.Printf("seams        %v\n", caps.Seams)
	fmt.Printf("recolors     %v\n", caps.Recolors)
	fmt.Printf("took         %s\n", took.Round(100*time.Microsecond))
	if len(unread) > 0 {
		fmt.Printf("typed        %q\n", unread)
	}
	for _, w := range caps.Why {
		fmt.Println("  -", w)
	}
	if *show {
		sample(caps)
	}
}

func sample(caps termcaps.Caps) {
	rows := []struct {
		name  string
		runes []rune
	}{
		{"half, shades", []rune("▀▄█▌▐ ░▒▓")},
		{"eighths", []rune("▁▂▃▄▅▆▇█ ▉▊▋▌▍▎▏")},
		{"quadrants", []rune("▖▗▘▙▚▛▜▝▞▟")},
		{"sextants", []rune{0x1fb00, 0x1fb07, 0x1fb17, 0x1fb29, 0x1fb3b}},
		{"wedges", []rune{0x1fb3c, 0x1fb45, 0x1fb52, 0x1fb68}},
		{"bars", []rune{0x1fb70, 0x1fb75, 0x1fb7b, 0x1fb82, 0x1fb8b}},
		{"braille", []rune("⠁⠃⡇⣿")},
		{"octants", []rune{0x1cd00, 0x1cd33, 0x1cd70, 0x1cdab, 0x1cde5}},
		{"quarters", []rune{0x1cea0, 0x1cea3, 0x1cea8, 0x1ceab, 0x1fbe6, 0x1fbe7}},
		{"emoji", []rune("🎬")},
	}
	fmt.Println()
	for _, row := range rows {
		line := ""
		for _, r := range row.runes {
			if r == ' ' || caps.Draws(r) {
				line += string(r)
			} else {
				line += "."
			}
		}
		fmt.Printf("%-13s%s|\n%-13s%s|\n", row.name, line, "", line)
	}
}
