# lab clips

short test clips for judging the renderer on moving video. they live in `dist/clips/`, which git ignores: the clips are other people's films, this file is the list and the credits.

```bash
bash scripts/fetch-lab-clips.sh                # every clip that isn't there yet
bash scripts/fetch-lab-clips.sh hero-ember     # just one
```

it needs `ffmpeg` (with https) and `go`. wikimedia, which serves *spring* and *night of the living dead*, stops answering for ten minutes when asked too often (`429`). the script then makes the rest and names what is missing: run it again later, finished clips are skipped. nothing is downloaded whole, ffmpeg seeks inside the remote file and reads only the seconds it needs. all clips are h.264 crf 14, at most 1280 wide, at the frame rate of the source, with sound where the source has it. the two *night of the living dead* clips are re-timed: that file holds a frame twice as long about every two seconds, and you would blame the renderer for the stutter.

`still-sensor-noise` is about 59 mb, noise doesn't compress. most of the others are under 10.

## if you only run six

| clip | the question it asks |
| --- | --- |
| `hero-ember` | is it beautiful? |
| `face-trio-lamp` | can you tell three people apart, and see who is talking? |
| `motion-whip-orbit` | does it hold together when everything moves? |
| `dark-hall-walk` | is there still a picture when it is dark? |
| `still-sensor-noise` | does it flicker when nothing moves? |
| `flat-gradients` | does it band, and do slow edges crawl? |

## the clips

times are where the clip starts in the source, and how long it runs.

| clip | what it shows | why it is here | source, start + length | size, fps |
| --- | --- | --- | --- | --- |
| `face-trio-lamp` | three people close together in lamplight, one of them talking | three faces at once, three skin tones, small mouth movement | tears of steel, 3:59 + 9 s | 1280x534, 24 |
| `face-soldier-blue` | a soldier drinking juice behind a stone railing, blue dusk | dark skin in dim blue light, face half hidden | tears of steel, 2:26 + 6.8 s | 1280x534, 24 |
| `face-captain-warm` | the captain talking, hands in front of his face, warm lamp | medium close-up, hands crossing a face, warm on warm | tears of steel, 9:17 + 7.2 s | 1280x534, 24 |
| `face-tech-neon` | a man in glasses among magenta, cyan and green holograms | saturated colour right next to skin, glasses, thin lines | tears of steel, 6:59 + 6.4 s | 1280x534, 24 |
| `face-astronaut-talk` | jeanette epps answering a question, even studio light, camera fixed | brown skin in clean broadcast light, only the face moves, 59.94 fps | nasa interview, 1:00 + 8 s, cropped to 540x450 around the face, which leaves the wall logos out | 540x450, 59.94 |
| `face-astronaut-blue` | andre douglas as a silhouette against blue light, then lit in an orange suit | black to full colour in one move, dark skin | nasa reel, 0:06 + 8 s | 1280x720, 30 |
| `face-film-bw` | a woman on a sofa turns her head, 1968 | no colour to hide behind: tone and grain only | night of the living dead excerpt, 0:14.6 + 9 s | 1280x934, 23.98 |
| `motion-robot-fight` | an old man in lightning and teal smoke leaps at a magenta robot | fast cuts, motion blur, small bright things on dark; also a spare hero | charge, 1:20.5 + 9 s | 1280x536, 24 |
| `motion-ruins-flight` | one long flight over ruins at sunset, dragons crossing | the whole frame moves in one direction, with depth | sintel, 4:49.5 + 7.7 s | 1280x544, 24 |
| `motion-whip-orbit` | whip pan past a pillar, an orbit around sintel, dragons over a town, her face | the fastest pan in the set, a face inside the blur | sintel, 5:04.8 + 7.75 s | 1280x544, 24 |
| `motion-launch` | artemis ii lifts off | exposure jumps to white, then smoke detail comes back, 59.94 fps | nasa ksc, 0:55.2 + 8 s, cropped to leave out a camera number | 1280x720, 59.94 |
| `dark-hall-walk` | an old man walks into a wrecked hall | large dim areas with detail, one lit thing far away | tears of steel, 2:40 + 9 s | 1280x534, 24 |
| `dark-cave` | a black cave with glowing crystals; sintel steps in and sees a sleeping dragon | nearly all black: does it stay black, and stay still? | sintel, 8:14 + 8.4 s | 1280x544, 24 |
| `dark-campfire` | a tent lit by one fire, then a face in the firelight | warm shadows, a face that is mostly shadow | sintel, 2:06.6 + 7.4 s | 1280x544, 24 |
| `dark-fog-forest` | a girl in a red coat in fog, then bare branches against it | low contrast everywhere, one weak colour | spring, 1:38.4 + 8.4 s | 1280x536, 24 |
| `text-credits-scroll` | small credits scroll over wood, paper and knives | small text on a busy background, moving | sintel, 13:09 + 9 s | 1280x544, 24 |
| `text-credits-cast` | a drawn robot drops in, then the artist credits hold beside it | thin capitals next to hard line art | tears of steel, 10:10.8 + 5.45 s | 1280x534, 24 |
| `text-sizes` | type from 104 px down to 11 px, light on dark and dark on light | find the size where text stops being readable | drawn by `scripts/labgen`, 30 px a second | 1280x720, 30 |
| `flat-cel-faces` | three hand-drawn shots: a skyline over a shoulder, a man taking his hood down, a red-haired man | flat fills, ink lines, sunset gradients, faces | hero, 0:44.65 + 7.7 s | 1280x536, 23.98 |
| `flat-squirrel-sky` | a flying squirrel leaps off a branch, the camera swings up after it into plain blue | a clean colour field with a fast shape over it | big buck bunny, 6:39.75 + 5.15 s | 1280x720, 24 |
| `flat-gradients` | a slow 8-bit gradient, a near-black ramp, solid shapes moving 7 to 30 px a second | banding, and edges that crawl | drawn by `scripts/labgen` | 1280x720, 24 |
| `still-film-grain` | a man on a chair and a woman in a doorway, hardly moving, 1968 | real film grain on a fixed camera | night of the living dead excerpt, 0:03 + 8 s | 1280x934, 23.98 |
| `still-sensor-noise` | one frozen frame of an old man's face under synthetic noise | the picture never changes, so every flicker is ours | tears of steel, frame at 9:14, noise added | 1280x534, 24 |
| `hero-ember` | a girl's face lit cyan by a spirit, then orange as fire catches in her hands, one take | face, movement and the whole colour range in 11 seconds | spring, 3:44 + 11.2 s | 1280x536, 24 |
| `hero-sunset` | sintel on a roof at sunset, then a slow push in to her eyes | red hair on gold, reads at any size | sintel, 5:39.45 + 10.25 s | 1280x544, 24 |
| `hero-white-suit` | a young man in white works a machine arm as the light turns from grey to gold, one take | a real person, one light change, no cut | tears of steel, 7:25.5 + 11.5 s | 1280x534, 24 |
| `intro` | four seconds each of `hero-ember`, `motion-robot-fight` and `dark-campfire` | a face, a fight and a dark scene in one go | made of the clips above | 1280x536, 24 |

