# How the picture is made

Every cell gets one character in one color. The background stays the terminal's. The code is `packages/core/internal/render`.

- Brightness picks a character from the recipe's ramp. For `default` that is ` .;coPO?#@`.
- Where the picture has a strong edge, `/`, `\`, `|` or `-` takes its place, whichever way the edge runs. `default` and `mono` do this.
- The color is the film's.

## Around it

- `internal/termcaps` asks the terminal how many colors it has and how big its cells are, and `internal/terminal` sends only what changed. See [terminals.md](terminals.md).
- `internal/player` plays against the sound, and drops frames or detail when a line is slow. See [0031](adr/0031-play-against-the-sound-and-the-terminal.md).
- Exports are drawn from the same cells.
- `mojify-lab` turns terminal output into pixels, to look at and to measure. See [qa/lab.md](qa/lab.md).
