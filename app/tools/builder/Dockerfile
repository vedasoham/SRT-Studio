# Build and test environment for the SRT Studio window, on the same Ubuntu release as this
# computer, so the GTK and WebKit -dev packages aren't needed here. The Go toolchain, the Go module
# cache and the source come from this computer (mounted read-only where possible).
# The test tools (Xvfb, xdotool, a keyring, sshd, xdg-utils for reset links) let the window be run and
# checked without a screen.
FROM ubuntu:26.04
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
      build-essential pkg-config ca-certificates git \
      libgtk-3-dev libwebkit2gtk-4.1-dev \
      xvfb xauth xdotool imagemagick libgl1-mesa-dri \
      dbus dbus-x11 gnome-keyring libsecret-tools xdg-utils desktop-file-utils \
      openssh-server openssh-client python3 python3-pexpect \
      fonts-dejavu-core fonts-ubuntu \
 && rm -rf /var/lib/apt/lists/*
# The image's own user (uid 1000): '*' instead of '!' so the smoke test's private sshd accepts its key
# logins. No password login is possible either way.
RUN usermod -p '*' ubuntu
