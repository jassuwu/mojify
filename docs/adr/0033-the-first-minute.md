# The first minute

`shapes`, `letters` and `emoji` are gone, and `classic` is `default` again, since [0034](0034-the-first-look-is-the-default.md). The rest holds. `r` goes round `default`, `mono`, `ascii` and `blocks`.

Somebody who had never seen mojify used it and said the picture was excellent and the first minute wasn't. These are the decisions that came of it.

**A file or a link is enough.** `mojify film.mp4` plays it. `mojify play` stays. Whatever isn't a command, looks like a file or a link, and exists, is a film. A mistake gets one line that says what is wrong and what to do; the whole help only comes when asked for. This replaces the "bare mojify shows help" and "playback needs a subcommand" of the first versions.

**GIFs and photos are films too.** ffmpeg says when every frame of a GIF is due, and mojify asks for a rate that all of those times fit. Photos are one frame that stays, and cost nothing while they do.

**Links come in 720 lines.** A terminal 300 columns wide shows 600 dots. The best there is can be 4K and seven times the wait. A link is looked up once, and the download starts from what was found. Playing while it downloads was left out: picture and sound are two addresses that expire, and every seek, zoom and resize opens the source again.

**On a slow line the picture keeps its size.** A cell is one shape and two colours, so 2 x 2 cells that share two colours can draw one cell of a grid half as fine without losing anything of it. At 200x56 and 200 KB/s that costs 0.12 to 0.16 of a full frame's bytes. A picture at 75 % of the size costs 0.17 to 0.20 and looks worse. 3 x 3 costs as much as 2 x 2 at 75 %, and faces lose their eyes. So the order is: coarser colours, fewer frames, blocks of two, fewer still, and then smaller.

**Nothing is black that isn't black in the film.** Zoomed in, ffmpeg decodes a margin around what shows, and a coarse copy of the whole frame lies under it. Unzoomed playback does none of this.

**Ctrl-C kills.** mojify restores the terminal and then dies of the signal, because that is how a shell knows to end the loop around it. `q` is a normal end.

**The size of an export goes by characters.** At first it went by pixels: 480 for a GIF, and never more than the film has. That left 60 letters in a row, or 30 emoji, and a GIF of 320 pixels became a video 40 characters wide. A face needs about 120 characters in a row, and `emoji` 160 because each takes two. So that is what an export gets, however small the film. `--width` still says otherwise.

**A GIF is something you send.** At most 15 frames a second, no dithering, and characters as small as the look can bear: 4 x 8 pixels for `shapes`, 6 x 12 for `letters`, which can just be read at that size, and 5 x 10 for `emoji`. The picture is already made of two colours a cell, so there is little left for dithering to do but crawl. Five seconds of three films, a quiet one, a dark one and a fight, before and after the size went by characters:

| look | before | after |
| --- | --- | --- |
| `shapes` | 480 wide, 1.3, 1.6 and 1.8 MB | the same |
| `letters` | 480 wide, 1.5, 1.6 and 2.2 MB | 720 wide, 3.9, 4.4 and 5.6 MB |
| `emoji` | 480 wide, 1.0, 1.3 and 2.2 MB | 800 wide, 3.7, 4.8 and 6.8 MB |
| `blocks` | 480 wide, 0.4, 0.3 and 0.4 MB | 960 wide, 1.6, 1.3 and 1.2 MB |

Both looks changed a little after that table. Now five seconds of `hero-sunset`, `dark-campfire` and `motion-robot-fight` are 3.4, 3.9 and 6.0 MB as `letters` and 3.5, 2.4 and 6.4 MB as `emoji`.

`letters` at 8 x 16 would be 7 MB for the dark one, and `emoji` at 6 x 12 would be 6.6 MB and hardly clearer. A film held upright stops at 864 pixels high, or it would be three times as large as one held flat.

**An export takes its name when it is finished.** Until then it is a hidden file beside it, `.film.mojify-<pid>.gif`, so ctrl-c, a full disk or a failing ffmpeg never cost the file that `--overwrite` was going to replace. What a killed export leaves is cleared away by the next one with that name. A film that breaks off half way is a finished export of what there was: it gets the name, mojify says where the picture stops, and the exit code isn't 0.

**A photo in tiles is put together here.** Phones store a heic as 512 pixel squares. ffmpeg learned to join them by itself only recently, but since version 7 ffprobe says where each one goes, so mojify writes that filter. An older ffmpeg gets a sentence, not a corner of the photo.

**r goes round three looks**, `shapes`, `letters` and `emoji`. `classic`, `mono`, `ascii` and `blocks` leave a dark film nearly empty, and next to these that looks broken. They stay, by name.
