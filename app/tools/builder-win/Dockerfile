# Packs the Windows installer of SRT Studio (tools/build-windows.sh): NSIS makes the setup
# program, msitools reads the OpenVPN installer it carries. The programs themselves are built on
# this computer with Go (no C compiler is needed for Windows).
#   Make the image once:  docker build -t srt-studio-winpack:26.04 tools/builder-win
#   Remove it later:      docker rmi srt-studio-winpack:26.04
FROM ubuntu:26.04
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends nsis msitools \
 && rm -rf /var/lib/apt/lists/*
