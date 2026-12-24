# Play against the sound and the terminal

`mojify play` used to paint every frame, queue it, and write it when its time came by the wall clock. Sound ran beside it on its own. With two colours in every cell a frame is up to 400 KB, more than many terminals draw in a 24th of a second, and then everything drifts. Playback is now a loop that listens in two directions.

**Sound leads.** `ffplay -stats` says about thirty times a second where it is, and the picture's clock follows that, smoothed. Without sound the clock is the machine's. `ffmpeg` cuts the sound and pipes it to `ffplay`, so that it starts exactly where asked. Pausing ends `ffplay` and has a new one waiting: stopped with a signal, it later swallows as much sound as it slept through.

**The terminal is asked.** Every frame ends with `CSI 5 n`, which any terminal answers once it has got that far. At most two frames are on their way (more over a long line), so a key is never stuck behind a second of old picture. The time a terminal takes for a byte decides what it gets. First cells may differ a little, then more, before they're sent again. Then fewer frames are sent, evenly, down to 12 a second. Then the picture gets smaller, and only then come fewer than 12. (Since [0033](0033-the-first-minute.md) it is painted in bigger blocks before it gets smaller.) It comes back the same way, more slowly each time it was wrong. A terminal that never answers is judged by how long it takes to accept a frame. `tmux` answers for the terminal behind it, so it's also asked how much it had to throw away. It gets no synchronized updates: for each one it draws the whole pane again, 840 KB at 200x56. And a frame there never gets more than 8 bytes a cell: that is what `tmux` holds for its terminal before it drops everything and stutters.

**Late frames are dropped before they are painted**, because painters remember what they drew.

**The screen always comes back.** A small shell waits beside mojify. If mojify dies without a word, it restores the terminal and ends the sound.

This replaces 0012, 0013 and 0014: resizing, seeking, zooming and changing the recipe all work while playing.

What it costs: sound comes back a moment after a pause (0.2 to 0.3 s here, more on a busy machine), because a sound player has to start.

`ffmpeg` decodes in software. The machine's decoder halves the processor time but takes 0.3 to 0.7 s longer to give its first pictures (M4, 720p to 4K), and that is felt at every start and seek.
