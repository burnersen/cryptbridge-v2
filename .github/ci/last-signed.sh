#!/usr/bin/env bash
# CryptCentral (https://github.com/burnersen/CryptCentral)
# Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
# SPDX-License-Identifier: AGPL-3.0-only
#
# Takes the Firefox extension Mozilla signed for the last release when
# nothing but its version would change. Mozilla signs only so many files of
# one account in an hour, and several releases on one day stood still for it
# (02.01.2027). Fails when the extension changed or there is none: then it
# has to be signed anew (extension/sign.js).
#
#   last-signed.sh BUILT OUT.xpi [THE SIGNED FILE, else of the last release]
set -euo pipefail

built="${1:?the one just built?}" out="${2:?where to?}" from="${3:-}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
if [ -z "$from" ]; then
  from="$work/last.xpi"
  curl -fsSL --retry 3 --max-time 120 -o "$from" \
    "https://github.com/${GITHUB_REPOSITORY:-burnersen/CryptCentral}/releases/latest/download/cryptcentral-cookies-firefox.xpi"
fi
unzip -q "$from" -d "$work/signed"
[ -s "$work/signed/META-INF/mozilla.rsa" ] || { echo "not signed by Mozilla"; exit 1; }
version="$(jq -er .version "$work/signed/manifest.json")"
cp -R "$built" "$work/built"
jq --arg v "$version" '.version = $v' "$built/manifest.json" > "$work/built/manifest.json"
bash "$(dirname "$0")/same-extension.sh" "$work/signed" "$work/built" > /dev/null || { echo "the extension changed since $version"; exit 1; }
cp "$from" "$out"
echo "the extension is that of $version, signed by Mozilla already"
