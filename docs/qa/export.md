# Export QA

Export QA uses generated clips and a generated still image for a repeatable smoke test across Mojify's curated output formats and ignored real clips under `dist/` for optional source-audio verification.

Platform URL export is covered by the cross-command checklist in `docs/qa/platform-media-input.md`.

## Supported Formats

`mojify export SOURCE OUTPUT` selects the output behavior from the `OUTPUT` extension:

- Video: `.mp4`, `.webm`, `.mov`
- Animated visual: `.gif`, `.apng`
- Still image: `.png`, `.jpg`, `.jpeg`
- Single-frame text: `.txt`, `.ansi`

Local still-image sources are supported for `.png`, `.jpg`, and `.jpeg` inputs. Still sources have no timeline, so they export only to single-frame outputs: `.png`, `.jpg`, `.jpeg`, `.txt`, and `.ansi`.

`.gif`, `.apng` and animated `.webp` sources export like films without sound. Direct HTTP image URLs remain deferred.

`.webp` is intentionally deferred. WebP is ambiguous in Mojify's extension-routed export contract because the same extension can represent a still image or an animated visual, and WebP encoding is not guaranteed by the current FFmpeg runtime dependency. Users who need WebP should export PNG, GIF, APNG, or MP4 and convert externally for now.

For timeline sources, `--at <timestamp>` is valid for every supported export format. Accepted timestamp examples include `10`, `10s`, `1:23`, and `01:02:03.250`.

`--duration <duration>` is valid only for time-based exports: `.mp4`, `.webm`, `.mov`, `.gif`, and `.apng`. It is invalid for single-frame outputs: `.png`, `.jpg`, `.jpeg`, `.txt`, and `.ansi`.

Still-image sources reject both `--at` and `--duration` because there is no source timeline to seek or trim.

Text exports are single rendered Mojify character frames. `.txt` writes plain text, and `.ansi` writes a colored ANSI frame. For media and image outputs, `--width` means output pixels. For text outputs, `--width` means character columns.

Without `--width` and `--fps`, videos and pictures are as wide as the film at the film's rate, but at most 1280 pixels and at least 960 (120 characters). `.gif` is 960 wide, at 10 to 15 frames a second (every second frame of a film at 24). What is made larger than the film stops at 1920 high, and a `.gif` at 864. Text is as wide as the terminal, or 80 columns.

## Canonical Smoke

```bash
bun run qa:clips
bun run build
bun run qa:export
```

Expected generated output:

- `dist/qa/export/low-motion-bars-export.mp4`
- `dist/qa/export/low-motion-bars-export.webm`
- `dist/qa/export/low-motion-bars-export.mov`
- `dist/qa/export/low-motion-bars-export.gif`
- `dist/qa/export/low-motion-bars-export.apng`
- `dist/qa/export/low-motion-bars-frame.png`
- `dist/qa/export/low-motion-bars-frame.jpg`
- `dist/qa/export/low-motion-bars-frame.jpeg`
- `dist/qa/export/low-motion-bars-frame.txt`
- `dist/qa/export/low-motion-bars-frame.ansi`
- `dist/qa/export/still-source-output.png`
- `dist/qa/export/still-source-output.jpg`
- `dist/qa/export/still-source-output.jpeg`
- `dist/qa/export/still-source-output.txt`
- `dist/qa/export/still-source-output.ansi`
- `dist/qa/export/recipe-default.png`
- `dist/qa/export/recipe-default.ansi`
- `dist/qa/export/recipe-mono.png`
- `dist/qa/export/recipe-mono.ansi`
- `dist/qa/export/recipe-ascii.png`
- `dist/qa/export/recipe-ascii.ansi`
- `dist/qa/export/recipe-blocks.png`
- `dist/qa/export/recipe-blocks.ansi`
- `dist/qa/export/recipe-blocks-video.mp4`
- `ffprobe` reports a video or image stream for the synthetic media/image exports.
- The exported synthetic media/image streams have width `320`.
- The exported synthetic text files are non-empty.
- The exported still-source image streams have width `320`.
- The exported still-source text files are non-empty.
- Recipe preset matrix exports still-source `.png` and `.ansi` outputs for `default`, `mono`, `ascii`, and `blocks`.
- Recipe preset image outputs have width `320`.
- Recipe preset ANSI outputs are non-empty.
- `default` and `blocks` ANSI outputs emit foreground color escapes, while `mono` and `ascii` ANSI outputs do not.
- Time-based recipe export writes `recipe-blocks-video.mp4` with width `320`.
- Unsupported `.webp` output is rejected.
- `--duration` is rejected for single-frame outputs.
- Still-source export rejects `--at`, `--duration`, and time-based output such as `.mp4`.

