// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

//go:build !linux && !windows

package mount

import "github.com/rclone/rclone/cmd/mountlib"

const method = "none"

// Check: drives are made for Windows and Linux only.
func Check() Support { return Support{Missing: MissingSystem} }

func preparePoint(point string) (string, bool, error) { return "", false, ErrNoMethod }

func removePoint(string, bool) {}

func forceUnmount(string) error { return ErrNoMethod }

func setOptions(*mountlib.Options, string) {}

// FreeLetters: no drive letters here.
func FreeLetters() []string { return nil }
