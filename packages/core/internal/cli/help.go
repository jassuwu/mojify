package cli

import (
	"strings"

	"github.com/jass/mojify/packages/core/internal/exporter"
	"github.com/jass/mojify/packages/core/internal/render"
)

// WelcomeText is for somebody who typed mojify to see what happens.
func WelcomeText() string {
	return `mojify plays video in your terminal, as text.

  mojify film.mp4                             plays it. gifs and photos too
  mojify "https://youtube.com/watch?v=..."    plays a link. keep the quotes
  mojify export film.mp4 film.gif             makes a gif of it
  mojify --help                               shows the rest
`
}

func HelpText() string {
	return `mojify plays video in your terminal, as text.

  mojify <film>                               play it: a file, a gif or a photo
  mojify "https://youtube.com/watch?v=..."    play a link. keep the quotes
  mojify export <film> <output>               make a file of it
  mojify probe <film>                         say what is in it
  mojify doctor                               see if all it needs is there
  mojify --version

playing
  --recipe <name>     the look: ` + strings.Join(render.RecipePresetNames(), ", ") + `
  --at <time>         start there: 90, 1:30 or 01:02:03.5
  --loop              start over at the end. gifs do that anyway
  --no-audio          no sound
  --stats             say how it went afterwards. --stats=all says everything

keys
  space               pause
  left right          back and on by 5 seconds. up and down: 30. home: the start
  + - 0               zoom in, out, and back to all of it
  h j k l             move around when zoomed in. shift and the arrows do too
  r R                 next look, previous look
  ?                   show the keys
  ⌘− or ctrl−         your terminal's smaller text makes a sharper film
  q                   quit

exporting to ` + strings.Join(exporter.OutputExtensions(), " ") + `
  --recipe <name>     the look, as above
  --at <time>         start there
  --duration <time>   stop after that long
  --width <n>         pixels, or columns for .txt and .ansi
  --fps <n>           frames per second
  --bitrate <n>       for video: 4M, 800k
  --overwrite         replace the output if it exists
  --workers <n>       how many cores to use
  --stats             say how long it took. --stats=all says everything

it needs ffmpeg and ffprobe, ffplay for sound, and yt-dlp for links. mojify doctor checks.
mojify play <film> is the long way to say mojify <film>.
`
}
