// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"testing"

	"github.com/burnersen/CryptCentral/internal/keyring"
)

// The browser the cookies come from is kept with them, for every host of
// the site, and goes when cookies without it take their place.
func TestLoginAgent(t *testing.T) {
	a := freshApp(t)
	const cookie = ".example.org\tTRUE\t/\tTRUE\t0\tsession\tx\n"
	const agent = "Mozilla/5.0 (X11; Linux x86_64; rv:150.0) Gecko/20100101 Firefox/150.0"
	for _, c := range []struct{ text, host, want string }{
		{"# User-Agent: " + agent + "\n" + cookie, "www.example.org", agent},
		{"# User-Agent: " + agent + "\n" + cookie, "example.com", ""},
		{cookie, "www.example.org", ""},
	} {
		if _, _, err := a.SaveLogins(c.text, ""); err != nil {
			t.Fatal(err)
		}
		if got := a.LoginAgent(c.host); got != c.want {
			t.Errorf("%s: %q, not %q", c.host, got, c.want)
		}
	}
}

// An entry of an earlier version under "www.zdf.de" does not stay beside
// the new one of the site: its old cookies would win in the download.
func TestSaveLoginsReplacesOldNames(t *testing.T) {
	a := freshApp(t)
	k, err := a.keyringOrErr()
	if err != nil {
		t.Fatal(err)
	}
	old := keyring.Login{Cookies: "www.zdf.de\tFALSE\t/\tTRUE\t0\tsession\told"}
	if err := k.Update(func(d *keyring.Data) error {
		d.Logins = map[string]keyring.Login{"www.zdf.de": old, "www.ard.de": old}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.SaveLogins(".zdf.de\tTRUE\t/\tTRUE\t0\tlogin\tx\nwww.zdf.de\tFALSE\t/\tTRUE\t0\tsession\tnew\n", ""); err != nil {
		t.Fatal(err)
	}
	got := k.Data().Logins
	if len(got) != 2 || got["zdf.de"].Cookies == "" || got["www.ard.de"].Cookies == "" {
		t.Errorf("kept: %v", got)
	}
}