If a top-level `dist/` media file with an audio stream is present, `bun run qa:export` also writes:

- `dist/qa/export/real-sample-export.mp4`
- `dist/qa/export/real-sample-export.webm`
- `dist/qa/export/real-sample-export.mov`
- `ffprobe` reports an audio stream in those exported video files.

## Throughput QA

Use export stats to compare the current branch against the previous `main` baseline with the same source, output width, terminal, and machine load.

```bash
bun run qa:clips
bun run build
time ./bin/mojify export --overwrite --stats=all --width 320 --duration 2s dist/qa/low-motion-bars.mp4 dist/qa/export/low-motion-bars-export.mp4
```

Record ignored local notes under `dist/qa/export-throughput-after.md` when comparing a branch. Include:

- source file
- output width
- worker count from `--stats`
- elapsed wall-clock time from `time`
- the `--stats=all` summary
- whether exported media/image/text QA still passes

## Manual Synthetic Smoke

```bash
mkdir -p dist/qa/export
./bin/mojify export --overwrite --width 320 dist/qa/low-motion-bars.mp4 dist/qa/export/low-motion-bars-export.mp4
./bin/mojify export --overwrite --width 320 --at 0s --duration 2s dist/qa/low-motion-bars.mp4 dist/qa/export/low-motion-bars-export.gif
./bin/mojify export --overwrite --width 320 --at 0s dist/qa/low-motion-bars.mp4 dist/qa/export/low-motion-bars-frame.png
./bin/mojify export --overwrite --width 80 --at 0s dist/qa/low-motion-bars.mp4 dist/qa/export/low-motion-bars-frame.ansi
./bin/mojify export --overwrite --width 320 dist/qa/still-source.png dist/qa/export/still-source-output.png
./bin/mojify export --overwrite --width 80 dist/qa/still-source.png dist/qa/export/still-source-output.ansi
ffprobe -hide_banner -v error \
  -select_streams v:0 \
  -show_entries stream=codec_name,width,height,avg_frame_rate,duration \
  -of default=noprint_wrappers=1 \
  dist/qa/export/low-motion-bars-export.mp4
```

Expected progress output:

- Interactive stderr updates one progress line while rendering frames.
- Known-total time-based exports show how far they are: `out.mp4, 320x180: 50%`.
- When all frames are drawn and the encoder still has work: `out.mp4, 320x180: all 240 frames drawn, now the file`.
- Export ends with one line that says what was made: `out.mp4, 320x180, 8 s, 1.2 MB`.
- A failed or interrupted export leaves no half file behind.
- No ETA or time-remaining text is printed.

## Optional Real Sample Audio QA

Use an ignored real local media file under `dist/` that has source audio:

```bash
REAL_SAMPLE="dist/<real-sample-with-audio>.webm"
mkdir -p dist/qa/export
for ext in mp4 webm mov; do
  ./bin/mojify export --overwrite --width 320 --duration 2s "$REAL_SAMPLE" "dist/qa/export/real-sample-export.${ext}"
  ffprobe -hide_banner -v error \
    -select_streams a:0 \
    -show_entries stream=codec_name,sample_rate,channels,duration \
    -of default=noprint_wrappers=1 \
    "dist/qa/export/real-sample-export.${ext}"
done
```

The audio QA passes when each exported video file contains an audio stream. If the source file has no audio stream, choose a different ignored real sample or skip this optional check.

## QA Matrix

