#!/usr/bin/env bash
# CryptCentral (https://github.com/burnersen/CryptCentral)
# Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
# SPDX-License-Identifier: AGPL-3.0-only
#
# Fetches files of 0.73.2, the last version under the name CryptBridge-v2,
# for the tests of the move to the name of today. Pinned by checksum.
#
#   old-release.sh FOLDER FILE...
set -euo pipefail

to="${1:?which folder?}"
shift
mkdir -p "$to"
for file in "$@"; do
	case "$file" in
	cryptbridge-v2-linux-x86_64) sum=7e034db97db4cbcd02749e907b77a93477e81d4e1693e98e557fd1ebfc1666c9 ;;
	cryptbridge-v2-setup.sh) sum=6e0b28cf1f0a715973e41ed2b1a4c6207ce8891fabc391a3ed48d67aa9db4d0e ;;
	cryptbridge-v2.exe) sum=9057cdb99ab5866ee9343253db1acf76c19ef2eacf92b007640053080b4c670b ;;
	*) echo "::error::no checksum for $file"; exit 1 ;;
	esac
	# The address of before the repository was renamed: GitHub leads on.
	curl -fsSL --retry 3 -o "$to/$file" "https://github.com/burnersen/cryptbridge-v2/releases/download/v0.73.2/$file"
	echo "$sum *$to/$file" | sha256sum -c --quiet
	chmod +x "$to/$file"
done