## sources, licences, credits

| source | made by | licence | credit line | file |
| --- | --- | --- | --- | --- |
| tears of steel (2012) | blender foundation | [cc by 3.0](https://creativecommons.org/licenses/by/3.0/), [terms](https://mango.blender.org/sharing/) | (CC) Blender Foundation \| mango.blender.org | <https://download.blender.org/demo/movies/ToS/ToS-4k-1920.mov.zip> |
| sintel (2010) | blender foundation | [cc by 3.0](https://creativecommons.org/licenses/by/3.0/), [terms](https://durian.blender.org/sharing/) | © copyright Blender Foundation \| durian.blender.org | <https://download.blender.org/durian/movies/Sintel.2010.720p.mkv.zip> |
| big buck bunny (2008) | blender foundation | [cc by 3.0](https://creativecommons.org/licenses/by/3.0/), [terms](https://peach.blender.org/about/) | (c) copyright 2008, Blender Foundation / www.bigbuckbunny.org | <https://download.blender.org/peach/bigbuckbunny_movies/big_buck_bunny_1080p_h264.mov.zip> |
| spring (2019) | blender studio | [cc by 4.0](https://creativecommons.org/licenses/by/4.0/), [terms](https://studio.blender.org/projects/spring/pages/about/) | © Blender Foundation \| cloud.blender.org/spring | <https://commons.wikimedia.org/wiki/File:Andy_Goralczyk_-_Spring.webm> |
| hero (2018) | blender studio | [cc by 4.0](https://creativecommons.org/licenses/by/4.0/), [terms](https://studio.blender.org/remixing/) | (CC) Blender Foundation \| studio.blender.org | <https://archive.org/details/hero_20260106> |
| charge (2022) | blender studio | [cc by 4.0](https://creativecommons.org/licenses/by/4.0/), stated in the film's end credits | © Blender Foundation \| studio.blender.org/charge | <https://archive.org/details/charge-blender-open-movie-1608p> |
| jeanette epps interview (2019) | nasa jsc | not copyrighted in the us, [guidelines](https://www.nasa.gov/nasa-brand-center/images-and-media/) | NASA | <https://images.nasa.gov/details/iss061m2627771232_Live_Interviews_Jeanette_Epps_191004> |
| andre douglas artemis iii reel (2026) | nasa jsc | same | NASA | <https://images.nasa.gov/details/jsc2026m000116_Andre_Douglas_Artemis_III_Crew_Announcement_Resource_Reel_260609> |
| artemis ii launch highlights (2026) | nasa ksc | same | NASA | <https://images.nasa.gov/details/KSC-20260401-VP-MWC01-001-ARTEMISII-LAUNCH-HIGHLIGHTS-1080> |
| night of the living dead (1968) | george a. romero | public domain in the us (published without a copyright notice) | Night of the Living Dead (1968), public domain | <https://commons.wikimedia.org/wiki/File:Night_of_the_Living_Dead_-_Ten_Minutes_to_Three.webm> |
| `text-sizes`, `flat-gradients` | this repo | mit, like the rest of it; the type is the go font family, bsd | none needed | `scripts/labgen` |

## before one goes on the website

- the three `hero-*` clips are cc by, so they may be published, also commercially, with the credit line next to them and a note that they were changed (cut, scaled, turned into text).
- *tears of steel*: the film is cc by 3.0, but its separately released soundtrack files are cc by-nd 3.0. `hero-white-suit` carries film sound with music in it, so publish that one silent.
- nasa footage isn't copyrighted in the us, but nasa asks that recognisable people aren't used to sell or endorse things. `face-astronaut-*` are for testing only. so is anything with the nasa logo in it.
- *night of the living dead* is public domain in the us because it was released without a copyright notice. other countries may see it differently, so `face-film-bw` and `still-film-grain` are for testing only.
