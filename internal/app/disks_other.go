// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

//go:build !windows

package app

// systemPlaces look like files, but are the running system: shown and read,
// never changed nor walked through.
var systemPlaces = []string{"/proc", "/sys", "/dev"}
