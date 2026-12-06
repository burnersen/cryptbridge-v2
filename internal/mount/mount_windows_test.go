// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package mount

import (
	"errors"
	"slices"
	"testing"
)

func TestNormaliseLetter(t *testing.T) {
	for in, want := range map[string]string{"z": "Z", "Z:": "Z", ` e:\ `: "E", "D": "D"} {
		if got, err := NormaliseLetter(in); err != nil || got != want {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "C", "a:", "AB", "1", "Z:/x"} {
		if _, err := NormaliseLetter(bad); !errors.Is(err, ErrBadLetter) {
			t.Errorf("%q must be refused, got %v", bad, err)
		}
	}
}

func TestFreeLettersLeaveOutTheSystem(t *testing.T) {
	free := FreeLetters()
	if slices.Contains(free, "C") || slices.Contains(free, "A") {
		t.Fatalf("free letters: %v", free)
	}
}
