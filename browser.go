// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"log/slog"

	"github.com/burnersen/CryptCentral/internal/browsers"
)

// openBrowser opens url in the browser chosen in the settings (id), or in
// the default browser. Without a desktop it fails quietly: the address is
// on screen.
func openBrowser(url, id string, logger *slog.Logger) {
	if err := browsers.Open(url, id); err != nil {
		logger.Warn("open browser", "err", err)
	}
}
