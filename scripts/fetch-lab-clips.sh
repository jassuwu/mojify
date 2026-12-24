#!/usr/bin/env bash
# Rebuilds the lab clips in dist/clips from their public sources. What each clip
# shows, why it is in the set and who to credit: docs/qa/clips.md.
#
#   bash scripts/fetch-lab-clips.sh                 every missing clip
#   bash scripts/fetch-lab-clips.sh hero-sunset ... only these, if missing
#
# Nothing is downloaded whole: ffmpeg seeks inside the remote file and copies only
# the seconds it needs, then encodes from that copy. Delete a clip to make it
# again. Settings, all optional:
#
#   LAB_CLIPS_DIR    output folder (default dist/clips)
#   LAB_SOURCES_DIR  folder with films you already have, under their remote names
#   LAB_RUN          command put in front of each encode, such as a job lock
#   LAB_THREADS      cores per encode (default 4)
set -euo pipefail

cd "$(dirname "$0")/.."
out="${LAB_CLIPS_DIR:-dist/clips}"
threads="${LAB_THREADS:-4}"
wanted=("$@")
made=0
missed=()
mkdir -p "${out}"
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT

blender="https://download.blender.org"
commons="https://upload.wikimedia.org/wikipedia/commons"
archive="https://archive.org/download"
nasa="https://images-assets.nasa.gov/video"

# Blender ships these films as zips that store the movie uncompressed, so the
# movie is a plain byte range: skip the zip header (the number) and seek in it.
tears="subfile,,start,73,end,0,,:${blender}/demo/movies/ToS/ToS-4k-1920.mov.zip"
sintel="subfile,,start,78,end,0,,:${blender}/durian/movies/Sintel.2010.720p.mkv.zip"
bunny="subfile,,start,87,end,0,,:${blender}/peach/bigbuckbunny_movies/big_buck_bunny_1080p_h264.mov.zip"
spring="${commons}/e/e7/Andy_Goralczyk_-_Spring.webm"
charge="${archive}/charge-blender-open-movie-1608p/Charge%20-%20Blender%20Open%20Movie%201608p.mp4"
hero="${archive}/hero_20260106/hero.mp4"
living_dead="${commons}/2/2e/Night_of_the_Living_Dead_-_Ten_Minutes_to_Three.webm"
# That webm puts its 23.976 fps on a 41 ms grid, so about once every two seconds a
# frame is held twice as long. This spaces the same frames evenly.
steady='setpts=N*1001/24000/TB,fps=24000/1001'
douglas_id="jsc2026m000116_Andre_Douglas_Artemis_III_Crew_Announcement_Resource_Reel_260609"
epps_id="iss061m2627771232_Live_Interviews_Jeanette_Epps_191004"
launch_id="KSC-20260401-VP-MWC01-001-ARTEMISII-LAUNCH-HIGHLIGHTS-1080"
douglas="${nasa}/${douglas_id}/${douglas_id}~large.mp4" # the original is 82 Mb/s
epps="${nasa}/${epps_id}/${epps_id}~orig.mp4"
launch="${nasa}/${launch_id}/${launch_id}~orig.mp4"

remote=(-protocol_whitelist "file,subfile,http,https,tls,tcp,crypto" -user_agent clip-fetch/1.0 -rw_timeout 60000000)
video=(-c:v libx264 -crf 14 -preset fast -pix_fmt yuv420p -threads "${threads}")
finish=(-map_metadata -1 -map_chapters -1 -movflags +faststart -f mp4)

