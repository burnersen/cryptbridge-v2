// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package firewall lets the devices of the home network in, as CryptBridge
// did: on Windows one inbound rule for this program file and the port of
// the access from other devices, only on networks Windows counts as
// private and only from the local subnet. In a public network (a hotel,
// a café) Windows then keeps the port shut by itself.
//
// Other rules for the program file are a problem: the question Windows
// asks the first time a program listens makes rules for all ports, on
// public networks too if ticked, and "Cancel" there makes a rule that
// blocks, which wins over any rule that allows. Allow removes them all and
// makes the one rule. Linux has no such rule here: a firewall there (ufw)
// is set up by the server setup or by its owner.
package firewall

import (
	"errors"
	"strconv"
	"strings"

	"github.com/burnersen/CryptCentral/internal/oldname"
)

// RuleName is the name of the rule in the Windows firewall.
const RuleName = "CryptCentral (home network)"

// ErrDeclined: the user did not allow the change (Windows asks first).
var ErrDeclined = errors.New("the change of the firewall was not allowed")

// Status is what the firewall does with the port, for the page.
type Status struct {
	Supported bool `json:"supported"` // this system has a rule of the program (Windows)
	Rule      bool `json:"rule"`      // the rule is there and fits program file and port
	Blocked   bool `json:"blocked"`   // a rule blocks the program
	Wide      bool `json:"wide"`      // a rule lets the program in from public networks too
	Public    bool `json:"public"`    // a network of this computer counts as public
}

// OK reports whether devices of a private home network get in and no
// more.
func (s Status) OK() bool { return !s.Supported || (s.Rule && !s.Blocked && !s.Wide) }

// parse reads the lines of the check script: "rule|name|action|profile|ports"
// for every enabled inbound rule of the program file, "net|category" for
// every network.
func parse(out string, port int) Status {
	st := Status{Supported: true}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		f := strings.Split(strings.TrimSpace(line), "|")
		switch {
		case len(f) == 5 && f[0] == "rule":
			name, action, profile, ports := f[1], f[2], f[3], f[4]
			switch {
			case action == "Block":
				st.Blocked = true
			case action != "Allow":
			case strings.Contains(profile, "Public") || profile == "Any":
				st.Wide = true
			case name == RuleName && profile == "Private" && ports == strconv.Itoa(port):
				st.Rule = true
			}
		case len(f) == 2 && f[0] == "net" && f[1] == "Public":
			st.Public = true
		}
	}
	return st
}

// quote puts s into single quotes for PowerShell.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// checkScript lists the rules of the program file and the networks.
func checkScript(exe string) string {
	return `$ErrorActionPreference = 'SilentlyContinue'
$exe = ` + quote(exe) + `
foreach ($r in (Get-NetFirewallApplicationFilter -Program $exe | Get-NetFirewallRule)) {
  if ($r.Direction -ne 'Inbound' -or $r.Enabled -ne 'True') { continue }
  $pf = $r | Get-NetFirewallPortFilter
  "rule|$($r.DisplayName)|$($r.Action)|$($r.Profile)|$($pf.LocalPort -join ',')"
}
foreach ($p in Get-NetConnectionProfile) { "net|$($p.NetworkCategory)" }
`
}

// allowScript removes the inbound rules of the program file and makes the
// one of the home network. It runs as administrator.
func allowScript(exe string, port int) string {
	// The rule of before 1.0.0 stood for a program file that is gone.
	return `$ErrorActionPreference = 'Stop'
Get-NetFirewallRule -DisplayName ` + quote(oldname.Name+" (home network)") + ` -ErrorAction SilentlyContinue | Remove-NetFirewallRule
$exe = ` + quote(exe) + `
Get-NetFirewallApplicationFilter -Program $exe -ErrorAction SilentlyContinue | Get-NetFirewallRule | Where-Object { $_.Direction -eq 'Inbound' } | Remove-NetFirewallRule
Get-NetFirewallRule -DisplayName ` + quote(RuleName) + ` -ErrorAction SilentlyContinue | Remove-NetFirewallRule
New-NetFirewallRule -DisplayName ` + quote(RuleName) + ` -Direction Inbound -Action Allow -Program $exe -Protocol TCP -LocalPort ` + strconv.Itoa(port) + ` -Profile Private -RemoteAddress LocalSubnet | Out-Null
`
}
