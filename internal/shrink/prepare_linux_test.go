// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package shrink

import (
	"os/exec"
	"slices"
	"testing"

	"github.com/burnersen/ShrinkForge/shrinkforge/kern"
)

// A long run gets a session of its own, whose share of the processor is
// the lowest: the program, which streams meanwhile, keeps the upper hand.
func TestPrepareGivesLongRunsASession(t *testing.T) {
	prepareForTests()
	long := exec.Command("ffmpeg", "-version")
	kern.BefehlAnpassen(long, true)
	if long.Path != "/bin/sh" || long.SysProcAttr == nil || !long.SysProcAttr.Setsid || !slices.Contains(long.Args, "-version") {
		t.Fatalf("no session of its own: %s %v %+v", long.Path, long.Args, long.SysProcAttr)
	}
}
