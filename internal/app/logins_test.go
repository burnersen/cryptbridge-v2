// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package app

import "testing"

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
		if _, err := a.SaveLogins(c.text); err != nil {
			t.Fatal(err)
		}
		if got := a.LoginAgent(c.host); got != c.want {
			t.Errorf("%s: %q, not %q", c.host, got, c.want)
		}
	}
}