# want NAME: true when the clip was asked for and isn't there yet.
want() {
  local name="$1" asked
  if [[ -s "${out}/${name}.mp4" ]]; then
    return 1
  fi
  if [[ ${#wanted[@]} -eq 0 ]]; then
    return 0
  fi
  for asked in "${wanted[@]}"; do
    if [[ "${asked}" == "${name}" ]]; then
      return 0
    fi
  done
  return 1
}

# keep NAME: move a finished clip into place, so an interrupted run leaves no
# half-written file that the next run would skip.
keep() {
  mv "${out}/$1.part" "${out}/$1.mp4"
  made=$((made + 1))
  printf '  %s/%s.mp4\n' "${out}" "$1"
}

# pull START SECONDS SOURCE: copy that stretch of a film into ${work}/part.nut,
# untouched and with its original timestamps, so the encode can trim to the exact
# frame although a copy has to begin at a keyframe. It is nut and not mkv because
# mkv rounds timestamps to milliseconds. Frames are stored out of order, so asking
# for START itself can land on the keyframe just after it: hence a spare second on
# both sides, and a check that the copy really begins before START.
pull() {
  local start="$1" seconds="$2" source="$3" have wait first
  local input=("${remote[@]}" -ss "$(awk "BEGIN { print ${start} - 1 }")" -t "$(awk "BEGIN { print ${seconds} + 2 }")")
  have="${LAB_SOURCES_DIR:-}/$(basename "${source}")"
  if [[ -n "${LAB_SOURCES_DIR:-}" && -f "${have}" ]]; then
    source="${have}"
    input=("${input[@]:${#remote[@]}}") # ffmpeg rejects the http options on a file
  fi
  for wait in 10 60 0; do
    if ffmpeg -hide_banner -loglevel error -nostdin -y "${input[@]}" -i "${source}" \
      -copyts -map 0:v:0 -map '0:a:0?' -c copy "${work}/part.nut"; then
      first="$(ffprobe -v error -select_streams v:0 -show_entries packet=pts_time,flags -of csv=p=0 "${work}/part.nut" |
        awk -F, '$2 ~ /K/ && !seen++ { print $1 }')"
      if awk "BEGIN { exit !(\"${first}\" != \"\" && ${first:-0} <= ${start}) }"; then
        return 0
      fi
      printf 'The copy starts at %s, after %s\n' "${first:-nothing}" "${start}" >&2
    fi
    sleep "${wait}"
  done
  printf 'Could not read %s\n' "${source}" >&2
  return 1 # one busy server shouldn't cost the other clips
}

# cut NAME START SECONDS SOURCE [FILTER]: FILTER runs before the downscale. It trims
# and doesn't seek, because a seek in the copy can land late without saying so.
cut() {
  local name="$1" start="$2" seconds="$3" source="$4" before="${5:+$5,}" span
  want "${name}" || return 0
  pull "${start}" "${seconds}" "${source}" || { missed+=("${name}"); return 0; }
  span="start=${start}:end=$(awk "BEGIN { print ${start} + ${seconds} }")"
  ${LAB_RUN:-} ffmpeg -hide_banner -loglevel error -nostdin -y -threads "${threads}" \
    -copyts -i "${work}/part.nut" -map 0:v:0 -map '0:a:0?' \
    -vf "trim=${span},setpts=PTS-STARTPTS,${before}scale='min(1280,iw)':-2:flags=lanczos,setsar=1" \
    -af "atrim=${span},asetpts=PTS-STARTPTS" \
    "${video[@]}" -c:a aac -b:a 160k -ac 2 "${finish[@]}" "${out}/${name}.part"
  keep "${name}"
}

# draw NAME KIND FPS: a clip drawn by scripts/labgen.
draw() {
  local name="$1" kind="$2" fps="$3"
  want "${name}" || return 0
  go run ./scripts/labgen "${kind}" | ffmpeg -hide_banner -loglevel error -y \
    -f rawvideo -pix_fmt rgb24 -video_size 1280x720 -framerate "${fps}" -i - \
    -vf "scale=out_color_matrix=bt709:out_range=tv" \
    -colorspace bt709 -color_primaries bt709 -color_trc bt709 \
    "${video[@]}" "${finish[@]}" "${out}/${name}.part"
  keep "${name}"
}

# noisy_still NAME AT SECONDS SOURCE: one frozen film frame under seeded sensor
# noise. The picture underneath never changes, so any flicker is the renderer's.
noisy_still() {
  local name="$1" at="$2" seconds="$3" source="$4"
  want "${name}" || return 0
  pull "${at}" 0 "${source}" || { missed+=("${name}"); return 0; }
  ${LAB_RUN:-} ffmpeg -hide_banner -loglevel error -nostdin -y -threads "${threads}" \
    -copyts -i "${work}/part.nut" -an \
    -vf "trim=start=${at},scale=1280:-2:flags=lanczos,setsar=1,trim=end_frame=1,loop=loop=-1:size=1,setpts=N/24/TB,noise=c0s=14:c0f=t:c1s=6:c1f=t:c2s=6:c2f=t:all_seed=7" \
    -r 24 -t "${seconds}" "${video[@]}" "${finish[@]}" "${out}/${name}.part"
  keep "${name}"
}

cut face-trio-lamp 239 9 "${tears}"
cut face-soldier-blue 146 6.8 "${tears}"
cut face-captain-warm 557 7.2 "${tears}"
cut face-tech-neon 419 6.4 "${tears}"
cut face-astronaut-talk 60 8 "${epps}" "crop=540:450:250:20"
cut face-astronaut-blue 6 8 "${douglas}"
cut face-film-bw 14.6 9 "${living_dead}" "${steady}"

cut motion-robot-fight 80.5 9 "${charge}"
cut motion-ruins-flight 289.5 7.7 "${sintel}"
cut motion-whip-orbit 304.8 7.75 "${sintel}"
cut motion-launch 55.2 8 "${launch}" "crop=1536:864:0:216" # leaves out a burnt-in camera number

cut dark-hall-walk 160 9 "${tears}"
cut dark-cave 494 8.4 "${sintel}"
cut dark-campfire 126.6 7.4 "${sintel}"
cut dark-fog-forest 98.36 8.4 "${spring}"

cut text-credits-scroll 789 9 "${sintel}"
cut text-credits-cast 610.8 5.45 "${tears}"
draw text-sizes text 30

cut flat-cel-faces 44.65 7.7 "${hero}"
cut flat-squirrel-sky 399.75 5.15 "${bunny}"
draw flat-gradients flat 24

cut still-film-grain 3 8 "${living_dead}" "${steady}"
noisy_still still-sensor-noise 554 8 "${tears}"

cut hero-sunset 339.45 10.25 "${sintel}"
cut hero-ember 224 11.2 "${spring}"
cut hero-white-suit 445.5 11.5 "${tears}"

# Four seconds of a face, of a fight and of a dark scene, made of the clips above.
if want intro; then
  parts=("${out}/hero-ember.mp4" "${out}/motion-robot-fight.mp4" "${out}/dark-campfire.mp4")
  if [[ -s "${parts[0]}" && -s "${parts[1]}" && -s "${parts[2]}" ]]; then
    same="aresample=48000,aformat=channel_layouts=stereo"
    ${LAB_RUN:-} ffmpeg -hide_banner -loglevel error -nostdin -y -threads "${threads}" \
      -ss 7.2 -t 4 -i "${parts[0]}" -ss 0.6 -t 4 -i "${parts[1]}" -ss 3 -t 4 -i "${parts[2]}" \
      -filter_complex "[0:v]scale=1280:536,setsar=1,fps=24[a];[1:v]scale=1280:536,setsar=1,fps=24[b];[2:v]crop=1280:536,setsar=1,fps=24[c];[a][b][c]concat=n=3:v=1,setpts=N/24/TB[v];[0:a]${same}[x];[1:a]${same}[y];[2:a]${same}[z];[x][y][z]concat=n=3:v=0:a=1[s]" \
      -map "[v]" -map "[s]" -r 24 "${video[@]}" -c:a aac -b:a 160k "${finish[@]}" "${out}/intro.part"
    keep intro
  else
    missed+=(intro)
  fi
fi

printf '%d new clip(s) in %s\n' "${made}" "${out}"
if [[ ${#missed[@]} -gt 0 ]]; then
  printf 'Not made, run again in ten minutes: %s\n' "${missed[*]}" >&2
  exit 1
fi
