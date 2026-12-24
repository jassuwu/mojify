# What terminals can draw

Mojify draws with plain ASCII, and shades for `blocks` ([0034](adr/0034-the-first-look-is-the-default.md)), so of all this it uses the colours, synchronized output and the size of a cell. The shapes were for a look that is gone. The code is `packages/core/internal/termcaps`; this page is the evidence behind its table.

Most of it was read from source code in December 2026, not seen on a screen. [Not verified](#not-verified) lists the weak spots.

## What Mojify picks

| Terminal | Cells | Colours | Watch out for |
| --- | --- | --- | --- |
| Ghostty 1.2+ | octants | truecolor | 1.1.1 to 1.1.3 draw octants badly aligned, so they get sextants |
| kitty 0.40+ | octants | truecolor | the six outside pieces only from 0.47; sextants from 0.19 |
| WezTerm nightly (2025-02-10+) | octants | truecolor | |
| WezTerm stable (20240203) | sextants | truecolor | no wedges, no octants |
| foot 1.20.1+ | octants | truecolor | 1.20.0 crashes on sextants; never draws the six outside pieces |
| VTE 0.78+ (GNOME Terminal, Ptyxis) | octants | truecolor | no synchronized output; braille comes from the font |
| VTE 0.74 to 0.77 | sextants | truecolor | same |
| Rio 0.5+ | octants | truecolor | no wedges |
| iTerm2 3.7+ | sextants | truecolor | shades come from the font; reports the cell in points, not pixels |
| iTerm2 before 3.7 | quadrants | truecolor | |
| Alacritty 0.13.2+ | sextants | truecolor | no wedges, no braille |
| Konsole 22.04+ | sextants | truecolor | synchronized output only from 26.04 |
| Contour 0.3.12+ | sextants | truecolor | |
| Windows Terminal (WSL) | quadrants | truecolor | 1.25+ draws sextants but won't say its version: `MOJIFY_CELLS=sextants` |
| VS Code, Cursor | quadrants | truecolor | recolours every other character with low contrast |
| Warp | quadrants | truecolor | ▚ and ▞ come from the font |
| Apple Terminal | quadrants | truecolor if it sets `COLORTERM`, else 256 | blocks come from the font, so rows may show gaps |
| Linux console | half blocks | 16 | |
| tmux 3.2+ | whatever the terminal outside draws | truecolor if tmux has the `RGB` feature, else 256 | see [tmux](#tmux) |
| screen, mosh | quadrants | 256 | neither says what is outside |
| Unknown, UTF-8, truecolor | quadrants | truecolor | |
| Unknown, UTF-8 | half blocks | what `TERM` says | |
| `TERM=dumb`, no UTF-8 | ascii | none / what `TERM` says | |

When in doubt, the answer is the smaller set. One row of tofu costs more than a softer picture.

`MOJIFY_CELLS` (`octants`, `sextants`, `quadrants`, `half`, `ascii`), `MOJIFY_COLORS` (`truecolor`, `256`, `16`, `none`) and `NO_COLOR` override all of it. To see the answer and the reasons for it:

```bash
go run ./packages/core/internal/termcaps/cmd/capsdump
```

## The characters

| Group | Code points | Grid | Patterns |
| --- | --- | --- | --- |
| Half and eighth blocks | U+2580-2590, 2594-2595 | | |
| Shades | U+2591-2593 | | |
| Quadrants | U+2596-259F | 2×2 | 16 with the half blocks |
| Sextants | U+1FB00-1FB3B | 2×3 | 60, plus space, █, ▌, ▐ |
| Wedges | U+1FB3C-1FB6F | | smooth diagonals |
| Bars | U+1FB70-1FB8B | | single eighths, upper and right blocks |
| Braille | U+2800-28FF | 2×4 dots | 256 |
| Octants | U+1CD00-1CDE5 | 2×4 | 230 |
| Separated quadrants, sextants | U+1CC21-1CC2F, 1CE51-1CE8F | | gaps by design, no use for pictures |

Sextants, wedges and bars came with Unicode 13, octants and the separated blocks with Unicode 16 ([UnicodeData 16.0][ucd]).

The other 26 of the 256 octant patterns already had code points elsewhere. Most are quadrants, half blocks and other characters everyone draws. Six are not, and foot and kitty before 0.47 draw the octant block but not all of these. Swap foreground and background and an ordinary octant gives the same cell:

| Piece | Dots | Same picture, colours swapped |
| --- | --- | --- |
| U+1CEA8 | 1 | U+1CDE5 |
| U+1CEAB | 2 | U+1CDE4 |
| U+1CEA3 | 7 | U+1CDAB |
| U+1CEA0 | 8 | U+1CD70 |
| U+1FBE6 | 3, 5 | U+1CDD6 |
| U+1FBE7 | 4, 6 | U+1CDC2 |

The upper quarter and upper three quarters (U+1FB82, U+1FB85) work the same way: swap colours and use ▆ (U+2586) and ▂ (U+2582).

`Caps.Draws(r)` says whether a given character is safe. `OctantQuarters` is the flag for the six.

## Who draws what

"Self-drawn" means the terminal computes the shape from the cell size, so neighbours meet exactly. "Font" means it depends on what is installed: no octants or sextants in most fonts, and seams where glyph and cell differ.

- **Ghostty 1.4.0**: [self-drawn][gh-sprite] box lines, blocks, shades, braille, all of U+1FB00-1FBEF, octants, the six outside pieces, separated blocks. Octants first shipped in 1.1.1; [1.2.0][gh-12] rewrote the drawing and fixed their alignment, which is why the threshold is 1.2.
- **kitty 0.51.1**: [self-drawn][kitty-dec] everything above. [Changelog][kitty-log]: octants in 0.40.0, the last four outside pieces and separated blocks in 0.47.0.
- **WezTerm**: [customglyph.rs][wez-glyph], on unless [`custom_block_glyphs`][wez-cbg] is off. Sextants and braille since 20210814. Wedges and octants are only in the nightlies; the last stable, 20240203, has neither ([changelog][wez-log]).
- **iTerm2 3.7.10**: [self-drawn][iterm-box] box lines, blocks, quadrants, and sextants from 3.7.0 (absent in [3.6.6][iterm-366]). Shades, wedges, braille and octants come from the font.
- **Alacritty 0.17.0**: [builtin_font.rs][ala-font] has U+2500-259F, sextants and U+1FB82-1FB8B. [Sextants came in 0.13.2][ala-log].
- **foot 1.28.0**: [box-drawing.c][foot-box]. Per the [changelog][foot-log], sextants in 1.8, wedges in 1.9, octants in 1.20.0. The same 1.20.0 crashes on any of U+1FB00-1FB9B; 1.20.1 fixed it. Mojify never prints a sextant or an octant to find out whether foot has them.
- **VTE 0.85**: [minifont.cc][vte-font] draws blocks, sextants, wedges, octants and the six pieces. Sextants are in 0.74, octants in 0.78 but not 0.76. Braille is not in it.
- **Konsole 26.12**: [LineBlockCharacters.h][kon-box] has U+2500-259F, braille and U+1FB00-1FB8B. The last range is in [22.04][kon-2204] and not in 21.12; braille is in 24.12 and not in 23.08. No octants.
- **Contour 0.8.0**: [BoxDrawingRenderer.cpp][con-box] has blocks, sextants, wedges and braille. No octants.
- **Rio 0.5.32**: [legacy.rs][rio-leg] has sextants, octants and all six pieces. No wedges.
- **Warp**: [its renderer][warp-grid] draws half and eighth blocks, shades and all quadrants except ▚ and ▞. No sextants or octants.
- **Windows Terminal 1.26**: [BuiltinGlyphs.cpp][wt-glyph] has box lines and blocks since 1.21, U+1FB00-1FB94 since 1.25. No octants.
- **VS Code, Cursor**: xterm.js draws [its own glyphs][xt-glyph] only with the GPU renderer. Version 6.0 has blocks and U+1FB70-1FB8B; the 6.1 betas add sextants, wedges and braille. No octants.
- **Apple Terminal 2.15 (macOS 27)**: draws nothing itself as far as can be told. No font that ships with macOS 27 has sextants, wedges, bars or octants: CoreText falls back to LastResort, which is the tofu box. At 12 pt, SF Mono and Menlo blocks are about 12 pt tall in a 14.3 pt row. [Textual's FAQ][textual] describes the visible result.
- **Linux console**: the built-in font maps [cp437][linux-cp437], which has ░▒▓█▄▌▐▀ and box lines. No quadrants, no eighths. A distribution may load another font.

## Colours

`COLORTERM=truecolor` is a promise from the environment, and ssh and sudo usually drop it. So Mojify sets a 24-bit colour, asks for it back with DECRQSS, and believes the echo.

- Ghostty, kitty, iTerm2, foot, VTE and Windows Terminal give the colour back.
- WezTerm and tmux refuse the question, xterm.js always answers "no attributes", and Alacritty and Apple Terminal say nothing. For those the name decides, and for Apple Terminal `COLORTERM` does.
- XTGETTCAP `RGB` would cover WezTerm too. It isn't sent: the name already settles that case, and it is the query most likely to end up as text on a terminal that doesn't know it.
- Apple Terminal sets `COLORTERM=truecolor` on macOS 27. [24-bit colour arrived with macOS 26][apple-26]. Older versions stay at 256.
- The Linux console accepts 24-bit colours and [rounds them][linux-vt] to 16 foregrounds and 8 backgrounds.
- mosh passes 24-bit colour since 1.4.0. Older ones garble it and there is no way to ask, so mosh gets 256.

### Terminals that change colours

- **VS Code and Cursor** ship with [`minimumContrastRatio` 4.5][vsc-conf]. The foreground is changed whenever it is too close to the background, which in a picture is most of the time. [Only U+2500-259F and powerline symbols are exempt][xt-exempt]. That, more than missing glyphs, is why these two stay at quadrants. `Caps.Recolors` is set, and `letters` picks its colours so that there is nothing to change.
- **Ghostty**'s `minimum-contrast` defaults to 1, which is off, and [skips blocks, sextants and octants][gh-contrast] anyway. `alpha-blending` defaults to `native` on macOS and `linear-corrected` elsewhere; blocks have hard edges, so only shades and text care.
- **iTerm2**'s minimum contrast is off by default. The Metal renderer exempts blocks and sextants, the older one doesn't.
- **WezTerm** ([`text_min_contrast_ratio`][wez-con], nightly) and **kitty** (`text_fg_override_threshold`) are off by default.
- **Windows Terminal** has [`adjustIndistinguishableColors`][wt-adjust].

Shades (░▒▓) are 25, 50 and 75 % coverage in the self-drawing terminals, but the blending differs: gamma-space in most, linear where it is configured. Don't use them where the exact colour matters.

## Questions and answers

Everything goes out in one write, and DA1 comes last. Everyone answers DA1, so its answer means nothing else is coming. The cost is one round trip.

| | XTVERSION | DECRQSS colour | Sync (2026) | Cell size | REP |
| --- | --- | --- | --- | --- | --- |
| Ghostty | `ghostty 1.4.0` | yes | yes | yes | yes |
| kitty | `kitty(0.51.1)` | yes | yes | yes | yes |
| WezTerm | `WezTerm 2024…` | refused | yes | yes | yes |
| iTerm2 | `iTerm2 3.7.10` | yes | yes | in points | yes |
| foot | `foot(1.28.0)` | yes | yes | yes | yes |
| VTE | `VTE(8500)` | yes | no | yes | yes |
| Konsole | `Konsole 26.12.0` | | 26.04+ | yes | yes |
| Contour | `contour 0.8.0` | yes | yes | yes | yes |
| Alacritty | silent | silent | 0.13+ | text area only | yes |
| xterm.js | 6.1 betas only | always `0m` | 6.0+ | if the app allows it, VS Code does | yes |
| Windows Terminal | silent | yes | 1.24+ | always 10×20 | yes |
| Warp | `Warp(…)` | | | | |
| Apple Terminal | silent | silent | no | | |
| tmux | `tmux 3.8a` | refused | 3.7+ | 3.4+ | yes |
| mosh | silent | silent | no | no | no |
| Linux console | silent | silent | no | no | no |

An empty cell was not checked. Mojify doesn't need this table for sync, REP or cell size, because it asks. Where the cell size comes in points or is made up (Windows Terminal [answers as a VT340][wt-sixel]), the ratio is still usable and the pixel count isn't. VTE knows mode 2026 but [only as unimplemented][vte-modes].

Those without XTVERSION are recognised by DA1 and DA2: tmux `84;…`, screen `83;…`, Windows Terminal `0;10;1`, Alacritty `0;<version>;1`, mosh `1;10;0` with a bare `62` for DA1. Ghostty has the same DA2 as mosh but also has a name.

## Widths

Octants, sextants and wedges are East Asian Width neutral, so they are one cell wide ([EastAsianWidth 16.0][eaw]). The older blocks U+2580-258F and 2592-2595 are *ambiguous*, and a terminal set to wide ambiguous characters gives them two cells.

A wrong width shifts the rest of the row. A multiplexer that doesn't know a character may drop it. So Mojify prints ▀, 🎬, a sextant and an octant, concealed and on the alternate screen, and asks where the cursor went.

- **tmux** gives unknown characters one cell, so octants survive even where its utf8proc is older than [2.10][utf8proc], the first with Unicode 16. New emoji such as U+1FAE9 are one cell before 2.10 and two after.
- **mosh** asks the C library of the server, and [drops what `wcwidth` calls -1][mosh-term]. On macOS 27 that is every octant. Sextants pass.
- **Emoji** newer than the terminal's Unicode tables are where widths disagree most. Stick to those from Unicode 9 to 13 in anything that has to line up.

## tmux

tmux always sets `COLORTERM=truecolor` inside, whether or not it can pass it on. Without the `RGB` feature it rounds every colour to 256. Mojify asks the server which terminal is attached and which features it has:

```bash
tmux display-message -p '#{client_termtype} #{client_termname} #{client_termfeatures}'
```

Whatever tmux says about the terminal's name, Mojify goes by the `RGB` in that list. tmux knows by itself that some terminals have it. Apple Terminal doesn't say who it is, so there tmux has to be told. If `RGB` is missing on a terminal that has truecolor, add this to `tmux.conf`, with the `TERM` from outside tmux, and start tmux again:

```
set -as terminal-features ',xterm-256color:RGB'
```

`mojify doctor` prints that line with the right `TERM`. The older `set -as terminal-overrides ',xterm-256color:Tc'` works too, and is the only way before tmux 3.2. On a terminal without truecolor, such as Apple Terminal before macOS 26, leave both out: the colours would be wrong.

A tmux inside a tmux always lists `RGB`, whether or not the outer one can pass it on. There Mojify stays at 256 colours unless `MOJIFY_COLORS=truecolor` says otherwise.

If tmux prints `_` for every block, it thinks the terminal has no UTF-8. Start it with `tmux -u`.

A session can be attached to two terminals at once. Mojify goes by the one tmux names, and the other may show boxes.

## Not verified

- No picture was looked at in a real terminal window for this page. The probe was run against tmux 3.8a, a pseudo-terminal and scripted fakes.
- Apple Terminal's seams come from font metrics. Whether macOS 26 sets `COLORTERM` is unknown; if it doesn't, it gets 256 colours.
- Rio 0.2 to 0.4 may draw some octants. They get quadrants.
- screen 4.x was not checked with characters above U+FFFF. Only 5.0 was read.
- mosh was read, not run.
- Warp's default for contrast adjustment was read from source and looks limited to named colours.
- Cursor is assumed to behave like the VS Code it is built on.

[ucd]: https://www.unicode.org/Public/16.0.0/ucd/UnicodeData.txt
[eaw]: https://www.unicode.org/Public/16.0.0/ucd/EastAsianWidth.txt
[gh-sprite]: https://github.com/ghostty-org/ghostty/tree/v1.4.0/src/font/sprite/draw
[gh-12]: https://ghostty.org/docs/install/release-notes/1-2-0
[gh-contrast]: https://github.com/ghostty-org/ghostty/blob/v1.4.0/src/renderer/cell.zig#L292
[kitty-dec]: https://github.com/kovidgoyal/kitty/blob/v0.51.1/kitty/decorations.c
[kitty-log]: https://github.com/kovidgoyal/kitty/blob/v0.51.1/docs/changelog.rst
[wez-glyph]: https://github.com/wezterm/wezterm/blob/87907d7/wezterm-gui/src/customglyph.rs
[wez-cbg]: https://github.com/wezterm/wezterm/blob/87907d7/docs/config/lua/config/custom_block_glyphs.md
[wez-log]: https://github.com/wezterm/wezterm/blob/87907d7/docs/changelog.md
[wez-con]: https://github.com/wezterm/wezterm/blob/87907d7/docs/config/lua/config/text_min_contrast_ratio.md
[iterm-box]: https://github.com/gnachman/iTerm2/blob/156c65f/sources/Drawing/iTermBoxDrawingBezierCurveFactory.m
[iterm-366]: https://github.com/gnachman/iTerm2/blob/v3.6.6/sources/iTermBoxDrawingBezierCurveFactory.m
[ala-font]: https://github.com/alacritty/alacritty/blob/v0.17.0/alacritty/src/renderer/text/builtin_font.rs
[ala-log]: https://github.com/alacritty/alacritty/blob/v0.17.0/CHANGELOG.md
[foot-box]: https://github.com/DanteAlighierin/foot/blob/1.28.0/box-drawing.c
[foot-log]: https://github.com/DanteAlighierin/foot/blob/1.28.0/CHANGELOG.md
[vte-font]: https://github.com/GNOME/vte/blob/392b1a7/src/minifont.cc
[vte-modes]: https://github.com/GNOME/vte/blob/392b1a7/src/modes.py#L1050
[kon-box]: https://invent.kde.org/utilities/konsole/-/blob/v26.12.0/src/characters/LineBlockCharacters.h
[kon-2204]: https://invent.kde.org/utilities/konsole/-/blob/v22.04.0/src/characters/LineBlockCharacters.h
[con-box]: https://github.com/contour-terminal/contour/blob/v0.8.0.9335/src/vtrasterizer/BoxDrawingRenderer.cpp
[rio-leg]: https://github.com/raphamorim/rio/blob/v0.5.32/sugarloaf/src/sprite/legacy.rs
[warp-grid]: https://github.com/warpdotdev/warp/blob/8d8c6aa/app/src/terminal/grid_renderer.rs
[wt-glyph]: https://github.com/microsoft/terminal/blob/v1.26.3552.0/src/renderer/atlas/BuiltinGlyphs.cpp
[wt-sixel]: https://github.com/microsoft/terminal/blob/v1.26.3552.0/src/terminal/adapter/SixelParser.cpp#L20
[wt-adjust]: https://github.com/MicrosoftDocs/terminal/blob/main/TerminalDocs/customize-settings/profile-appearance.md
[xt-glyph]: https://github.com/xtermjs/xterm.js/blob/196f7bc/addons/addon-webgl/src/customGlyphs/CustomGlyphDefinitions.ts
[xt-exempt]: https://github.com/xtermjs/xterm.js/blob/196f7bc/src/browser/renderer/shared/RendererUtils.ts#L64
[vsc-conf]: https://github.com/microsoft/vscode/blob/1.112.0/src/vs/workbench/contrib/terminal/common/terminalConfiguration.ts
[textual]: https://github.com/Textualize/textual/blob/main/questions/why-looks-bad-on-macos.question.md
[apple-26]: https://www.macrumors.com/2025/06/16/apples-terminal-app-macos-tahoe/
[linux-cp437]: https://github.com/torvalds/linux/blob/e6b0eb4/drivers/tty/vt/cp437.uni
[linux-vt]: https://github.com/torvalds/linux/blob/e6b0eb4/drivers/tty/vt/vt.c#L1768
[mosh-term]: https://github.com/mobile-shell/mosh/blob/decd9b7/src/terminal/terminal.cc#L68
[utf8proc]: https://github.com/JuliaStrings/utf8proc/blob/v2.12.0/NEWS.md
