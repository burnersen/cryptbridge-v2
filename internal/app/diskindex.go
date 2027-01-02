// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/burnersen/CryptCentral/internal/disks"
	"github.com/burnersen/CryptCentral/internal/drive"
)

// The search over the whole computer (0.69, the user's wish): every disk of
// "This computer" has an index (drive.DiskIndex) as long as it is there and
// the search is switched on. Which disks there are is looked up now and
// then: sticks come and go.

// DiskSearch is what the owner chose.
type DiskSearch struct {
	On      bool `json:"on"`
	System  bool `json:"system"`  // also the folders of the system and of installed programs
	Network bool `json:"network"` // also network drives and the drives of clouds
}

const (
	// diskSearchAfter: the program starts first, and what is connected on
	// the start; whoever searches does not wait for it.
	diskSearchAfter = 8 * time.Second
	diskSearchLook  = 20 * time.Second
	// The letters of the drives are looked at each time, the drives
	// themselves only now and then (a card in a reader has no letter of its
	// own): a hard disk that sleeps may go on sleeping.
	diskSearchDrives = 3 * time.Minute
)

// SetDiskSearch switches the search over the disks. busy says whether
// something plays now: then nothing else reads the disks faster than it must.
func (a *App) SetDiskSearch(c DiskSearch, busy func() bool) {
	a.mu.Lock()
	a.diskSearch, a.diskBusy = c, busy
	a.mu.Unlock()
	a.pokeDiskSearch()
}

// endDiskSearch: no index is made any more.
func (a *App) endDiskSearch() {
	a.diskMu.Lock()
	a.diskEnd = true
	a.diskMu.Unlock()
}

func (a *App) pokeDiskSearch() {
	select {
	case a.diskPoke <- struct{}{}:
	default:
	}
}

// watchDiskSearch keeps the indexes as they were chosen.
func (a *App) watchDiskSearch() {
	if !a.opt.IndexDisks {
		return
	}
	wait := time.NewTimer(diskSearchAfter)
	defer wait.Stop()
	last, looked := "", time.Time{}
	for {
		asked := false
		select {
		case <-a.ctx.Done():
			return
		case <-a.diskPoke:
			asked = true
		case <-wait.C:
		}
		if now := disks.Drives(); asked || now != last || time.Since(looked) > diskSearchDrives {
			last, looked = now, time.Now()
			a.syncDiskSearch()
		}
		wait.Reset(diskSearchLook)
	}
}

// searchedDisk is a disk that has an index now.
type searchedDisk struct {
	id     string
	choice DiskSearch // it was made with
	serial string
}

func (a *App) syncDiskSearch() {
	a.diskMu.Lock()
	defer a.diskMu.Unlock()
	k, err := a.keyringOrErr()
	if err != nil || a.diskEnd {
		return
	}
	a.mu.Lock()
	c, busy := a.diskSearch, a.diskBusy
	a.mu.Unlock()
	want := map[string]disks.Place{}
	skip := map[string]string{}
	var places []disks.Place
	if root := a.opt.DiskRoot; root != "" {
		places = []disks.Place{{Kind: disks.System, Root: root, Path: root}}
	} else if c.On {
		places = disks.List(a.isOwnDrive)
	}
	for _, p := range places {
		id := diskID(p.Root)
		if a.opt.DiskRoot != "" { // on Windows, too
			id = diskRoot
		}
		switch {
		case !c.On || p.Path != p.Root:
		case p.Slow && !c.Network:
			skip[id] = p.Kind
		default:
			want[id] = p
		}
	}
	a.mu.Lock()
	had := a.searched
	a.mu.Unlock()
	now := make([]searchedDisk, 0, len(want))
	for _, s := range had {
		if p, ok := want[s.id]; ok && s.choice == c && s.serial == p.Serial {
			now = append(now, s)
			delete(want, s.id)
			continue
		}
		a.mu.Lock()
		d := a.open[s.id]
		a.mu.Unlock()
		if d != nil {
			d.KeepDiskIndex(nil)
		}
	}
	for id, p := range want {
		d, err := a.Drive(id)
		if err != nil {
			a.log.Warn("search over the computer: disk left out", "disk", id, "err", err)
			continue
		}
		d.KeepDiskIndex(drive.NewDiskIndex(a.ctx, d, drive.DiskIndexOptions{
			Leave: func() []string { return a.leftOut(p, c) },
			Never: func() []string { return neverCounted(c) },
			Watch: !p.Unplugs, Slow: c.Network, Busy: busy,
			Mark:  strings.Join([]string{p.Serial, p.Root}, " "),
			Store: a.indexStore(k, id),
		}))
		now = append(now, searchedDisk{id, c, p.Serial})
	}
	a.mu.Lock()
	a.searched, a.skipped = now, skip
	a.mu.Unlock()
	if !c.On {
		a.forgetDiskIndexes()
	}
}

