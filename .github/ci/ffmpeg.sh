#!/usr/bin/env bash
# CryptCentral (https://github.com/burnersen/CryptCentral)
# Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
# SPDX-License-Identifier: AGPL-3.0-only
#
# Puts FFmpeg and ffprobe for the films of the tests into a folder: the build
# the program itself uses (internal/ffmpeg/runtime.json), from its mirror and
# checked. Ubuntu's package brings 70 MB in 80 pieces, and on a bad day of
# its mirror that took six minutes.
#
#   ffmpeg.sh FOLDER
set -euo pipefail

to="${1:?which folder?}"
here="$(cd "$(dirname "$0")" && pwd)"
case "$(uname -m)" in x86_64) kind=linux-amd64 ;; aarch64) kind=linux-arm64 ;; *) echo "::error::no FFmpeg for $(uname -m)"; exit 1 ;; esac
pin() { jq -er ".ffmpeg.builds[\"$kind\"] | $1" "$here/../../internal/ffmpeg/runtime.json"; }
sum="$(pin .sha256)"

mkdir -p "$to"
file="$to/ffmpeg.tar.xz"
for url in $(pin '.urls[]'); do
	curl -fsSL --retry 3 --connect-timeout 20 --max-time 180 -o "$file" "$url" || continue
	echo "$sum  $file" | sha256sum -c --quiet || continue
	tar -xJf "$file" -C "$to" --strip-components=2 --wildcards '*/bin/ffmpeg' '*/bin/ffprobe'
	rm "$file"
	"$to/ffmpeg" -version | head -1
	exit 0
done
echo "::error::FFmpeg could not be fetched"
exit 1
