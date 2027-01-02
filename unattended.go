// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/burnersen/CryptCentral/internal/app"
)

// A server starts unattended after a reboot: systemd hands the master
// password over as an encrypted credential (LoadCredentialEncrypted= in
// the unit the setup writes). systemd-creds encrypted it with the TPM of
// the machine if it has one, else with a key only root can read
// (/var/lib/systemd/credential.secret); systemd decrypts it for this
// service only, into a folder only the service can read
// ($CREDENTIALS_DIRECTORY), and nothing of it is on the disk in plain text.
// A copy of the disk without the machine (a backup, a stolen disk on
// another server) cannot open it.

const credentialName = "master"

// serviceMaster returns the master password the service manager handed
// over; ok is false when there is none (no service, or a desktop).
func serviceMaster() (password string, ok bool, err error) {
	dir := os.Getenv("CREDENTIALS_DIRECTORY")
	if dir == "" {
		return "", false, nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, credentialName))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", true, err
	}
	return strings.TrimRight(string(raw), "\r\n"), true, nil
}

// unlockUnattended opens the keyring with the master password of the
// service (and makes it on the very first start). It reports whether the
// program runs as such a service.
func unlockUnattended(a *app.App, logger *slog.Logger, out *output) bool {
	password, ok, err := serviceMaster()
	if !ok {
		return false
	}
	if err == nil {
		if a.HasKeyring() {
			err = a.Unlock(password)
		} else {
			err = a.Setup(password)
		}
	}
	if err != nil {
		logger.Error("unattended unlock failed", "err", err)
		out.Warn("The master password of the service does not open the keyring. Unlock it on the page; to store the new one, run: sudo cryptcentral-setup master")
		return true
	}
	logger.Info("unlocked by the service")
	out.OK("Unlocked by the service: the vaults open by themselves.")
	return true
}
