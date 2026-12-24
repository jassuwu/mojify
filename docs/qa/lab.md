# the lab

`mojify-lab` turns what mojify sends to a terminal into pixels, so that painters can be judged without a terminal: by eye, by blind critics, and by numbers. it isn't shipped.

`recipe:default`, `recipe:mono`, `recipe:ascii` and `recipe:blocks` are what mojify plays. the scores further down were made when mojify drew with block shapes: they show that the lab ranks damage right.

```bash
go build -o dist/lab/mojify-lab ./packages/core/cmd/mojify-lab
bash scripts/fetch-lab-clips.sh        # the clips, see docs/qa/clips.md
```

it needs `ffmpeg`, and `-outside` needs one with libvmaf.

## commands

every command takes `-p` (painters), `-cols`, `-ss` and `-t` (start and seconds), `-shapes octants|sextants|quadrants|half|ascii`, `-colors true|256|16|none`, `-cell` (pixels) and `-font`. `-h` lists the rest. besides painters, `-p` knows `film`, `ideal` (eight squares to a cell, each with its own colour, which is more than a terminal can do), `blank` (the average colour) and `black`.

| command | what you get |
| --- | --- |
| `sheet -p recipe:default,recipe:blocks -cols 80,120,200 -at 1,4 clip.mp4… out/` | one picture for each clip and moment. film on top, a row for each painter, a column for each width. `-crop 0.5,0.1,0.25,0.4` adds a closer look, `-diff` a column that shows what an eye at 55 cm misses |
| `strip -p recipe:default,recipe:blocks -cols 120 -at 2 -n 6 clip.mp4 out.png` | frames that follow each other. `-diff` puts under each what changed since the frame before. this is where flicker shows |
| `render -p recipe:default,recipe:blocks -labels clip.mp4 out.mp4` | film and painters side by side, moving |
| `still -at 2.5 clip.mp4 out.png` | the same, one moment |
| `score -p recipe:default,recipe:blocks -cols 80,120,200 -csv t.csv clip.mp4…` | likeness and flicker as a table |
| `play -term ghostty -size 120x40 clip.mp4 out.mp4` | runs the real `mojify play` and says what a viewer saw |
| `card card.ans`, `against card.ans window.png` | a test card for a real terminal, and a comparison with ours |

`sheet`, `strip`, `render` and `still` take `-blind`: painters are shuffled and called A, B, C, and who is who goes into `NAME.key.txt` beside the picture. don't show a critic the folder.

painters that remember get a second of film before the moment on a sheet or strip.

## the scores

an eye sits 55 cm (`near`) or 120 cm (`desk`) from a 14 inch macbook with a 14 point font. `-eye 80` puts it at 80 cm.

**likeness.** 100 can't be told from the film. 0 is no more like it than a plain screen in the film's average colour, and letters on black are usually below that. it is nvidia's FLIP (blur as the eye blurs, compare colours, add lost and invented edges) in relation to what the plain screen gets. edges are looked for in lightness and not in light, or nothing in the dark would count.

**flicker.** 0 is none. 1 is as bad as the whole screen going up and down by one step of lightness (of a hundred) eight times a second. only what the film doesn't do counts, and counts less where the film moves.

### do they agree with eyes?

three painters named here are gone, `shapes` grew out of them: `mosaic0` was the first and plainest, `eye` the sharpest, `still` the one that remembered too much.

known damage, average of `hero-ember`, `face-trio-lamp` and `still-sensor-noise`, 120 columns, near. any painter's name can carry damage: `film~blur:3`, `shapes~crawl:1`.

