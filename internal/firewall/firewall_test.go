// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package firewall

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, c := range []struct {
		out  string
		want Status
	}{
		{"", Status{Supported: true}},
		{"rule|CryptCentral (home network)|Allow|Private|47824\r\nnet|Private\r\n", Status{Supported: true, Rule: true}},
		{"rule|CryptCentral (home network)|Allow|Private|8080\nnet|Private", Status{Supported: true}},
		{"rule|cryptcentral.exe|Block|Private, Public|Any\nrule|CryptCentral (home network)|Allow|Private|47824", Status{Supported: true, Blocked: true, Rule: true}},
		{"rule|cryptcentral.exe|Allow|Private, Public|Any\nnet|Public\nnet|Private", Status{Supported: true, Wide: true, Public: true}},
		{"rule|x|Allow|Any|Any", Status{Supported: true, Wide: true}},
	} {
		if got := parse(c.out, 47824); got != c.want {
			t.Errorf("%q: got %+v, want %+v", c.out, got, c.want)
		}
	}
	if !(Status{}).OK() || (Status{Supported: true, Rule: true, Wide: true}).OK() || !(Status{Supported: true, Rule: true, Public: true}).OK() {
		t.Error("OK is wrong")
	}
}

func TestScriptsQuoteThePath(t *testing.T) {
	exe := `C:\Tools\It's mine\cryptcentral.exe`
	for _, s := range []string{checkScript(exe), allowScript(exe, 47824)} {
		if !strings.Contains(s, `$exe = 'C:\Tools\It''s mine\cryptcentral.exe'`) {
			t.Errorf("path not quoted:\n%s", s)
		}
	}
	if !strings.Contains(allowScript(exe, 47824), "-LocalPort 47824 -Profile Private -RemoteAddress LocalSubnet") {
		t.Error("rule is not limited to the home network")
	}
}
