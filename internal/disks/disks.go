// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package disks finds the drives of this computer for "This computer"
// (0.60), as the file manager of the system lists them: the letters of
// Windows, on Linux the file system, the home folder and what is mounted.
package disks

import (
	"path/filepath"
	"sync"
	"time"
)

// The kinds of a place.
const (
	Home      = "home" // the folder of the user
	Fixed     = "disk"
	Removable = "stick"
	Network   = "net"
	System    = "system" // the whole file system (Linux)
)

// Place is one entry of "This computer": the folder Path on the disk Root.
// Root is a drive (C:\) on Windows and always / on Linux, so a file has
// one address however one came to it.
type Place struct {
	Kind string
	Root string
	Path string
	Name string // the letter, or the folder it is mounted at; "" for Home and System
	// Label is the name of the volume (Windows), Total and Free its room;
	// -1: not known, or not said in time.
	Label       string
	Total, Free int64
	// Serial tells one volume from another one at the same letter ("": not
	// known). Unplugs: it may be pulled out, so no folder on it is held open.
	// Slow: not a disk of this computer but something that looks like one (a
	// cloud's own drive, another computer, a disc), where every folder costs.
	Serial        string
	Unplugs, Slow bool
}

// lookTime is how long one disk may take: a network drive whose server is
// gone answers only after a long time.
const lookTime = 1500 * time.Millisecond

// looks are the disks being looked at now, so one that hangs is asked once.
var looks = struct {
	sync.Mutex
	busy map[string]bool
}{busy: map[string]bool{}}

// List gives the places in the order they are shown. own says which mount
// points are drives of this program: those are vaults and left out.
func List(own func(mount string) bool) []Place {
	list := find(own)
	type answer struct {
		i  int
		p  Place
		ok bool
	}
	answers := make(chan answer, len(list))
	open := map[int]bool{}
	for i, p := range list {
		list[i].Total, list[i].Free = -1, -1
		looks.Lock()
		busy := looks.busy[p.Path]
		looks.busy[p.Path] = true
		looks.Unlock()
		if busy {
			continue // still waiting since the last time
		}
		open[i] = true
		go func() {
			got, ok := look(p)
			looks.Lock()
			delete(looks.busy, p.Path)
			looks.Unlock()
			answers <- answer{i, got, ok}
		}()
	}
	gone := map[int]bool{}
	late := time.After(lookTime)
	for len(open) > 0 {
		select {
		case a := <-answers:
			delete(open, a.i)
			list[a.i] = a.p
			gone[a.i] = !a.ok
		case <-late:
			open = nil
		}
	}
	out := list[:0]
	for i, p := range list {
		if !gone[i] {
			out = append(out, p)
		}
	}
	return out
}

// look adds the room of a place; false: there is nothing in it (a card
// reader without a card).
func look(p Place) (Place, bool) {
	p.Total, p.Free = -1, -1
	p.Slow, p.Unplugs = p.Kind == Network, p.Kind == Removable
	describe(&p)
	total, free, err := Space(p.Path)
	if err != nil {
		return p, p.Kind != Removable
	}
	p.Total, p.Free = total, free
	return p, true
}

// rootOf is the disk a full path lies on.
func rootOf(path string) string {
	if v := filepath.VolumeName(path); v != "" {
		return v + string(filepath.Separator)
	}
	return string(filepath.Separator)
}
