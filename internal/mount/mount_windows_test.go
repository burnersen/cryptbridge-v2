// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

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