| damage, growing | likeness | flicker |
| --- | --- | --- |
| blur of 1.5, 3, 6 points | 87, 78, 67 | 0.11, 0.24, 0.37 |
| moved by 1, 3 points | 83, 68 | 0.3, 0.8 |
| 24, 10, 5 steps for each colour | 87, 69, 36 | 0.3, 0.7, 1.4 |
| noise that stays, 4, 8, 16 | 90, 83, 70 | 0.02, 0.04, 0.07 |
| new noise in each frame, 2, 4, 8 | 94, 90, 82 | 0.09, 0.19, 0.38 |
| jumping by 1, 2, 4 points | 93, 90, 85 | 0.5, 0.9, 1.8 |
| screen brighter by 1, 3 steps every third frame | 90, 79 | 0.5, 1.4 |
| 10%, 40% less light | 79, 40 | 0.02, 0.04 |
| 1, 4 frames late | 79, 69 | 1.1, 1.7 |

- the order is right in every row, near and at the desk, and in every clip but one: on frozen film being four frames late flickers no more than being one late, as it should be.
- 80, 120, 200 columns: `mosaic0` 78, 82, 86 on `hero-ember` and 65, 71, 76 on `face-trio-lamp`. right.
- six clips at 120 columns: the old look gets -72 to 1, `mosaic0` 71 to 95, and `ideal` is above every painter. right.
- `still` drops to 56 on `dark-hall-walk`, where `mosaic0` gets 72, with more flicker too. the strip shows why: the camera moves, and faces and floor smear into blocks. right.
- on frozen film with noise, flicker puts the painters in the order you see in a strip.

where they don't agree with eyes, or with others:

- **sharpening.** `eye` draws mouths and pupils crisper than the film would be at that size. faces read better for it. likeness charges for it, so `eye` and `mosaic0` tie or `eye` is a point behind. vmaf puts `eye` 7 to 14 points ahead. for this question, look at a sheet.
- **blurring a mosaic** by one point raises likeness by half a point. that is right: false edges go away, as in the famous blurred mosaic of lincoln. vmaf takes 6 points off. by two points it is worse again.
- **an even change of light** costs likeness a lot (10% less light: 21 points), and side by side you'd see it. alone you wouldn't.
- **flicker of late frames** gets large numbers (`play`). they rank, but 5 isn't five times 1.
- likeness doesn't know what a face is. one wrong eye costs as much as a wrong stone.
- a second way to measure structure (visual information fidelity at five sizes) put everything in the same order, so it was left out.
- differences under about 1 point of likeness or 0.03 of flicker mean nothing.

`-outside` adds vmaf and xpsnr. neither was made for mosaics.

numbers from before the decoding fix (24 dec, "decode without ffmpeg's shortcuts") can't be compared with later ones.

## what a viewer saw

`play` copies the clip, draws a frame counter along its bottom and a quarter second of white before it, starts the program in a pty, and reads the counter back off the emulated screen. so it knows which frame was up at any moment from the bytes alone, whatever the player does inside.

- `-term ghostty|xterm.js|apple|mute` answers questions as that terminal would and sets its environment. `play` also says when the program uses characters that terminal doesn't have.
- `-rate 1500` reads no more than 1500 kB a second.
- `-bin` takes another build of mojify, `-args` more arguments for it. sound is off without `-sound`.
- `-save x.cast.gz` keeps the bytes, `-from x.cast.gz` scores them again without running anything.

it prints frames shown and lost, the gaps between them, how late they came, bytes a frame, sequences no terminal understands, and both scores twice: by the clock on the wall, and as if every frame had been on time. the difference is what lateness costs. the scores leave the counter out.

"late" is counted from the most punctual tenth of the frames, because nobody says when frame 0 was due. a player that is always late by the same amount looks punctual.

