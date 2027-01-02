#!/usr/bin/env bash
# CryptCentral (https://github.com/burnersen/CryptCentral)
# Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
# SPDX-License-Identifier: AGPL-3.0-only
#
# Runs one part of the Go tests, so that several computers of GitHub share
# them (ci.yml). All parts together are every test, each once:
#
#   gotest.sh internal/drive 1/2     the 1st, 3rd, 5th ... test of a package
#   gotest.sh internal/drive 2/2     the 2nd, 4th, 6th ...
#   gotest.sh others                 all packages but the two large ones
#
# Flags for go (-race, -tags ...) come from TEST_FLAGS. The tests that failed
# are named at the end and beside the run on GitHub.
set -euo pipefail

large=(internal/drive internal/server)
what="${1:?which part?}" part="${2:-1/1}"
read -ra flags <<< "${TEST_FLAGS:-}"
module="$(go list -m)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# names FILE: says which tests failed, and fails.
names() {
	grep -E '^(--- FAIL|FAIL|panic:|WARNING: DATA RACE)' "$1" | sort -u | head -20 | sed 's/^/::error::/' || true
	exit 1
}

if [[ "$what" == others ]]; then
	leave="$(printf '%s\n' "${large[@]/#/$module/}")"
	mapfile -t packages < <(go list "${flags[@]}" ./... | tr -d '\r' | grep -vxF "$leave")
	[[ ${#packages[@]} -gt 0 ]] || { echo "::error::no packages found"; exit 1; }
	go test "${flags[@]}" -count=1 "${packages[@]}" 2>&1 | tee "$work/log" || names "$work/log"
	exit 0
fi

[[ "$part" =~ ^([1-9])/([1-9])$ ]] || { echo "::error::not a part: $part"; exit 1; }
at="${BASH_REMATCH[1]}" of="${BASH_REMATCH[2]}"
[[ "$at" -le "$of" ]] || { echo "::error::not a part: $part"; exit 1; }

# Built once, then asked for its tests and run where go test runs it.
go test "${flags[@]}" -c -o "$work/tests.exe" "./$what"
cd "$what"
"$work/tests.exe" -test.list . | tr -d '\r' > "$work/all"
awk -v at="$at" -v of="$of" 'NR % of == at % of' "$work/all" > "$work/mine"
echo "$what: $(wc -l < "$work/mine") of $(wc -l < "$work/all") tests"
[[ -s "$work/mine" ]] || { echo "::error::no tests found"; exit 1; }
if ! "$work/tests.exe" -test.count=1 -test.timeout=10m -test.run "^($(paste -sd'|' "$work/mine"))\$" > "$work/log" 2>&1; then
	cat "$work/log"
	names "$work/log"
fi
tail -1 "$work/log"
