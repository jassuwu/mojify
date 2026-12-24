# Paint with every shape the terminal has

Replaced by [0034](0034-the-first-look-is-the-default.md). The code is gone.

The default recipe used to give each cell one character from a ramp of ten, one colour, and one sample of the picture. Modern terminals draw a few hundred shapes exactly, down to eight squares in a cell, and take two colours for each. A 200 column window can show about as much as a 400 x 220 picture, and the old default used almost none of it.

The default is now a painter: something that remembers what it drew. It asks one question for every cell: of everything this terminal can draw here, what would an eye notice least as being wrong? It has three parts, and none knows about the others.

- `paint/source` prepares the picture: 4 x 8 samples a cell, averaged as light, noise averaged away where nothing moves, and part of the contrast given back that averaging takes from eyes, mouths and rails.
- `paint/still` decides what a cell should show, given what is on the screen already. A change the film didn't make is an error too, counted in the same sum as looking wrong.
- `paint/shapes` finds the character and the two colours closest to that. The error of a shape with its best two colours is a dot product, so a few hundred shapes cost about as much as reading the samples.

`paint/film` puts them together. A terminal with 256 or 16 colours gets `paint/few`, which mixes the palette's colours instead of rounding to them, and one without colour gets `paint/letters`.

This replaces 0003. The old look stays as the recipe `classic`, and `mono`, `ascii` and `blocks` are unchanged.

**What was tried and left out.** Slanted cuts (U+1FB3C to 1FB67) win a tenth of a point and give small letters thorns. Letters, braille and box lines among the blocks look like dirt. Paying a cell's error back next door, dithering, and giving faces more weight showed nothing to the eye. The numbers are in each package's README.

**Sixel and kitty graphics are not used.** They would answer a different question: a terminal that shows pixels is a slow video player.

**What it costs.** About 25 ms of processor time for a 200 x 56 frame, spread over four cores, and up to 30 times the bytes of the old look before anything is skipped. 0031 is how the terminal gets no more than it can take.

**How it's judged.** `mojify-lab` draws a terminal's output as pixels the way Ghostty and xterm.js do, and scores likeness and flicker for an eye at a stated distance. It ranks well and is wrong about sharpness, so the last word is a blind look at moving clips.