// forgetDiskIndexes removes what was kept: switched off is off.
func (a *App) forgetDiskIndexes() {
	old, _ := filepath.Glob(a.indexPath(diskPrefix + "*")) // ignore: a right pattern
	for _, p := range old {
		if err := os.Remove(p); err != nil {
			a.log.Warn("index of a disk not removed", "err", err)
		}
	}
}

// leftOut are the folders of the disk p that are not searched.
func (a *App) leftOut(p disks.Place, c DiskSearch) []string {
	if a.opt.DiskRoot != "" {
		return nil
	}
	var out []string
	if runtime.GOOS == "windows" {
		for _, name := range []string{"$WinREAgent", "$Windows.~BT", "$Windows.~WS", "Config.Msi", "Recovery"} {
			out = append(out, p.Root+name)
		}
		if !c.System && strings.EqualFold(p.Root, os.Getenv("SystemDrive")+`\`) {
			for _, name := range []string{"Windows", "Windows.old", "Program Files", "Program Files (x86)", "ProgramData", "PerfLogs", "MSOCache"} {
				out = append(out, p.Root+name)
			}
		}
		return out
	}
	out = append(out, "/run")
	if !c.System {
		out = append(out, "/boot", "/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32", "/snap", "/nix", "/var/lib", "/var/cache", "/var/snap")
	}
	if !c.Network {
		out = append(out, disks.Networks()...)
	}
	return out
}

// neverCounted are the folders left out that do not even get a size: they
// take no room on a disk of this computer.
func neverCounted(c DiskSearch) []string {
	if runtime.GOOS == "windows" {
		return nil // the index itself knows what is mounted
	}
	if c.Network {
		return []string{"/run"}
	}
	return append([]string{"/run"}, disks.Networks()...)
}

// DiskSearchState is what the page shows about the search over the computer.
type DiskSearchState struct {
	DiskSearch
	// Ready: there is an index of at least one disk.
	Ready   bool           `json:"ready"`
	Files   int            `json:"files"`
	Checked int64          `json:"checked"` // the oldest of the disks, Unix seconds; 0: one was never read to the end
	Reading bool           `json:"reading"`
	LeftOut bool           `json:"leftOut"`
	Disks   []SearchedDisk `json:"disks"`
}

// SearchedDisk is one disk with an index, or one that is left out.
type SearchedDisk struct {
	ID   string `json:"id"`
	Live bool   `json:"live"`           // its changes are reported
	Skip string `json:"skip,omitempty"` // the kind of a disk that is left out
}

// DiskSearchState says how far the indexes are.
func (a *App) DiskSearchState() DiskSearchState {
	a.mu.Lock()
	out := DiskSearchState{DiskSearch: a.diskSearch, Disks: []SearchedDisk{}}
	searched, skipped := a.searched, a.skipped
	a.mu.Unlock()
	never := false
	for _, s := range searched {
		ix := a.diskIndexOf(s.id)
		if ix == nil {
			continue
		}
		st := ix.State()
		out.Ready = true
		out.Files += st.Files
		out.Reading = out.Reading || st.Reading
		out.LeftOut = out.LeftOut || st.LeftOut
		if at := st.Checked.Unix(); st.Checked.IsZero() {
			never = true
		} else if out.Checked == 0 || at < out.Checked {
			out.Checked = at
		}
		out.Disks = append(out.Disks, SearchedDisk{ID: s.id, Live: st.Live})
	}
	if never {
		out.Checked = 0
	}
	for id, kind := range skipped {
		out.Disks = append(out.Disks, SearchedDisk{ID: id, Skip: kind})
	}
	return out
}

func (a *App) diskIndexOf(id string) *drive.DiskIndex {
	a.mu.Lock()
	d := a.open[id]
	a.mu.Unlock()
	if d == nil {
		return nil
	}
	return d.DiskIndex()
}

// CheckDisks compares all disks with their indexes now.
func (a *App) CheckDisks() {
	a.mu.Lock()
	searched := a.searched
	a.mu.Unlock()
	for _, s := range searched {
		if ix := a.diskIndexOf(s.id); ix != nil {
			ix.Check()
		}
	}
	a.pokeDiskSearch() // a disk may be new
}
