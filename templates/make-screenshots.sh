#!/usr/bin/env bash
# Screenshot the templates in light and dark, for Ubuntu and Windows.
# Usage: ./make-screenshots.sh                    everything: the 10 layouts, the fused template, display sizes
#        ./make-screenshots.sh 03 07              only these layouts            → screenshots/<nn>-<os>-<theme>.png
#        ./make-screenshots.sh fusion             every fused page and state    → screenshots/f-<page>[--<state>]-<os>-<theme>.webp
#        ./make-screenshots.sh fusion files keys  only these fused pages
#        ./make-screenshots.sh sizes              fused pages at other display sizes → screenshots/f-<page>@<w>x<h>-<os>-<theme>.webp
# The fused pages and their states come from fusion/pages.js (read with node).
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p screenshots
CHROME=$(command -v google-chrome || command -v chromium || command -v microsoft-edge)

shot() { # <url> <output file> <width> <height>
  local png="${2%.*}.png"
  "$CHROME" --headless=new --disable-gpu --hide-scrollbars --no-first-run --window-size="$3,$4" --virtual-time-budget=2000 \
    --screenshot="$PWD/$png" "$1" >/dev/null 2>&1
  if [ "$png" != "$2" ]; then convert "$png" -quality 84 -define webp:method=6 "$2" && rm -f "$png"; fi
  echo "$2"
}
url() { echo "file://$PWD/$1?theme=$3&os=$2&shot=1${4:+#$4}"; }   # <page file> <os> <theme> [state]

fusion() { # [page ...]
  node -e '
    const pages = require("./fusion/pages.js"), want = process.argv.slice(1);
    for (const p of pages) if (!want.length || want.includes(p.id))
      for (const s of (p.states.length ? p.states : [{ hash: "" }])) console.log(p.id, s.hash || "-");
  ' "$@" | while read -r id st; do
    [ "$st" = "-" ] && st=""
    for os in ubuntu windows; do for theme in light dark; do
      shot "$(url "fusion/$id.html" "$os" "$theme" "$st")" "screenshots/f-$id${st:+--$st}-$os-$theme.webp" 1440 880
    done; done
  done
}

sizes() {
  for size in 1280x720 1920x1080 2560x1440; do
    for id in sessions files servers settings; do
      shot "$(url "fusion/$id.html" ubuntu light)" "screenshots/f-$id@$size-ubuntu-light.webp" "${size%x*}" "${size#*x}"
    done
  done
  shot "$(url fusion/sessions.html windows dark right-notes)" "screenshots/f-sessions@1366x768-windows-dark.webp" 1366 768
}

args=("$@")
if [ ${#args[@]} -eq 0 ]; then args=($(ls [0-9][0-9]-*.html | cut -c1-2) fusion sizes); fi
case "${args[0]}" in
  fusion) fusion "${args[@]:1}" ;;
  sizes) sizes ;;
  *)
    for id in "${args[@]}"; do
      case "$id" in
        fusion) fusion ;;
        sizes) sizes ;;
        *) for os in ubuntu windows; do for theme in light dark; do
             shot "$(url "$(ls "$id"-*.html)" "$os" "$theme")" "screenshots/$id-$os-$theme.png" 1440 880
           done; done ;;
      esac
    done ;;
esac
