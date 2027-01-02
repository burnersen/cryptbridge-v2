// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	rfs "github.com/rclone/rclone/fs"

	"github.com/burnersen/CryptCentral/internal/disks"
	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/tuning"
	"github.com/burnersen/CryptCentral/internal/vault"
)

// "This computer" (0.60, the user's wish: to look into every drive as in
// the file manager, with nothing to set up): every disk is there by itself
// under an ID of its own, "disk-c" on Windows, "disk-root" on Linux. It is
// in no list of the keyring, so nothing that goes through the vaults meets
// it: no search through all vaults, no WebDAV, no drive, no ticks. Only the
// owner and administrators get there (server: remote.go).

const (
	diskPrefix = "disk-"
	diskRoot   = diskPrefix + "root" // the one of Linux
)

// IsDisk reports whether id is a disk of this computer, not a vault.
func IsDisk(id string) bool { return strings.HasPrefix(id, diskPrefix) }

func diskID(root string) string {
	if v := filepath.VolumeName(root); len(v) == 2 {
		return diskPrefix + strings.ToLower(v[:1])
	}
	return diskRoot
}

// rootOfDisk is where the disk id begins; "": there is none now.
func (a *App) rootOfDisk(id string) string {
	if a.opt.DiskRoot != "" {
		if id == diskRoot {
			return a.opt.DiskRoot
		}
		return ""
	}
	root := "/"
	if id != diskRoot {
		letter := strings.TrimPrefix(id, diskPrefix)
		if len(letter) != 1 || letter[0] < 'a' || letter[0] > 'z' {
			return ""
		}
		root = strings.ToUpper(letter) + `:\`
	}
	if !disks.Exists(root) {
		return ""
	}
	return root
}

// DiskInfo is one entry of "This computer": a folder Path of the disk ID.
type DiskInfo struct {
	ID    string `json:"id"`
	Path  string `json:"path"` // "" for a whole disk
	Kind  string `json:"kind"` // home, disk, stick, net, system
	Name  string `json:"name"` // "C:", or the folder it is mounted at
	Label string `json:"label,omitempty"`
	Where string `json:"where"` // the full path
	// Trash: what is deleted there most likely goes into the trash of the
	// computer. Only deleting itself asks the disk (drive.TrashFor): on
	// Linux that makes the trash where there is none yet.
	Trash bool   `json:"trash"`
	Space *Space `json:"space,omitempty"`
}

// Disks lists the disks and the home folder of this computer as they are
// now; the drives of this program are left out, they are vaults.
func (a *App) Disks() []DiskInfo {
	out := []DiskInfo{}
	if root := a.opt.DiskRoot; root != "" {
		return append(out, DiskInfo{ID: diskRoot, Kind: disks.System, Where: root, Trash: true})
	}
	a.pokeDiskSearch() // what is shown now can be searched soon
	for _, p := range disks.List(a.isOwnDrive) {
		d := DiskInfo{ID: diskID(p.Root), Kind: p.Kind, Name: p.Name, Label: p.Label, Where: p.Path,
			Trash: p.Kind != disks.Removable && p.Kind != disks.Network}
		if rel, err := filepath.Rel(p.Root, p.Path); err == nil && rel != "." {
			d.Path = filepath.ToSlash(rel)
		}
		if p.Total > 0 {
			d.Space = &Space{Total: p.Total, Free: p.Free, Used: p.Total - p.Free, At: a.now()}
		}
		out = append(out, d)
	}
	return out
}

// DiskName is what the disk id is called; "": there is none now.
func (a *App) DiskName(id string) string {
	root := a.rootOfDisk(id)
	if root == "" || a.isOwnDrive(root) {
		return ""
	}
	return strings.TrimSuffix(root, `\`)
}

// ownDrives are the places vaults are connected at now.
func (a *App) ownDrives() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, 0, len(a.mounts))
	for _, m := range a.mounts {
		p := m.Point
		if len(p) == 2 && p[1] == ':' {
			p += `\` // the whole letter
		}
		out = append(out, p)
	}
	return out
}

func (a *App) isOwnDrive(mount string) bool {
	return slices.ContainsFunc(a.ownDrives(), func(p string) bool {
		return strings.EqualFold(filepath.Clean(p), filepath.Clean(mount))
	})
}

// diskOf is the disk id as an entry of the list would be.
func (a *App) diskOf(id string) (keyring.Vault, bool) {
	root := a.rootOfDisk(id)
	if root == "" || a.isOwnDrive(root) {
		return keyring.Vault{}, false
	}
	return keyring.Vault{ID: id, Name: a.DiskName(id), Location: vault.Location{Path: root}, Plain: true, Profile: tuning.Films}, true
}

func (a *App) openDisk(ctx context.Context, v keyring.Vault) (rfs.Fs, error) {
	f, err := drive.Disk(ctx, v.Location.Path, &drive.Guard{
		Mounts: a.ownDrives, Keep: a.vaultFolders, System: systemPlaces,
		// Keyring, sign-ins and what the cache holds decrypted: whoever
		// wants to see that needs the master password, not a file manager.
		Closed: func() []string { return []string{a.opt.DataDir} },
	})
	if err != nil {
		return nil, rcloneErr(err, v.Location.String())
	}
	return f, nil
}

// vaultFolders are the folders of this computer encrypted vaults lie in.
func (a *App) vaultFolders() []string {
	k, err := a.keyringOrErr()
	if err != nil {
		return nil
	}
	var out []string
	for _, v := range k.Data().Vaults {
		if !v.Plain && v.Location.IsLocal() {
			out = append(out, v.Location.CleanPath())
		}
	}
	return out
}
