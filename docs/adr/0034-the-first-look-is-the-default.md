# The first look is the default

What it's for: it turns any video into colored text, live in your terminal or as a file.

What's good about it: the outlines. Every strong edge is drawn with `/`, `\`, `|` or `-`, so a picture looks like it was drawn with characters.

The default is what [0003](0003-default-edge-aware-color-renderer.md) decided: the ramp ` .;coPO?#@`, the color of the film, and edge glyphs over it. `mono`, `ascii` and `blocks` are as in [0029](0029-ship-built-in-recipe-presets-before-custom-recipes.md). Exports are the same, pixel for pixel, as before 0032.

Two replacements were tried in December 2026 and are gone from the recipes:

- [0032](0032-paint-with-every-shape-the-terminal-has.md): every block shape with two colors in a cell. Close to the film, and no text left in it. The code is gone.
- `letters`: a character picked from all of ASCII by its shape. It lost the outlines. The code is gone.

What stays from that month: playback against the sound and the terminal (0031), seeking, zooming, resizing, GIFs and photos (0033).
