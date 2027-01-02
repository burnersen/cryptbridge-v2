// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package disks

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

func find(own func(string) bool) []Place {
	var out []Place
	home, err := os.UserHomeDir()
	if err == nil && filepath.IsAbs(home) && home != "/" {
		out = append(out, Place{Kind: Home, Root: "/", Path: filepath.Clean(home)})
	}
	out = append(out, Place{Kind: System, Root: "/", Path: "/"})
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return out // no Linux: the file system has it all
	}
	for _, p := range mounted(string(raw), home) {
		if !own(p.Path) {
			out = append(out, p)
		}
	}
	return out
}

// Drives is for Windows: here the one disk is always there.
func Drives() string { return "" }

// Networks are the places file systems of other computers and of clouds are
// mounted at.
func Networks() []string {
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range mounted(string(raw), "") {
		if p.Kind == Network {
			out = append(out, p.Path)
		}
	}
	return out
}

// Exists reports whether root is a disk of this computer now.
func Exists(root string) bool { return root == "/" }

// networks are the file systems of other computers and of clouds; besides
// them only what lies on a device is a disk.
var networks = []string{"nfs", "nfs4", "cifs", "smb3", "smbfs", "9p", "davfs", "ceph", "glusterfs"}

// systems are folders the system mounts parts of itself at.
var systems = []string{"/boot", "/dev", "/efi", "/etc", "/nix", "/opt", "/proc", "/run", "/snap", "/sys", "/tmp", "/usr", "/var"}

// mounted reads the mounted disks from the text of /proc/self/mountinfo,
// without the parts of the system.
func mounted(text, home string) []Place {
	var out []Place
	for line := range strings.Lines(text) {
		// 36 35 98:0 /root /mount options - type source more
		left, right, ok := strings.Cut(strings.TrimSpace(line), " - ")
		at, what := strings.Fields(left), strings.Fields(right)
		if !ok || len(at) < 5 || len(what) < 2 {
			continue
		}
		point, kind := unescape(at[4]), Fixed
		fuse, isFuse := strings.CutPrefix(what[0], "fuse.")
		switch {
		case slices.Contains(networks, what[0]),
			isFuse && !strings.HasPrefix(fuse, "gvfsd") && fuse != "portal" && fuse != "snapfuse" && fuse != "lxcfs":
			kind = Network
		case what[0] == "squashfs" || (!strings.HasPrefix(what[1], "/dev/") && what[0] != "zfs"):
			continue
		}
		if point == "/" || point == "/home" || point == home || strings.Contains(point+"/", "/.") {
			continue
		}
		if sticks := below(point, "/media") || below(point, "/run/media"); sticks && kind == Fixed {
			kind = Removable
		} else if !sticks && slices.ContainsFunc(systems, func(s string) bool { return below(point, s) }) {
			continue
		}
		if i := slices.IndexFunc(out, func(p Place) bool { return p.Path == point }); i >= 0 {
			out = slices.Delete(out, i, i+1) // mounted over: the last one is what one sees
		}
		out = append(out, Place{Kind: kind, Root: "/", Path: point, Name: path.Base(point)})
	}
	slices.SortStableFunc(out, func(a, b Place) int { return strings.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path)) })
	return out
}

func below(p, dir string) bool { return p == dir || strings.HasPrefix(p, dir+"/") }

// unescape reads the four characters mountinfo writes as numbers.
func unescape(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}

func describe(*Place) {}

// Space tells the room of the disk the folder path lies on.
func Space(path string) (total, free int64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return -1, -1, err
	}
	size := int64(st.Bsize) //nolint:unconvert // not the same type on every system
	return int64(st.Blocks) * size, int64(st.Bavail) * size, nil
}

// Mounted is for Windows: here a mounted disk is a folder as any other.
func Mounted(string) (Place, bool) { return Place{}, false }
