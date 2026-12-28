#!/usr/bin/env bash
# Copies xterm.js (MIT licence) from node_modules into dist/vendor, where the window loads it from.
# Run after `npm install` here; tools/build-gui.sh runs it.
set -euo pipefail
cd "$(dirname "$0")"
[ -d node_modules/@xterm/addon-unicode11 ] || npm install --no-audit --no-fund
mkdir -p dist/vendor
cp node_modules/@xterm/xterm/lib/xterm.js node_modules/@xterm/xterm/css/xterm.css \
   node_modules/@xterm/addon-fit/lib/addon-fit.js node_modules/@xterm/addon-search/lib/addon-search.js \
   node_modules/@xterm/addon-unicode11/lib/addon-unicode11.js dist/vendor/
cp node_modules/@xterm/xterm/LICENSE dist/vendor/LICENSE-xterm.txt
