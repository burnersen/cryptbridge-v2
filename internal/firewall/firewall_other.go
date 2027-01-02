// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package firewall

import "context"

// Check: no rule of the program here (see the package comment).
func Check(ctx context.Context, exe string, port int) (Status, error) { return Status{}, nil }

// Allow does nothing here.
func Allow(ctx context.Context, exe string, port int) error { return nil }
