#!/usr/bin/env bash
# Builds SRT Studio for Windows 10/11 (64-bit) on this computer:
#   build/bin/windows/SRT Studio.exe   the window (WebView2)
#   build/bin/windows/srt.exe         the command line
#   build/bin/windows/SRT-Studio-Setup-VERSION.exe   the installer, with OpenVPN 2.7 inside
# Go builds both programs without a C compiler. The installer is packed with NSIS in the image
# srt-studio-winpack:26.04 (made once with: docker build -t srt-studio-winpack:26.04
# tools/builder-win). The OpenVPN installer is downloaded once from openvpn.net into the cache and
# used only if its SHA-256 is the one below (the file signed by OpenVPN's security key, checked when
# this version was chosen). RC_VERSION sets the version (default below); NO_INSTALLER=1 skips it.
set -euo pipefail
VERSION="${RC_VERSION:-0.9.0}"
OVPN_VERSION=2.7.10
OVPN_MSI="OpenVPN-${OVPN_VERSION}-I001-amd64.msi"
OVPN_SHA256=77b20c83628280422ca04d8979ff61e5871592283231b258eec63afd1e8f3bc3

cd "$(dirname "$0")/.."
OUT=build/bin/windows
W=build/windows
mkdir -p "$OUT" "$W"
gui/frontend/vendor.sh

# the icon, from the SRT Studio logo (tools/winres/icon.png)
cp tools/winres/icon.png "$W/icon.png"

# the icon, version and manifest, linked into each .exe; removed again after the build
trap 'rm -f gui/rsrc_windows_amd64.syso cmd/srt/rsrc_windows_amd64.syso' EXIT
(cd tools/winres && go run . -icon "../../$W/icon.png" -version "$VERSION" -out ../../gui \
  -desc "SRT Studio" -file "SRT Studio.exe" -ico "../../$W/icon.ico")
(cd tools/winres && go run . -icon "../../$W/icon.png" -version "$VERSION" -out ../../cmd/srt \
  -desc "SRT Studio command line" -file "srt.exe")

export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -tags desktop,production -trimpath -ldflags "-s -w -H windowsgui" -o "$OUT/SRT Studio.exe" ./gui
go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "$OUT/srt.exe" ./cmd/srt
unset GOOS GOARCH CGO_ENABLED
ls -la "$OUT"

[ "${NO_INSTALLER:-}" = 1 ] && exit 0

CACHE="${XDG_CACHE_HOME:-$HOME/.cache}/srt-studio-builder/windows"
mkdir -p "$CACHE"
if [ ! -f "$CACHE/$OVPN_MSI" ]; then
  curl -fsSL "https://swupdate.openvpn.org/community/releases/$OVPN_MSI" -o "$CACHE/$OVPN_MSI.part"
  mv "$CACHE/$OVPN_MSI.part" "$CACHE/$OVPN_MSI"
fi
if ! echo "$OVPN_SHA256  $CACHE/$OVPN_MSI" | sha256sum -c --quiet; then
  echo "$OVPN_MSI isn't the file checked for this version: not packed. Remove it from $CACHE to fetch it again." >&2
  exit 1
fi
cp "$CACHE/$OVPN_MSI" "$W/openvpn.msi"
cp tools/windows/THIRD-PARTY.txt "$W/THIRD-PARTY.txt"

docker run --rm --user "$(id -u):$(id -g)" -v "$PWD":/src -w /src srt-studio-winpack:26.04 \
  makensis -V2 -DVERSION="$VERSION" -DOVPN_VERSION="$OVPN_VERSION" \
    -DOUTFILE="/src/$OUT/SRT-Studio-Setup-$VERSION.exe" -DBIN="/src/$OUT" \
    -DOVPN_MSI="/src/$W/openvpn.msi" -DICON="/src/$W/icon.ico" -DTHIRDPARTY="/src/$W/THIRD-PARTY.txt" \
    tools/windows/installer.nsi
ls -la "$OUT/SRT-Studio-Setup-$VERSION.exe"
sha256sum "$OUT/SRT-Studio-Setup-$VERSION.exe"