the file is an [asciicast 2](https://docs.asciinema.org/manual/asciicast/v2/), so `asciinema play` shows it: a line of json with the size, then `[seconds, "o", text]` for what the program sent and `[seconds, "i", text]` for what was answered or typed. chunks end between characters. `mojify_lab` in the first line holds what the lab needs to score it.

## what our pixels are worth

**ghostty.** shapes are drawn with ghostty 1.4's own arithmetic and tested against its own reference pictures (24 sheets, cells of 9x17, 11x21, 12x24 and 18x36): blocks, sextants, octants, wedges, shades, braille and straight lines are the same in every pixel. rounded corners differ by at most 32 of 255 in single pixels, cell diagonals by 16. letters stand on ghostty's baseline at its size, but we fill the outlines ourselves and macos has its own way, so expect small differences in their edges. ghostty lets `╱╲╳` stick out of the cell by a pixel, we cut them off. nobody has held this against a real ghostty window yet: that is what `check-real-terminal.sh` is for.

**xterm.js** (vs code, cursor), compared pixel by pixel in a browser, webgl, two pixels a point, menlo at 13, 14 and 15. "beta" is 6.1.0-beta.340, the kind vs code ships.

| | 6.0.0 | beta | whose |
| --- | --- | --- | --- |
| whole frame by the painter of the day with `-shapes quadrants`, 3,120 cells | | the same in every pixel, with contrast 1 and 4.5 | |
| halves, eighths, quadrants, cells of 16x32 | same | same | |
| the same, cells of 15x30 or 18x36 | | edges up to 2% off | theirs: softened edges where a cell doesn't divide evenly, ghostty rounds |
| 24 bit and 256 colours | same | same | |
| the first 16 colours | differ | differ | the theme's. don't paint with them |
| shades `░▒▓` | dots, darker | dots, same light | theirs: a pattern, ghostty is even |
| sextants | boxes | 5% off | theirs: softened edges at the thirds |
| wedges | boxes | 0.1% off | rounding |
| octants | boxes | boxes | theirs: it has none |
| braille | small round dots from a font | small round dots | theirs, ghostty's are square |
| lines | thicker | thicker | theirs |
| letters | same place, 5% heavier | same place, 5% heavier | theirs: chrome thickens letters on a mac, ghostty doesn't unless told |
| bold | a pixel higher at 14 | a pixel higher at 14 | theirs |

- `-contrast 4.5` does what vs code does by default to every character outside U+2500-259F: it moves the colour away from its background. inside the shapes our colours are then the same as theirs, all of them. it wrecks sextants (18% off the picture you painted), and braille by the same rule.
- `-fontpx 28` draws letters at a size of their own, as xterm.js does. without it they fill the cell's width.
- the emulator was checked too: 44 frames of the new player's changes-only output end in the same picture in xterm.js and in ours.

to do it again, in any empty folder:

```bash
bun add @xterm/xterm@beta @xterm/addon-webgl@beta
mojify-lab card card.ans
bun REPO/packages/core/cmd/mojify-lab/xterm/server.ts     # open the address it prints; &contrast=4.5 for vs code
mojify-lab against -fontpx 28 card.ans card.png difference.png
```

**apple terminal, windows terminal, kitty, wezterm and the rest** weren't looked at. the answers `-term apple` gives come from other people's reports.

## check your own terminal

```bash
bash scripts/check-real-terminal.sh          # look at the card here and at ours beside it
bash scripts/check-real-terminal.sh --shot   # click the window, get numbers (mac)
```

the window has to be 120x34 or larger. it changes no settings and leaves nothing behind. `--shot` needs macos to allow screen recording for the terminal, and asks. if something differs, it goes in the tables above.

## don't trust it for

- **speed.** a second of film at 200 columns takes about 6 seconds to score for one painter, on a mac with a load of 28. the `ms` columns are of this machine at that moment. processor time is steadier than the clock, neither is what a player gets. `play` prints the machine's load; on a busy one, late frames may be somebody else's fault.
- **the display.** colours are plain srgb. ghostty blends in display p3 on a mac, and a real screen has brightness, reflections and a refresh rate.
- **motion as such.** scores compare a frame with its frame. they don't know what following a moving thing with your eyes does.
- **letters joined with accents, right-to-left text, ligatures.** not done.
