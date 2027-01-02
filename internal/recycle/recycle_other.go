// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

//go:build !windows && !linux

package recycle

func has(string) bool { return false }

func move(string) error { return ErrNoTrash }
