// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

//go:build !windows

package firewall

import "context"

// Check: no rule of the program here (see the package comment).
func Check(ctx context.Context, exe string, port int) (Status, error) { return Status{}, nil }

// Allow does nothing here.
func Allow(ctx context.Context, exe string, port int) error { return nil }
