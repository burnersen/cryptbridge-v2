// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	"github.com/burnersen/CryptCentral/internal/userr"
	"github.com/burnersen/CryptCentral/internal/vault"
)

// AddFolder adds an ordinary folder of this computer, without encryption
// (0.42): it stands in the list beside the vaults and the page does the
// same with it. Nothing is written into it.
func (a *App) AddFolder(name, path string) (VaultInfo, error) {
	k, err := a.keyringOrErr()
	if err != nil {
		return VaultInfo{}, err
	}
	s := VaultSpec{Name: name, Location: vault.Location{Path: path}, plain: true}
	if err := s.check(); err != nil {
		return VaultInfo{}, userr.Wrap(err, http.StatusBadRequest, "Choose the folder.", "A folder on this computer needs its full path, like D:\\Films or /home/me/Films.")
	}
	dir := s.Location.CleanPath()
	st, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return VaultInfo{}, errFolderMissing(dir)
	case err != nil:
		return VaultInfo{}, userr.Wrap(err, http.StatusBadRequest, "The folder could not be read.", "The log has the details.")
	case !st.IsDir():
		return VaultInfo{}, userr.New(http.StatusBadRequest, "This is a file, not a folder.", "Choose the folder it lies in.")
	}
	if f, err := os.Open(dir); err != nil {
		return VaultInfo{}, userr.Wrap(err, http.StatusForbidden, "The folder could not be read.", "This program has no right to open it.")
	} else {
		_ = f.Close() // ignore: read only
	}
	// A vault opened as an ordinary folder shows only names nobody can
	// read, and changes there would damage it.
	if vault.FolderLooksEncrypted(dir) {
		return VaultInfo{}, userr.New(http.StatusConflict, "This folder is an encrypted vault.", "Add it with \"Add vault\", then you see its files.")
	}
	s.Location.Path = filepath.Clean(dir)
	added, err := a.saveNewVault(k, s)
	if err != nil {
		return VaultInfo{}, err
	}
	a.log.Info("folder without encryption added", "vault", added.ID, "where", s.Location.String())
	return added, nil
}
