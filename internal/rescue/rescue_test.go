// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package rescue

import (
	"bytes"
	"testing"
)

// The file must be whole, and it must forbid itself every connection.
func TestPage(t *testing.T) {
	p := Page()
	if len(p) < 100<<10 || !bytes.HasPrefix(p, []byte("<!DOCTYPE html>")) || !bytes.Contains(p, []byte("</html>")) {
		t.Fatalf("the rescue file is not whole: %d bytes", len(p))
	}
	for _, want := range []string{"default-src 'none'", "CryptCentral Rescue"} {
		if !bytes.Contains(p, []byte(want)) {
			t.Errorf("the rescue file lacks %q", want)
		}
	}
	for _, bad := range []string{"{{SCRIPT}}", "{{STYLE}}", "connect-src"} {
		if bytes.Contains(p, []byte(bad)) {
			t.Errorf("the rescue file contains %q", bad)
		}
	}
}
