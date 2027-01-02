#!/usr/bin/env bash
# CryptCentral (https://github.com/burnersen/CryptCentral)
# Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
# SPDX-License-Identifier: AGPL-3.0-only
#
# Runs tests of the page in a real browser one after the other and says at
# the end which failed: one that fails does not hide the others.
#
#   browser.sh speed:player cut doubles
#
# NAME is internal/web/test/NAME.browser.js, what follows a colon goes to it
# as its argument. "live" are the Go tests with the real FFmpeg.
set -uo pipefail
cd "$(dirname "$0")/../.." || exit 1

failed=()
for test in "$@"; do
	name="${test%%:*}" args=()
	[[ "$test" == *:* ]] && args=("${test#*:}")
	echo "::group::$test"
	if [[ "$name" == live ]]; then
		CRYPTCENTRAL_TEST_FFMPEG=mirror go test -count=1 -v -run 'TestLiveKeyTimes|TestLiveStills|TestLiveToMP4' ./internal/ffmpeg &&
			CRYPTCENTRAL_TEST_FFMPEG="$(command -v ffmpeg)" go test -count=1 -v -run 'TestToMP4' ./internal/server
	else
		node "internal/web/test/$name.browser.js" "${args[@]}"
	fi
	code=$?
	echo "::endgroup::"
	if [[ $code == 0 ]]; then echo "ok    $test"; else echo "::error::$test failed"; failed+=("$test"); fi
done
[[ ${#failed[@]} == 0 ]] || { echo "failed: ${failed[*]}"; exit 1; }
