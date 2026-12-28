#!/usr/bin/env bash
# Runs the window's end-to-end test in the builder image (tools/gui-smoke/smoke.py): a private keyring,
# sshd and mail server, sign-up in the window, sessions, locks and a password reset by email. Nothing
# on this computer is touched (no keyring item, no known_hosts, no data folder, no desktop entry).
# Screenshots and logs go to the folder given (default: build/smoke). SMOKE_UNTIL=memory stops it after the
# memory check (5 sessions), with a breakdown in memory.txt; SMOKE_QUICK=1 skips the full-scrollback test; SMOKE_WINDOW_ENV="K=V …" adds settings to the
# window's environment, to compare them.
# It builds what it runs: the test window (build/bin/srt-studio-smoke, with the smoketest hook that
# the app itself never has), srt and the test mail server (tools/smtp-catch).
set -euo pipefail
cd "$(dirname "$0")/.."
OUT="$(realpath -m "${1:-build/smoke}")"
GUI_TAGS=desktop,production,webkit2_41,smoketest GUI_OUT=build/bin/srt-studio-smoke tools/build-gui.sh
GOFLAGS=-mod=readonly go build -trimpath -o build/bin/srt ./cmd/srt
GOFLAGS=-mod=readonly go build -trimpath -o build/bin/smtp-catch ./tools/smtp-catch
rm -rf "$OUT"
mkdir -p "$OUT"
chmod 777 "$OUT"
docker run --rm --init --user 1000:1000 --shm-size 256m \
  -v "$PWD":/src:ro -v "$OUT":/out \
  -e HOME=/tmp/home -e SMOKE_UNTIL -e SMOKE_WINDOW_ENV -e SMOKE_QUICK \
  srt-studio-builder:26.04 \
  dbus-run-session -- python3 /src/tools/gui-smoke/smoke.py
