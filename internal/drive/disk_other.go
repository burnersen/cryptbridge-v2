// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

//go:build !windows

package drive

// markedHidden: Linux hides by the name (dotted).
func markedHidden(string) map[string]bool { return nil }
