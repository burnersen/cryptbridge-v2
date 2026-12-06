// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

//go:build cmount

package mount

import "testing"

// A release build must carry rclone's cmount: without it the program
// cannot connect drives even with WinFsp installed.
func TestBuildHasCmount(t *testing.T) {
	if s := Check(); s.Missing == MissingBuild {
		t.Fatalf("the build has no mount method: %+v", s)
	}
}
