// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package openwith

// Supported: file managers of Linux each have a way of their own.
const Supported = false

func (e Entry) state() (bool, string, error) { return false, "", nil }

// Set does nothing here.
func (e Entry) Set(on bool) error { return nil }
