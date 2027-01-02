#!/usr/bin/env bash
# CryptCentral (https://github.com/burnersen/CryptCentral)
# Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
# SPDX-License-Identifier: AGPL-3.0-only
#
# Fails when the extension Mozilla signed (unpacked) is another one than the
# one just built. Mozilla signs a version once: when an earlier run had it
# signed and the extension was changed since, the old one would come back.
# Not compared: Mozilla's signature, the order inside the manifest, and the
# note web-ext leaves in the folder it sent (it stopped the release of 0.63.0).
#
#   same-extension.sh SIGNED BUILT
set -euo pipefail

signed="${1:?the signed one?}" built="${2:?the one just built?}"
diff -r -x META-INF -x manifest.json -x .amo-upload-uuid "$signed" "$built"
diff <(jq -S . "$signed/manifest.json") <(jq -S . "$built/manifest.json")
