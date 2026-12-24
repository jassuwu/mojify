#!/usr/bin/env bash
# is what the lab draws what your terminal draws? run this in the terminal you want to check:
#
#   bash scripts/check-real-terminal.sh           look at both and compare
#   bash scripts/check-real-terminal.sh --shot    let it take a picture of the window and compare that (mac)
#
# it shows a test card here and our picture of the same card next to it. it changes no settings, and
# everything it makes is in a temporary folder that is gone when it ends.
set -euo pipefail
cd "$(dirname "$0")/.."

shot=false
[ "${1:-}" = "--shot" ] && shot=true
[ -t 0 ] && [ -t 1 ] || { echo "run this in a terminal, not through a pipe"; exit 1; }
command -v go >/dev/null || { echo "this needs go"; exit 1; }

read -r rows cols < <(stty size)
if [ "$cols" -lt 120 ] || [ "$rows" -lt 34 ]; then
  echo "the window is ${cols}x${rows}. it has to be at least 120x34: make it larger, or the letters smaller (cmd -)."
  exit 1
fi

tmp="$(mktemp -d)"
saved="$(stty -g)"
clean() {
  stty "$saved" 2>/dev/null || true
  printf '\033[0m\033[?25h\033[?1049l'
  rm -rf "$tmp"
}
trap clean EXIT
trap 'exit 130' INT TERM

echo "building the lab…"
go build -o "$tmp/lab" ./packages/core/cmd/mojify-lab

# how large is a cell, in real pixels? not every terminal says.
cell=16x34
stty -echo -icanon min 0 time 5
printf '\033[16t'
IFS= read -r -d t -t 1 answer || answer=""
stty "$saved"
if [[ "$answer" =~ 6\;([0-9]+)\;([0-9]+)$ ]]; then
  cell="${BASH_REMATCH[2]}x${BASH_REMATCH[1]}"
  echo "this terminal's cells are $cell pixels"
else
  echo "this terminal doesn't say how large its cells are, so ours are drawn at $cell"
fi

look() { # look ours.png: open our picture beside the terminal, without taking the keyboard
  if [ "$(uname)" = Darwin ]; then open -g "$1"; else xdg-open "$1" >/dev/null 2>&1 & fi
}

page() { # page name rows lines…: show a card, what to look for, and wait
  local name="$1" down="$2"
  shift 2
  printf '\033[?1049h\033[0m\033[2J\033[H'
  cat "$tmp/$name.ans"
  printf '\033[%d;1H\033[0m' "$((down + 1))"
  printf '%s\n' "$@"
  if $shot; then
    printf 'click on this window to take its picture, or press esc. '
    screencapture -o -W -x "$tmp/$name-shot.png" 2>/dev/null || true
  else
    look "$tmp/$name.png"
    printf 'our picture is open in another window. enter to go on. '
    read -r _
  fi
  printf '\033[0m\033[?25h\033[?1049l'
}

"$tmp/lab" card -cell "$cell" "$tmp/card.ans" "$tmp/card.png" >/dev/null
page card 24 \
  "1. rows 1-6: solid white shapes. a box, a question mark or a gap is a character this terminal lacks." \
  "2. row 7, slanted cuts, and rows 8-14, dots and lines: like ours? round dots and thicker lines both happen." \
  "3. rows 15-18, letters: same place, same weight? another font is fine, thinner or thicker is what we want to know." \
  "4. rows 19-20: same colours? the short row under them is your theme's, ignore it." \
  "5. last two rows: faint letters stay faint. if they are clear here, the terminal raises contrast by itself."

clip="$(ls dist/clips/hero-ember.mp4 2>/dev/null || true)"
size=""
if [ -n "$clip" ]; then
  size="$("$tmp/lab" card -cell "$cell" -p eye -cols 120 -at 2 "$clip" "$tmp/film.ans" "$tmp/film.png")"
  page film "${size#*x}" \
    "1. seams: do thin lines show between rows or columns? ours has none." \
    "2. her eyes and mouth: the same squares in the same places?" \
    "3. colour: is the blue the same blue? a different one is a colour profile, and worth knowing."
fi

if $shot; then
  for name in card film; do
    [ -s "$tmp/$name-shot.png" ] || continue
    # screenshots carry the display's colours; the lab thinks in srgb.
    sips -m "/System/Library/ColorSync/Profiles/sRGB Profile.icc" "$tmp/$name-shot.png" >/dev/null 2>&1 || true
    s=120x24
    [ "$name" = film ] && s="$size"
    echo
    echo "$name, this terminal against ours:"
    "$tmp/lab" against -size "$s" "$tmp/$name.ans" "$tmp/$name-shot.png" "$tmp/$name-difference.png" || {
      echo "if the picture shows no window, macos has to allow it: settings, privacy, screen recording."
      continue
    }
    look "$tmp/$name-difference.png"
  done
  printf 'enter when you have seen enough. '
  read -r _
fi
echo "done. tell the lab what was different: docs/qa/lab.md has the list so far."
