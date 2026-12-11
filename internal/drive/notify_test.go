// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package drive

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/operations"
	"github.com/rclone/rclone/vfs/vfscommon"
)

// reporting is a vault whose cloud reports changes as pCloud does: only
// the place a moved file went to.
type reporting struct {
	fs.Fs
	mu       sync.Mutex
	features *fs.Features
	notifies []func(string, fs.EntryType)
}

func (r *reporting) Features() *fs.Features {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.features == nil {
		ft := *r.Fs.Features()
		ft.ChangeNotify = func(ctx context.Context, notify func(string, fs.EntryType), every <-chan time.Duration) {
			r.mu.Lock()
			r.notifies = append(r.notifies, notify)
			r.mu.Unlock()
			go func() {
				for range every { // ends when the channel is closed
				}
			}()
		}
		r.features = &ft
	}
	return r.features
}

func (r *reporting) report(p string) {
	r.mu.Lock()
	all := append([]func(string, fs.EntryType){}, r.notifies...)
	r.mu.Unlock()
	for _, n := range all {
		n(p, fs.EntryObject)
	}
}

// A file moved on another computer leaves the folder it was in, here too,
// although the cloud reports only where it went (the bug of 0.29: the old
// folder showed it for up to a day).
func TestMoveElsewhereLeavesTheOldFolder(t *testing.T) {
	oldSettle, oldGap := settle, gap
	settle, gap = 10*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { settle, gap = oldSettle, oldGap })

	base := testDrive(t, map[string][]byte{"A/film.mp4": []byte("x"), "B/other.mp4": []byte("y")})
	cloud := &reporting{Fs: base.Fs()}
	ctx := context.Background()
	d, err := Open(ctx, cloud, base.vfs.Opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	if d.follower == nil {
		t.Fatal("the drive does not listen to the cloud's reports")
	}
	d.vfs.Opt.DirCacheTime = fs.Duration(time.Hour) // only a report may refresh
	if names := listNames(t, d, "A"); names != "film.mp4" {
		t.Fatalf("A holds %q", names)
	}
	listNames(t, d, "B")

	// Another computer moves the file, past this VFS.
	o, err := cloud.Fs.NewObject(ctx, "A/film.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := operations.Move(ctx, cloud.Fs, nil, "B/film.mp4", o); err != nil {
		t.Fatal(err)
	}
	cloud.report("B/film.mp4")

	deadline := time.Now().Add(5 * time.Second)
	for listNames(t, d, "A") != "" {
		if time.Now().After(deadline) {
			t.Fatal("A still shows the moved file")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if names := listNames(t, d, "B"); names != "film.mp4 other.mp4" {
		t.Fatalf("B holds %q", names)
	}
}

func TestDrivesOfQuietCloudsDoNotListen(t *testing.T) {
	d := testDriveWith(t, nil, func(o *vfscommon.Options) { o.PollInterval = fs.Duration(time.Minute) })
	if d.follower != nil {
		t.Fatal("a local vault reports nothing, yet the drive listens")
	}
}

func listNames(t *testing.T, d *Drive, dir string) string {
	t.Helper()
	list, err := d.List(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range list {
		names = append(names, e.Name)
	}
	return join(names)
}
