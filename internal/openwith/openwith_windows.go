// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package openwith

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

// Supported: the Windows Explorer.
const Supported = true

// root is replaced in the test, which leaves the real entries alone.
var root = `Software\Classes`

// kinds are files of every kind, folders and drives.
var kinds = []string{`*`, "Directory", "Drive"}

func (e Entry) path(kind string) string { return root + `\` + kind + `\shell\` + e.Key }

func (e Entry) state() (bool, string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, e.path(kinds[0])+`\command`, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	defer k.Close()
	v, _, err := k.GetStringValue("")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return false, "", err
	}
	return true, v, nil
}

// Set adds the entry or takes it away.
func (e Entry) Set(on bool) error {
	var errs []error
	for _, kind := range kinds {
		if on {
			errs = append(errs, e.add(e.path(kind)))
			continue
		}
		for _, key := range []string{e.path(kind) + `\command`, e.path(kind)} {
			if err := registry.DeleteKey(registry.CURRENT_USER, key); err != nil && !errors.Is(err, registry.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (e Entry) add(path string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	// Single: with ten files marked Windows would start the program ten times.
	for name, v := range map[string]string{"": e.Text, "Icon": "\"" + e.Exe + "\",0", "MultiSelectModel": "Single"} {
		if err := k.SetStringValue(name, v); err != nil {
			return err
		}
	}
	c, _, err := registry.CreateKey(registry.CURRENT_USER, path+`\command`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.SetStringValue("", e.command())
}
