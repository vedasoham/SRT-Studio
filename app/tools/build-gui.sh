#!/usr/bin/env bash
# Builds the SRT Studio window (build/bin/srt-studio) in the Ubuntu 26.04 builder image, so the
# GTK and WebKit -dev packages aren't needed on this computer. The binary runs here: the runtime
# libraries (libwebkit2gtk-4.1, libgtk-3) are already installed.
#   Make the image once:  docker build -t srt-studio-builder:26.04 tools/builder
#   Remove it later:      docker rmi srt-studio-builder:26.04
# With the -dev packages installed here instead, the same build is:
#   go build -tags desktop,production,webkit2_41 -trimpath -ldflags "-s -w" -o build/bin/srt-studio ./gui
# GUI_TAGS and GUI_OUT change the tags and the output (tools/gui-smoke.sh builds its test window so).
set -euo pipefail
TAGS="${GUI_TAGS:-desktop,production,webkit2_41}"
OUTBIN="${GUI_OUT:-build/bin/srt-studio}"
cd "$(dirname "$0")/.."
gui/frontend/vendor.sh
GOROOT_HOST="$(go env GOROOT)"
GOMODCACHE_HOST="$(go env GOMODCACHE)"
CACHE="${XDG_CACHE_HOME:-$HOME/.cache}/srt-studio-builder"
mkdir -p "$CACHE" build/bin
docker run --rm --user "$(id -u):$(id -g)" \
  -v "$PWD":/src -w /src \
  -v "$GOROOT_HOST":/usr/local/go:ro \
  -v "$GOMODCACHE_HOST":/gomod:ro \
  -v "$CACHE":/cache \
  -e GOMODCACHE=/gomod -e GOCACHE=/cache -e GOFLAGS=-mod=readonly -e GOTOOLCHAIN=local -e GOPROXY=off -e HOME=/tmp \
  srt-studio-builder:26.04 \
  /usr/local/go/bin/go build -tags "$TAGS" -trimpath -ldflags "-s -w" \
    -o "$OUTBIN" ./gui
ls -la "$OUTBIN"
