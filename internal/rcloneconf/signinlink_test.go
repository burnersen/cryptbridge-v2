// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package rcloneconf

import (
	"context"
	"errors"
	"testing"
)

func TestFinishSignInTakesOnlyTheReturnAddress(t *testing.T) {
	for _, bad := range []string{
		"",
		"https://127.0.0.1:53682/?state=x&code=y",
		"http://127.0.0.1:8080/?state=x&code=y",
		"http://example.org:53682/?state=x&code=y",
		"http://127.0.0.1:53682/other?state=x&code=y",
		"http://127.0.0.1:53682/?code=y",
	} {
		if err := FinishSignIn(context.Background(), bad); !errors.Is(err, ErrNotReturn) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// The right form, but no sign-in waits.
	if err := FinishSignIn(context.Background(), " http://localhost:53682/?state=x&code=y "); !errors.Is(err, ErrNoSignIn) {
		t.Errorf("nothing waits: %v", err)
	}
	if _, err := SignInLink(context.Background()); !errors.Is(err, ErrNoSignIn) {
		t.Errorf("link: %v", err)
	}
}
