// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package shrink

import (
	"os/exec"
	"sync"

	"github.com/burnersen/ShrinkForge/shrinkforge/kern"
)

var prepared sync.Once

// Prepare sets, once for the whole program and before the first job, how
// CloudForge's core starts its programs. Streaming has the upper hand (the
// user's wish): the long runs (converting, measuring) get a session of
// their own on Linux whose share of the processor is the lowest
// (kern.EigeneSitzung), besides nice 19, the idle class and idle disk
// access that the core gives them anyway; with nice alone, FFmpeg in the
// program's session would still get half the processor against a player
// in another. On Windows the core starts every child with the idle class
// and without a window itself. adopt gets every long run once it started
// (ffmpeg.Adopt: on Windows into the job object, so it ends with the
// program).
func Prepare(adopt func(*exec.Cmd)) {
	prepared.Do(func() {
		kern.BefehlAnpassen = func(b *exec.Cmd, long bool) {
			if long {
				kern.EigeneSitzung(b)
			}
		}
		kern.BefehlGestartet = adopt
	})
}
