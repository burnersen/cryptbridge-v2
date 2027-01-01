// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package reveal

import "testing"

func TestShowLine(t *testing.T) {
	for path, want := range map[string]string{
		`D:\Videos\Film, Teil 1.mkv`: `/select,"D:\Videos\Film, Teil 1.mkv"`,
		`D:\Videos\`:                 `/select,"D:\Videos"`,
		`D:\`:                        `"D:\\"`,
	} {
		if got, err := showLine(path); err != nil || got != want {
			t.Errorf("%s: %q, %v", path, got, err)
		}
	}
	for _, bad := range []string{"", `Videos\a.mkv`, `D:\a" /x "b`} {
		if got, err := showLine(bad); err == nil {
			t.Errorf("%q: %q", bad, got)
		}
	}
}
