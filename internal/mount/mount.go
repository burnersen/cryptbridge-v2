// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package mount shows an opened vault as a drive: a drive letter on
// Windows (WinFsp, rclone's "cmount"), a folder on Linux (FUSE, rclone's
// "mount"). It mounts the VFS the page uses already, so the drive and the
// page see the same files and share one cache.
//
// Windows builds need the build tag cmount (rclone keeps cmount behind
// it); without it Support says so. WinFsp itself is a separate install
// (winfsp.go).
package mount

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/rclone/rclone/cmd/mountlib"
	"github.com/rclone/rclone/vfs"
)

// What is missing for drives, as Support reports it.
const (
	MissingNothing = ""
	MissingWinFsp  = "winfsp" // Windows: WinFsp is not installed
	MissingFuse    = "fuse"   // Linux: fusermount3 (package fuse3) is missing
	MissingBuild   = "build"  // this build has no mount method
	MissingSystem  = "system" // not on this operating system
)

// Support tells whether drives work here, and if not, what is missing.
type Support struct {
	OK         bool   `json:"ok"`
	Missing    string `json:"missing"`
	CanInstall bool   `json:"canInstall"` // the program can fetch and start the installer
	Letters    bool   `json:"letters"`    // drive letters (Windows) instead of folders
}

// Mounted is a vault shown as a drive.
type Mounted struct {
	Point   string
	vfs     *vfs.VFS
	unmount func() error
	created bool // preparePoint made the folder; it goes again with the drive
	stopMu  sync.Mutex
	stopped bool
	done    chan struct{}
	mu      sync.Mutex
	err     error // why the mount ended, if not by Unmount
	ended   bool  // by Unmount
}

// deviceName is the source of the drive in the system's list of mounts.
const deviceName = "cryptcentral"

// Why a place for a drive was refused.
var (
	ErrLetterInUse = errors.New("the drive letter is in use")             // Windows
	ErrBadLetter   = errors.New("the drive letter must be one of D to Z") // Windows
	ErrNotEmpty    = errors.New("the folder is not empty")                // Linux
	ErrNotAbsolute = errors.New("not a full path")                        // Linux
)

// ErrNoMethod: the build has no mount method (see Support).
var ErrNoMethod = errors.New("this build cannot mount drives")

// ErrVFSClosed: the vault was closed while its drive was being connected.
var ErrVFSClosed = errors.New("the vault was closed meanwhile")

// endWait is how long Unmount waits for the file system to report the end.
const endWait = 10 * time.Second

// Mount shows v at point, a drive letter like "Z:" on Windows or an empty
// folder on Linux. volumeName is the name the file manager shows.
//
// rclone's unmount shuts the VFS down. The page keeps using it, so the
// drive takes a reference of its own (VFS.Hold), and unmounting only gives
// that back.
func Mount(v *vfs.VFS, point, volumeName string) (*Mounted, error) {
	_, fn := mountlib.ResolveMountMethod(method)
	if fn == nil {
		return nil, ErrNoMethod
	}
	point, created, err := preparePoint(point)
	if err != nil {
		return nil, err
	}
	if !v.Hold() {
		removePoint(point, created)
		return nil, ErrVFSClosed
	}
	opt := mountlib.Opt // rclone's defaults; rclone's own mount command sets these two
	opt.DeviceName = deviceName
	setOptions(&opt, volumeName)
	errChan, unmount, actual, err := fn(v, point, &opt)
	if err != nil {
		v.Shutdown() // gives the reference back
		removePoint(point, created)
		return nil, fmt.Errorf("mount %s: %w", point, err)
	}
	if actual != "" {
		point = actual
	}
	m := &Mounted{Point: point, vfs: v, unmount: unmount, created: created, done: make(chan struct{})}
	go func() {
		err := <-errChan
		m.mu.Lock()
		if !m.ended {
			m.err = err
			if m.err == nil {
				m.err = errors.New("the drive was removed outside the program")
			}
		}
		m.mu.Unlock()
		m.release()
		removePoint(m.Point, m.created)
		close(m.done)
	}()
	return m, nil
}

// stop runs rclone's unmount. If the drive is busy (Linux: a terminal
// stands in it), it is detached lazily: it vanishes now, and the system
// lets go of it once the last file is closed. rclone's unmount gives the
// VFS reference back before it tries; when it fails, the drive still uses
// the VFS and takes the reference again, so Unmount can be tried again.
func (m *Mounted) stop() error {
	m.stopMu.Lock()
	defer m.stopMu.Unlock()
	if m.stopped {
		return nil
	}
	err := m.unmount()
	if err != nil && forceUnmount(m.Point) == nil {
		err = nil
	}
	if err != nil {
		m.vfs.Hold()
		return err
	}
	m.stopped = true
	return nil
}

// release cleans up after the file system has ended: rclone's unmount gives
// the VFS reference back; that the drive is gone already does not matter.
func (m *Mounted) release() {
	m.stopMu.Lock()
	defer m.stopMu.Unlock()
	if !m.stopped {
		_ = m.unmount() // ignore: the drive is gone already
		m.stopped = true
	}
}

// Unmount removes the drive. Uploads that have not finished stay in the
// cache of the VFS and go on while the vault is open.
func (m *Mounted) Unmount() error {
	m.mu.Lock()
	m.ended = true
	m.mu.Unlock()
	if err := m.stop(); err != nil {
		m.mu.Lock()
		m.ended = false
		m.mu.Unlock()
		return err
	}
	select {
	case <-m.done:
	case <-time.After(endWait):
	}
	return nil
}

// Done is closed when the drive is gone, by Unmount or from outside.
func (m *Mounted) Done() <-chan struct{} { return m.done }

// Err is why the drive ended, if something else than Unmount ended it.
func (m *Mounted) Err() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.err
}
