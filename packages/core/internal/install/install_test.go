package install

import (
	"os/exec"
	"testing"
)

func TestHow(t *testing.T) {
	for _, c := range []struct{ tool, system, has, want string }{
		{"ffmpeg", "darwin", "", "brew install ffmpeg"},
		{"ffplay", "darwin", "", "brew install ffmpeg"}, // there is nothing called ffplay to install
		{"yt-dlp", "darwin", "", "brew install yt-dlp"},
		{"ffprobe", "linux", "apt-get", "sudo apt install ffmpeg"},
		{"yt-dlp", "linux", "pacman", "sudo pacman -S yt-dlp"},
		{"ffplay", "linux", "", "install ffmpeg"},
	} {
		got := how(c.tool, c.system, func(name string) (string, error) {
			if name == c.has {
				return "/usr/bin/" + name, nil
			}
			return "", exec.ErrNotFound
		})
		if got != c.want {
			t.Errorf("%s on %s with %q: %q, want %q", c.tool, c.system, c.has, got, c.want)
		}
	}
}
