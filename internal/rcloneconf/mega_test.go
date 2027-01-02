// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package rcloneconf

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMegaCredentials(t *testing.T) {
	c, err := NewCredentials("  me@example.org ", " pass word ", "123 456")
	if err != nil || c.User != "me@example.org" || c.Password != " pass word " || c.Code != "123456" {
		t.Fatalf("%+v %v", c, err)
	}
	for _, x := range []struct {
		user, pass, code string
		want             error
	}{
		{"", "pw", "", ErrMegaMissing},
		{"me@example.org", "", "", ErrMegaMissing},
		{"me example.org", "pw", "", ErrMegaUser},
		{"me@exa mple.org", "pw", "", ErrMegaUser},
		{"me@example.org", "pw", "12345", ErrMegaCodeForm},
		{"me@example.org", "pw", "abcdef", ErrMegaCodeForm},
	} {
		if _, err := NewCredentials(x.user, x.pass, x.code); !errors.Is(err, x.want) {
			t.Errorf("%q %q %q: %v", x.user, x.pass, x.code, err)
		}
	}
}

// Only the session and the master key are kept, never the password.
func TestMegaKeepsOnlyTheSession(t *testing.T) {
	old := megaLogin
	t.Cleanup(func() { megaLogin = old })
	var got Credentials
	megaLogin = func(_ context.Context, c Credentials) (string, []byte, error) {
		got = c
		return "SESSION", []byte{1, 2, 3}, nil
	}
	c, _ := NewCredentials("me@example.org", "secret password", "123456")
	kv, err := MegaSession(context.Background(), c)
	if err != nil || got.Code != "123456" {
		t.Fatal(err)
	}
	if kv["session_id"] != "SESSION" || kv["master_key"] != "AQID" || len(kv) != 3 {
		t.Fatalf("%+v", kv)
	}
	for _, v := range kv {
		if strings.Contains(v, "secret") || strings.Contains(v, "123456") {
			t.Fatalf("password or code kept: %+v", kv)
		}
	}
	if !strings.HasPrefix(kv["user"], "me@example.org (session ") || MegaUser(kv) != "me@example.org" {
		t.Fatalf("user %q, shown %q", kv["user"], MegaUser(kv))
	}

	for msg, want := range map[string]error{
		"Object (typically, node or user) not found":        ErrMegaWrong,
		"Multi-factor authentication required":              ErrMegaNeedsCode,
		"The upload failed. Please restart it from scratch": ErrMegaCode,
		"User blocked":       ErrMegaBlocked,
		"Rate limit reached": ErrMegaWait,
	} {
		megaLogin = func(context.Context, Credentials) (string, []byte, error) { return "", nil, errors.New(msg) }
		if _, err := MegaSession(context.Background(), c); !errors.Is(err, want) {
			t.Errorf("%q: %v", msg, err)
		}
	}
}

// Connections made with a password before keep it only until rclone has a
// session.
func TestMegaPasswordIsForgottenOnceThereIsASession(t *testing.T) {
	var saved Sections
	s := New(Sections{
		"m1": {"type": "mega", "user": "a@example.org", "pass": "obscured", "session_id": "S", "master_key": "K"},
		"m2": {"type": "mega", "user": "b@example.org", "pass": "obscured"},
	}, func(x Sections) error { saved = x; return nil })
	if _, ok := s.GetValue("m1", "pass"); ok {
		t.Fatal("m1 keeps its password next to a session")
	}
	if _, ok := s.GetValue("m2", "pass"); !ok {
		t.Fatal("m2 has no session yet and needs its password once")
	}
	// rclone signs in and keeps the session, then saves.
	s.SetValue("m2", "session_id", "S2")
	s.SetValue("m2", "master_key", "K2")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if _, ok := saved["m2"]["pass"]; ok {
		t.Fatal("the saved m2 still has its password")
	}
}
