// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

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
		{"rule|CryptBridge-v2 (home network)|Allow|Private|47824\r\nnet|Private\r\n", Status{Supported: true, Rule: true}},
		{"rule|CryptBridge-v2 (home network)|Allow|Private|8080\nnet|Private", Status{Supported: true}},
		{"rule|cryptbridge-v2.exe|Block|Private, Public|Any\nrule|CryptBridge-v2 (home network)|Allow|Private|47824", Status{Supported: true, Blocked: true, Rule: true}},
		{"rule|cryptbridge-v2.exe|Allow|Private, Public|Any\nnet|Public\nnet|Private", Status{Supported: true, Wide: true, Public: true}},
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
	exe := `C:\Users\O'Neil\CryptBridge-v2\cryptbridge-v2.exe`
	for _, s := range []string{checkScript(exe), allowScript(exe, 47824)} {
		if !strings.Contains(s, `$exe = 'C:\Users\O''Neil\CryptBridge-v2\cryptbridge-v2.exe'`) {
			t.Errorf("path not quoted:\n%s", s)
		}
	}
	if !strings.Contains(allowScript(exe, 47824), "-LocalPort 47824 -Profile Private -RemoteAddress LocalSubnet") {
		t.Error("rule is not limited to the home network")
	}
}
