// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package firstcb

import "errors"

// Unprotect: the settings are protected by Windows and open only there. A
// test puts its own function here.
var Unprotect = func([]byte) ([]byte, error) {
	return nil, errors.New("the settings of the first CryptBridge open only on Windows")
}
