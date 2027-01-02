// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package access

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// The test values of RFC 6238, appendix B (SHA-1, the last six digits).
func TestCodesOfTheStandard(t *testing.T) {
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		if got := totpCode([]byte("12345678901234567890"), at/totpStep); got != want {
			t.Errorf("at %d: %s, want %s", at, got, want)
		}
	}
}

func TestStepTakesEachCodeOnce(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	secret, err := NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	code := func(at time.Time) string {
		c, err := CodeAt(secret, at)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if _, _, err := StartStep(secret, code(now.Add(10*time.Minute)), now); !errors.Is(err, ErrWrongCode) {
		t.Fatalf("a wrong first code: %v", err)
	}
	s, spare, err := StartStep(secret, code(now), now)
	if err != nil || len(spare) != spareCodes || !s.On() {
		t.Fatalf("start: %v %v", spare, err)
	}
	check := func(what, c string, at time.Time, want error) {
		t.Helper()
		if err := s.Check(c, at); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", what, err, want)
		}
	}
	check("the first code again", code(now), now, ErrWrongCode)
	check("no code", " ", now, ErrNeedsCode)
	next := now.Add(30 * time.Second)
	check("the next code, with a gap", code(next)[:3]+" "+code(next)[3:], next, nil)
	check("a code too old", code(now), next.Add(5*time.Minute), ErrWrongCode)
	check("a spare code", spare[3], next, nil)
	check("the same spare code", spare[3], next, ErrWrongCode)
	if len(s.Spare) != spareCodes-1 {
		t.Errorf("spare codes left: %d", len(s.Spare))
	}

	s.Trust("token", now)
	if !s.Knows("token", now.Add(TrustTime-time.Hour)) || s.Knows("token", now.Add(TrustTime)) || s.Knows("other", now) || s.Knows("", now) {
		t.Error("remembered devices")
	}
	for i := range 2 * maxTrusted {
		s.Trust(strings.Repeat("x", i+1), now)
	}
	if len(s.Trusted) != maxTrusted {
		t.Errorf("%d remembered devices", len(s.Trusted))
	}
}

func TestStreamingPasswords(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	a := Account{ID: "a"}
	pw, err := a.AddPlayer("tv", " Apple TV ", 0, now)
	if err != nil || len(pw) != 19 {
		t.Fatalf("%q %v", pw, err)
	}
	week, err := a.AddPlayer("guest", "Guest", 7, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, typed := range []string{pw, strings.ToUpper(pw), strings.ReplaceAll(pw, "-", ""), strings.ReplaceAll(pw, "-", " ")} {
		if p, ok := a.Player(typed); !ok || p.ID != "tv" || p.Name != "Apple TV" || !p.Works(now.AddDate(20, 0, 0)) {
			t.Errorf("%q: %v %v", typed, p, ok)
		}
	}
	if p, _ := a.Player(week); !p.Works(now.AddDate(0, 0, 6)) || p.Works(now.AddDate(0, 0, 7)) {
		t.Error("the end of its time")
	}
	for _, wrong := range []string{"", pw[1:], "abcd-efgh-jkmn-pqr1", strings.Repeat("a", 5000)} {
		if _, ok := a.Player(wrong); ok {
			t.Errorf("%q is taken", wrong)
		}
	}
	if !a.RemovePlayer("tv") || a.RemovePlayer("tv") || len(a.ListPlayers()) != 1 {
		t.Error("taking back")
	}
	if p, ok := a.Player(pw); !ok || p.Works(now) {
		t.Error("one taken back is still known, and does not work")
	}
	for i := range 3 * MaxPlayers {
		id := strings.Repeat("i", i+1)
		if _, err := a.AddPlayer(id, "x", 0, now); err != nil {
			t.Fatal(err)
		}
		a.RemovePlayer(id)
	}
	if len(a.Players) != maxGone+1 {
		t.Errorf("%d kept", len(a.Players))
	}
	for range MaxPlayers - 1 {
		if _, err := a.AddPlayer("n", "x", 0, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.AddPlayer("n", "x", 0, now); !errors.Is(err, ErrTooMany) {
		t.Errorf("one too many: %v", err)
	}
}

func TestCloneIsDeep(t *testing.T) {
	a := Account{Rules: []Rule{{Path: "a"}}, Players: []Player{{ID: "a"}}, Step: SecondStep{Spare: []string{"a"}, Trusted: []Trust{{Hash: "a"}}}}
	b := a.Clone()
	b.Rules[0].Path, b.Players[0].ID, b.Step.Spare[0], b.Step.Trusted[0].Hash = "b", "b", "b", "b"
	if a.Rules[0].Path != "a" || a.Players[0].ID != "a" || !slices.Equal(a.Step.Spare, []string{"a"}) || a.Step.Trusted[0].Hash != "a" {
		t.Error("a change of the copy changed the account")
	}
}

// A key the user brings along: however it is written, the codes are those
// of the other program; what gives other codes is refused.
func TestOwnSecret(t *testing.T) {
	const key = "JBSWY3DPEHPK3PXP"
	for _, typed := range []string{key, " jbsw y3dp-ehpk 3pxp ", key + "====",
		"otpauth://totp/Other:me?secret=" + key + "&issuer=Other",
		"otpauth://totp/x?secret=" + strings.ToLower(key) + "&algorithm=SHA1&digits=6&period=30"} {
		got, err := OwnSecret(typed)
		if err != nil || got != key {
			t.Errorf("%q: %q %v", typed, got, err)
		}
	}
	for _, typed := range []string{"", "123456", "JBSWY3DP", "JBSWY3DPEHPK3PX1", key + "A", "my own secret", strings.Repeat(key, 9),
		"otpauth://hotp/x?secret=" + key, "otpauth://totp/x?secret=" + key + "&digits=8", "otpauth://totp/x?secret=" + key + "&period=60",
		"otpauth://totp/x?secret=" + key + "&algorithm=SHA256", "otpauth://totp/x"} {
		if got, err := OwnSecret(typed); err != ErrBadSecret {
			t.Errorf("%q was taken: %q %v", typed, got, err)
		}
	}
	// 16 characters are enough for the whole way.
	now := time.Unix(1_800_000_000, 0)
	code, err := CodeAt(key, now)
	if err != nil {
		t.Fatal(err)
	}
	s, _, err := StartStep(key, code, now)
	if err != nil || !s.On() {
		t.Fatalf("%+v %v", s, err)
	}
}
