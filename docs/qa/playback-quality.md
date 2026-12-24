# Playback Quality QA

Playback quality hardening uses generated synthetic clips as the repeatable baseline and ignored real clips as optional manual references.

Platform URL playback is covered by the cross-command checklist in `docs/qa/platform-media-input.md`.

## Generate Clips

```bash
bun run qa:clips
```

Expected generated files:

- `dist/qa/low-motion-bars.mp4`
- `dist/qa/high-motion-testsrc.mp4`
- `dist/qa/high-contrast-grid.mp4`

## Manual Runs

Run each clip with stats:

```bash
bun run build
./bin/mojify --stats=all dist/qa/low-motion-bars.mp4
./bin/mojify --stats=all dist/qa/high-motion-testsrc.mp4
./bin/mojify --stats=all dist/qa/high-contrast-grid.mp4
```

Optional local real clips can also be run from ignored `dist/`:

```bash
./bin/mojify --stats=all "dist/Call of The Night - Opening ｜ 4K ｜ 60FPS ｜ Creditless ｜ [L96VbQ9ytWk].webm"
./bin/mojify --stats=all "dist/米津玄師  Kenshi Yonezu - IRIS OUT [LmZD-TU96q4].webm"
```

## Playback Audio QA

Use a local ignored real sample with an audio stream, such as `dist/iris.mp4`, for live audio checks.

```bash
bun run build
./bin/mojify probe dist/iris.mp4
./bin/mojify --stats=all dist/iris.mp4
./bin/mojify --no-audio --stats dist/iris.mp4
./bin/mojify --stats=all dist/qa/low-motion-bars.mp4
```

Expected:

- `probe` prints `audio: yes` for the real sample.
- Default playback has audible source audio when `ffplay` and an audio device are available.
- Space pauses and resumes both terminal frames and audio.
- `q` stops terminal playback and audio.
- Ctrl-C restores the terminal and stops audio.
- `--no-audio` plays the same visual content silently.
- Silent generated QA clips do not print audio warnings.
- `--stats=all` reports audio enabled/disabled, source audio presence, whether audio started, and warning count.
- If `ffplay` is unavailable or the audio device cannot open, visual playback continues and one concise audio warning is printed.

## Visual Checklist

For each clip:

- Playback starts in the alternate screen.
- `q` exits and restores the terminal.
- Space pauses and resumes playback.
- Ctrl-C restores the cursor and terminal and ends a shell loop around mojify. `q` goes on to the next film.
- Left/right and up/down seek 5 and 30 seconds, home starts over, and held keys don't pile up. Sound and picture agree afterwards.
- `+`, `-`, `0` zoom with more detail, `h j k l` or shift and the arrows move, `r` and `R` change the recipe. Zoomed in, nothing is ever black that isn't in the film.
- The line of keys shows for three seconds, goes at the first key, comes back on `?`, and fits a window of 20 columns.
- GIFs go round, photos stay and use no processor time while nothing happens.
- Resizing the window redraws at once, leaves nothing behind, and playback goes on.
- Ctrl-Z gives the shell back and `fg` carries on.
- A line with the time and the recipe shows for a moment after a key, then goes away.
- Playback does not show distracting full-screen flashing.
- Playback does not show obvious top-to-bottom repaint waves at normal terminal size.
- Synchronized presentation does not introduce visible stalling, tearing, or delayed frame bursts.
- Frame-diffed presentation does not leave stale characters or stale colors.
- Frame-diffed presentation does not show cursor-positioning artifacts, bottom-row glitches, or visible patch trails.
- In Ghostty, frame-diffed presentation is visibly less distracting than the current `main` baseline at the same terminal size.
- `--stats` prints one line after exit: `24 of 24 fps, 2 frames dropped, 0.4 MB/s`.
- `--stats=all` adds render grid, rendered frames, presented frames, skipped frames, effective FPS, average render time, average present time, and average bytes per frame.
- Default playback starts live audio for source media with audio when `ffplay` and an audio device are available.
- `--no-audio` keeps playback silent.
- Space pauses and resumes both visuals and live audio.
- `q` and Ctrl-C stop live audio.
- Runtime audio warnings are printed after playback exits, not during terminal frame presentation.

## Measuring

`playlab` plays into a terminal of its own that reads as fast, or as slowly, as it's told to:

```sh
go build -o bin/playlab ./packages/core/internal/player/cmd/playlab
bin/playlab -mojify bin/mojify -cols 200 -rows 56 -t 8 dist/iris.mp4
bin/playlab -mojify bin/mojify -speed 200000 -keys '2: ;3: ;4:\x1b[C' -shot dist/shot.png dist/iris.mp4
```

- `frame timing` in the stats: 95% within 20 ms at full speed.
- `picture behind sound`: 95% within 40 ms, also after a pause and a seek.
- On a slow line the lines under `sent at the end` say what was given up and why. At 200 KB/s a 120x40 window should keep its size nearly always, in bigger blocks, and the line at the bottom says `slow line`.

## Notes To Record

Capture these observations when comparing changes:

- Terminal app and version.
- Whether the terminal appears to support synchronized updates.
- Terminal size.
- Clip name.
- Whether repainting is distracting.
- Whether timing feels continuous.
- Stats summary.
- Current `main` baseline commit used for comparison.
- Whether frame-diffed presentation visibly improves Ghostty playback against that baseline.
- Whether full-screen clears or obvious repaint waves remain noticeable.
- Average bytes per frame before and after frame-diffed presentation.
- Whether the source has audio according to `mojify probe`.
- Whether `ffplay` is available on PATH.
- Whether audio started, paused, resumed, and stopped as expected.
- Whether any audio warnings appeared.

## Regression Guardrails

For synchronized presentation, visual QA is the acceptance gate. Metrics are guardrails:

- Effective FPS should not materially regress against the previous `--stats` baseline for the same clip, terminal app, and terminal size.
- Presented frames should not materially regress against the previous `--stats` baseline for the same clip, terminal app, and terminal size.
- If no prior baseline exists for that clip, terminal app, and terminal size, record the current stats as the comparison point and do not claim a metrics improvement.
- Average bytes per frame may increase slightly because synchronized-update markers add terminal control bytes.

For frame-diffed presentation, Ghostty-visible improvement is required:

- Compare against the current `main` baseline at the same Ghostty version and terminal size.
- Low-motion generated clips should show a material average-bytes-per-frame reduction.
- High-motion generated clips may show a smaller byte reduction because more cells genuinely change.
- Effective FPS and presented frames should not materially regress against the current `main` baseline.
- Real ignored `dist/` videos should be included as manual acceptance references.
- Do not call the stage successful if Ghostty playback still looks like full-screen clear/repaint, even when unit tests pass.