| Format | Output | Selection flags | QA check |
| --- | --- | --- | --- |
| `.mp4` | `low-motion-bars-export.mp4` | full synthetic clip | video stream, width `320` |
| `.webm` | `low-motion-bars-export.webm` | `--at 0s --duration 2s` | video stream, width `320` |
| `.mov` | `low-motion-bars-export.mov` | `--at 0s --duration 2s` | video stream, width `320` |
| `.gif` | `low-motion-bars-export.gif` | `--at 0s --duration 2s` | video stream, width `320` |
| `.apng` | `low-motion-bars-export.apng` | `--at 0s --duration 2s` | video stream, width `320` |
| `.png` | `low-motion-bars-frame.png` | `--at 0s` | image stream, width `320` |
| `.jpg` | `low-motion-bars-frame.jpg` | `--at 0s` | image stream, width `320` |
| `.jpeg` | `low-motion-bars-frame.jpeg` | `--at 0s` | image stream, width `320` |
| `.txt` | `low-motion-bars-frame.txt` | `--at 0s --width 80` | non-empty text |
| `.ansi` | `low-motion-bars-frame.ansi` | `--at 0s --width 80` | non-empty ANSI text |
| `.png` from still source | `still-source-output.png` | no timestamp flags | image stream, width `320` |
| `.jpg` from still source | `still-source-output.jpg` | no timestamp flags | image stream, width `320` |
| `.jpeg` from still source | `still-source-output.jpeg` | no timestamp flags | image stream, width `320` |
| `.txt` from still source | `still-source-output.txt` | `--width 80` only | non-empty text |
| `.ansi` from still source | `still-source-output.ansi` | `--width 80` only | non-empty ANSI text |
| `.png` recipe preset matrix | `recipe-<preset>.png` | still source with `--recipe default`, `mono`, `ascii`, and `blocks` | image stream, width `320` |
| `.ansi` recipe preset matrix | `recipe-<preset>.ansi` | still source with `--recipe default`, `mono`, `ascii`, and `blocks`, `--width 80` | non-empty ANSI text; `default` and `blocks` have foreground color escapes; `mono` and `ascii` have no foreground color escapes |
| `.mp4` recipe smoke | `recipe-blocks-video.mp4` | synthetic source with `--recipe blocks --duration 1s` | video stream, width `320` |
| `.mp4`, `.webm`, `.mov` | `real-sample-export.<ext>` | `--duration 2s` with optional real sample | audio stream present |

## Checklist

- Synthetic export completes without prompting because `--overwrite` is set.
- Synthetic export writes the representative matrix outputs.
- Still-source export writes representative single-frame image and text outputs.
- Recipe preset matrix exports still-source `.png` and `.ansi` outputs for `default`, `mono`, `ascii`, and `blocks`.
- `ffprobe` finds video/image stream `v:0` for media and image outputs.
- The exported media/image width is `320`.
- Text outputs are non-empty single-frame exports.
- Recipe preset image outputs have width `320`.
- Recipe preset ANSI outputs are non-empty.
- `default` and `blocks` ANSI outputs emit foreground color escapes, while `mono` and `ascii` ANSI outputs do not.
- Time-based recipe export writes a width-checked `recipe-blocks-video.mp4`.
- `--at` works for video, animated, still image, and still text outputs from timeline sources.
- `--duration` works for video and animated outputs.
- `--duration` is rejected for still image outputs in automated QA and for all still image/text outputs by parser tests.
- Still-source export rejects `--at` and `--duration`.
- Still-source export rejects time-based outputs such as `.mp4`.
- Local `.png`, `.jpg`, and `.jpeg` still-image sources are accepted by `probe`, `play` and `export`.
- `.webp` remains unsupported in this stage.
- `.gif` and `.apng` sources export to every format. Direct HTTP image URLs remain deferred.
- Optional real-sample export writes `dist/qa/export/real-sample-export.mp4`, `.webm`, and `.mov`.
- Optional real-sample export preserves source audio when the source has audio.
- Known-total export progress never claims to be done before it is.
- Export progress does not print an ETA or time remaining.
- Non-TTY export logs remain sparse and readable.
- `--stats` prints one line, `--stats=all` everything.
- Export stats do not print by default.
- Parallel export preserves ordered video frames and source audio behavior.
- Throughput comparisons use the same source file, width, machine, and terminal conditions.
