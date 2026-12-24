// Package install knows how to get the programs mojify runs, on the system it runs on.
package install

import (
	"os/exec"
	"runtime"
)

// packages holds the programs that come with another one.
var packages = map[string]string{"ffprobe": "ffmpeg", "ffplay": "ffmpeg"}

var managers = []struct{ program, command string }{
	{"brew", "brew install "},
	{"apt-get", "sudo apt install "},
	{"dnf", "sudo dnf install "},
	{"pacman", "sudo pacman -S "},
	{"zypper", "sudo zypper install "},
	{"apk", "sudo apk add "},
}

// How is the command that installs a program.
func How(tool string) string { return how(tool, runtime.GOOS, exec.LookPath) }

func how(tool, system string, find func(string) (string, error)) string {
	if p, ok := packages[tool]; ok {
		tool = p
	}
	if system == "darwin" {
		return "brew install " + tool
	}
	for _, m := range managers {
		if _, err := find(m.program); err == nil {
			return m.command + tool
		}
	}
	return "install " + tool
}
