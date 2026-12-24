<h1 align="center">mojify</h1>

<p align="center">
  <strong>Turn media into text.</strong>
</p>

<p align="center">
  Play videos live or export colored, edge-aware Mojify output as a video, animated, still-image, or text file.
</p>

<p align="center">
  <a href="https://github.com/jassuwu/mojify/releases"><img alt="GitHub release" src="https://img.shields.io/github/v/release/jassuwu/mojify?style=flat-square"></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-blue?style=flat-square"></a>
  <a href="https://github.com/jassuwu/homebrew-tap"><img alt="Homebrew tap" src="https://img.shields.io/badge/homebrew-jassuwu%2Ftap%2Fmojify-FBB040?style=flat-square&logo=homebrew&logoColor=111"></a>
  <img alt="Platforms: macOS and Linux" src="https://img.shields.io/badge/platform-macOS%20%7C%20Linux-555?style=flat-square">
</p>

<p align="center">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="docs/assets/readme/mojify-header-poster.png">
    <img alt="Mojify transforms a polished mojify source animation into colored text video output." src="docs/assets/readme/mojify-header.gif" width="960">
  </picture>
</p>

## Installation

```bash
brew install jassuwu/tap/mojify
```

Homebrew installs a Mojify bottle when one is available for your host, builds from the tagged source archive otherwise, and installs the formula-declared runtime dependencies.

You can also download a macOS or Linux tarball from [GitHub Releases](https://github.com/jassuwu/mojify/releases) and place `mojify` on your `PATH`.

Check runtime tools:

```bash
mojify doctor
```

Windows support is WSL-only for now.

## Usage

Play something:

```bash
mojify film.mp4
mojify "https://www.youtube.com/watch?v=<id>"
mojify cat.gif
mojify photo.jpg
```

GIFs go round until you press `q`, photos stay. Zoom, move and change the look on all of them.

```bash
mojify film.mp4 --recipe blocks    # another look
mojify film.mp4 --at 1:23          # from there
mojify film.mp4 --loop
for f in *.mp4; do mojify "$f"; done
```

Make a file of it. The ending says what:

```bash
mojify export film.mp4 film-as-text.mp4
mojify export film.mp4 bit.gif --at 1:23 --duration 3
mojify export film.mp4 frame.png --at 1:23
mojify export photo.jpg photo.ansi
```

A GIF is about 120 characters wide with about 12 frames a second, small enough to send. `--width` and `--fps` make it larger. Text is as wide as your terminal. `mojify --help` has the rest.

**For a sharper picture, make your terminal's text smaller**: `⌘−` on a Mac, `ctrl−` elsewhere, also while it plays.

### Keys while it plays

| Key | |
| --- | --- |
| space | pause |
| ← → | 5 seconds back or on |
| ↓ ↑ | 30 seconds back or on |
| + - 0 | zoom in, out, and back to all of it |
| h j k l | move around when zoomed in |
| r R | next look, previous look |
| ? | show the keys |
| q | quit |

Resize the window whenever you like. The picture follows.

## Recipes

Mojify has four built-in recipe presets: `default`, `mono`, `ascii`, and `blocks`. Pick one with `--recipe`, or press `r` while it plays. See [Recipes](docs/recipes.md).

## Renderer

The default renderer is built around a practical media-to-text recipe:

- luminance and intensity mapping choose the base character
- source color becomes terminal or exported frame color
- edge detection can override density characters with directional glyphs
- frame timing favors smooth playback over showing every decoded frame

## Requirements

Mojify shells out to battle-tested media tools instead of reimplementing their jobs:

- `ffmpeg` and `ffprobe` for media decoding, probing, and media/image export
- `ffplay` for live playback audio
- `yt-dlp` for links

Homebrew installs declare `ffmpeg` and `yt-dlp`. Tarball installs require the runtime tools to be installed separately. Run `mojify doctor` to check the tools visible to the installed binary.

## Roadmap

Planned or likely follow-up work:

- custom renderer recipes
- native Windows support beyond WSL

WebP export remains deferred: `.webp` can mean either still or animated output, and WebP encoding is not guaranteed by Mojify's current FFmpeg dependency. Export PNG, GIF, APNG, or MP4 and convert externally when WebP is needed.

## Development

Requirements:

- Go 1.23+
- Bun 1.3+

Build from source:

```bash
bun install
bun run build
./bin/mojify --help
```

Run tests:

```bash
bun run test
bun run fmt:check
```

Playback QA:

```bash
bun run qa:clips
bun run build
./bin/mojify --stats dist/qa/low-motion-bars.mp4
```

Export QA:

```bash
bun run qa:clips
bun run build
bun run qa:export
```

The repeatable QA checklists live in:

- [Playback quality](docs/qa/playback-quality.md)
- [Platform media input](docs/qa/platform-media-input.md)
- [Export](docs/qa/export.md)

## Release

Mojify uses calendar + build tags in the shape `vYYYY.MM.DD.BUILD`.

See [the release runbook](docs/release.md) for snapshot QA, stable tag releases, and Homebrew tap publishing.

## License

[MIT](LICENSE)
