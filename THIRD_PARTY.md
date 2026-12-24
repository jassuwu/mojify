# Third-Party Assets

## Mx437 IBM BIOS

Mojify bundles `Mx437_IBM_BIOS.ttf` from The Ultimate Oldschool PC Font Pack by VileR.

- Source: https://int10h.org/oldschool-pc-fonts/
- License: Creative Commons Attribution-ShareAlike 4.0 International
- License URL: https://creativecommons.org/licenses/by-sa/4.0/

The font is used as Mojify's default export font for rasterizing terminal-style character frames into MP4 video frames.

## JetBrains Mono

Mojify bundles `JetBrainsMonoNL-Regular.ttf` from JetBrains Mono v2.304, unchanged.

- Source: https://github.com/JetBrains/JetBrainsMono
- License: SIL Open Font License, Version 1.1, copyright 2020 The JetBrains Mono Project Authors
- License text: `packages/core/internal/exporter/fonts/JetBrainsMono-OFL.txt`

The lab (`packages/core/cmd/mojify-lab`) draws letters with it when it finds no other font. Exports use Mx437 IBM BIOS.

## Ghostty sprite references

`packages/core/internal/glyph/testdata/ghostty` holds reference pictures from Ghostty (`src/font/sprite/testdata`, v1.4.0). They are only used by tests, to check that Mojify knows the exact shapes a terminal draws.

- Source: https://github.com/ghostty-org/ghostty
- License: MIT, copyright (c) 2024 Mitchell Hashimoto, Ghostty contributors (text in that folder)
