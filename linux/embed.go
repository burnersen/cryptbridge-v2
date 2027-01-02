// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package linux carries the setup of a Linux server (setup.sh) inside the
// program, so that one file is all a server needs: "cryptcentral setup"
// runs this script (setupscript.go in the main package). The script stays
// a shell script with its own tests (tests/setup_test.sh, shellcheck).
package linux

import _ "embed" // the script below

// Setup is setup.sh as it was when the program was built.
//
//go:embed setup.sh
var Setup []byte
