#!/usr/bin/env bash
# Installs SRT Studio (GUI, CLI, icon, app-menu entry, and Desktop shortcut) for the current user on Ubuntu.
set -euo pipefail

APP_DIR="$(cd "$(dirname "$0")/.." && pwd)"
BIN_DIR="$HOME/.local/bin"
APPS_DIR="${XDG_DATA_HOME:-$HOME/.local/share}/applications"
ICONS_DIR="${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor/256x256/apps"
DESKTOP_DIR="$HOME/Desktop"

mkdir -p "$BIN_DIR" "$APPS_DIR" "$ICONS_DIR"

# Install binaries from build/bin if present
for name in srt-studio srt; do
  if [ -x "$APP_DIR/build/bin/$name" ]; then
    rm -f "$BIN_DIR/$name"
    install -m 0755 "$APP_DIR/build/bin/$name" "$BIN_DIR/$name"
  elif [ ! -x "$BIN_DIR/$name" ]; then
    echo "Warning: $APP_DIR/build/bin/$name not found; build it first or place $name in $BIN_DIR." >&2
  fi
done

# Install 256x256 app icon
if [ -f "$APP_DIR/gui/icon.png" ]; then
  install -m 0644 "$APP_DIR/gui/icon.png" "$ICONS_DIR/srt-studio.png"
fi

# Create .desktop launcher
DESKTOP_FILE="$APPS_DIR/srt-studio.desktop"
cat > "$DESKTOP_FILE" <<EOF
[Desktop Entry]
Type=Application
Name=SRT Studio
GenericName=SSH terminal and file transfer
Comment=Secure Remote Tunneling — your servers and VPNs, behind a PIN
Exec=$BIN_DIR/srt-studio %u
Icon=srt-studio
Terminal=false
Categories=Network;RemoteAccess;
Keywords=ssh;sftp;terminal;vpn;
MimeType=x-scheme-handler/srtstudio;
StartupWMClass=srt-studio-window
EOF
chmod +x "$DESKTOP_FILE"

# Add Desktop shortcut if ~/Desktop exists
if [ -d "$DESKTOP_DIR" ]; then
  cp "$DESKTOP_FILE" "$DESKTOP_DIR/srt-studio.desktop"
  chmod +x "$DESKTOP_DIR/srt-studio.desktop"
  /usr/bin/gio set "$DESKTOP_DIR/srt-studio.desktop" metadata::trusted true 2>/dev/null || true
fi

update-desktop-database "$APPS_DIR" 2>/dev/null || true
gtk-update-icon-cache -f -t "${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor" 2>/dev/null || true

echo "SRT Studio installed:"
echo "  GUI:      $BIN_DIR/srt-studio"
echo "  CLI:      $BIN_DIR/srt"
echo "  Launcher: $DESKTOP_FILE"
[ -d "$DESKTOP_DIR" ] && echo "  Desktop:  $DESKTOP_DIR/srt-studio.desktop"
