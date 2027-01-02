// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package disks

import (
	"fmt"
	"strings"
	"testing"
)

// Of all that is mounted on a Linux only what a person calls a disk is
// shown: no part of the system, no snap, no drive of the desktop's own.
func TestMounted(t *testing.T) {
	text := `22 1 8:2 / / rw,relatime shared:1 - ext4 /dev/sda2 rw
23 22 0:21 / /proc rw - proc proc rw
24 22 8:1 / /boot/efi rw - vfat /dev/sda1 rw
25 22 7:1 / /snap/core/1 ro - squashfs /dev/loop1 ro
26 22 8:3 / /home rw - ext4 /dev/sda3 rw
27 22 8:17 / /media/me/USB\040STICK rw - vfat /dev/sdb1 rw
28 22 8:33 / /mnt/films rw shared:9 - ext4 /dev/sdc1 rw
29 22 0:50 / /mnt/nas rw - cifs //nas/films rw
30 22 0:51 / /run/user/1000 rw - tmpfs tmpfs rw
31 22 0:52 / /run/user/1000/gvfs rw - fuse.gvfsd-fuse gvfsd-fuse rw
32 22 0:53 / /home/me/pCloudDrive rw - fuse.pcloud pCloud.fs rw
33 22 0:54 / /home/me/.cache/x rw - fuse.portal portal rw
34 22 8:49 / /run/media/me/Old rw - ntfs3 /dev/sdd1 rw
35 22 8:17 / /mnt/films rw - ext4 /dev/sde1 rw
36 22 0:55 / /var/lib/docker/overlay2/a/merged rw - overlay overlay rw
37 22 0:56 / /tank rw - zfs tank rw
broken line
`
	var got []string
	for _, p := range mounted(text, "/home/me") {
		got = append(got, fmt.Sprintf("%s %s %q", p.Kind, p.Path, p.Name))
	}
	want := `net /home/me/pCloudDrive "pCloudDrive"
stick /media/me/USB STICK "USB STICK"
disk /mnt/films "films"
net /mnt/nas "nas"
stick /run/media/me/Old "Old"
disk /tank "tank"`
	if s := strings.Join(got, "\n"); s != want {
		t.Fatalf("got\n%s\nwant\n%s", s, want)
	}
}

// Drives of this program are vaults and in no list of disks; the file
// system itself always is.
func TestListLeavesOwnDrivesOut(t *testing.T) {
	system := 0
	for _, p := range List(func(string) bool { return true }) {
		switch p.Kind {
		case System:
			system++
			if p.Total <= 0 || p.Free < 0 || p.Path != "/" {
				t.Errorf("%+v", p)
			}
		case Home:
		default:
			t.Errorf("shown: %+v", p)
		}
	}
	if system != 1 {
		t.Fatalf("the file system is there %d times", system)
	}
}
