// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/rclone/rclone/fs"
)

// A folder and what is in it in one go: the deepest first, a taken name is
// never written over, the positions are told of every rename.
func TestRenameMany(t *testing.T) {
	d := testDrive(t, map[string][]byte{
		"Old Folder/a file.txt": []byte("a"),
		"Old Folder/Sub/b.mkv":  []byte("b"),
		"Old Folder/taken.txt":  []byte("t"),
		"Old Folder/Taken.Name": []byte("x"),
		"Old Folder/Case.TXT":   []byte("c"),
	})
	ctx := context.Background()
	moved := map[string]string{}
	var prog Progress
	out := d.RenameMany(ctx, []Renaming{
		{Path: "Old Folder", Name: "New.Folder"},
		{Path: "Old Folder/a file.txt", Name: "a.file.txt"},
		{Path: "Old Folder/Sub/b.mkv", Name: "b.1080p.h264.mkv"},
		{Path: "Old Folder/Sub", Name: "Sub2"},
		{Path: "Old Folder/taken.txt", Name: "Taken.Name"},
		{Path: "Old Folder/Case.TXT", Name: "Case.txt"},
	}, &prog, func(from, to string) { moved[from] = to })

	if got := names(t, d, ""); got != "New.Folder/" {
		t.Fatalf("top: %s", got)
	}
	if got := names(t, d, "New.Folder"); got != "Case.txt Sub2/ Taken.Name a.file.txt taken.txt" {
		t.Errorf("folder: %s", got)
	}
	if got := names(t, d, "New.Folder/Sub2"); got != "b.1080p.h264.mkv" {
		t.Errorf("sub: %s", got)
	}
	taken := 0
	for _, o := range out {
		if o.Taken {
			taken++
			if o.Path != "Old Folder/taken.txt" || o.To != "" {
				t.Errorf("taken: %+v", o)
			}
		} else if o.Err != nil || o.To == "" {
			t.Errorf("not renamed: %+v", o)
		}
	}
	if taken != 1 || len(out) != 6 {
		t.Errorf("outcomes: %+v", out)
	}
	if moved["Old Folder"] != "New.Folder" || moved["Old Folder/Sub/b.mkv"] != "Old Folder/Sub/b.1080p.h264.mkv" || len(moved) != 5 {
		t.Errorf("positions: %v", moved)
	}
	if done, files, _ := prog.Counts(); done != 6 || files != 6 {
		t.Errorf("progress: %d of %d", done, files)
	}
}

// listCounter counts the listings the cloud is asked for.
type listCounter struct {
	fs.Fs
	lists atomic.Int32
}

func (c *listCounter) List(ctx context.Context, dir string) (fs.DirEntries, error) {
	c.lists.Add(1)
	return c.Fs.List(ctx, dir)
}

// One listing of the folder is enough, however many names change in it
// (0.40: before, every rename read the whole folder twice, which took long
// on pCloud).
func TestRenameManyListsTheFolderOnce(t *testing.T) {
	files := map[string][]byte{}
	var list []Renaming
	for i := range 40 {
		files[fmt.Sprintf("Films/film %d.MKV", i)] = []byte{byte(i)}
		list = append(list, Renaming{Path: fmt.Sprintf("Films/film %d.MKV", i), Name: fmt.Sprintf("film.%d.mkv", i)})
	}
	plain := testDrive(t, files)
	cloud := &listCounter{Fs: plain.Fs()}
	opt := plain.VFS().Opt
	opt.DirCacheTime++ // else rclone hands out the VFS of plain again
	d, err := Open(context.Background(), cloud, opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	var prog Progress
	told := 0
	for _, o := range d.RenameMany(context.Background(), list, &prog, func(_, _ string) { told++ }) {
		if o.Err != nil || o.Taken || o.To == "" {
			t.Fatalf("%+v", o)
		}
	}
	if n := cloud.lists.Load(); n != 1 {
		t.Errorf("%d listings, want 1", n)
	}
	if done, _, _ := prog.Counts(); done != 40 || told != 40 {
		t.Errorf("done %d, told %d", done, told)
	}
	got, err := d.List("Films")
	if err != nil || len(got) != 40 {
		t.Fatalf("%d files, %v", len(got), err)
	}
	for _, e := range got {
		f, _, err := d.OpenFile(e.Path)
		if err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 1)
		if _, err := f.ReadAt(b, 0); err != nil || e.Name != fmt.Sprintf("film.%d.mkv", b[0]) {
			t.Errorf("%s holds %d, %v", e.Name, b[0], err)
		}
		_ = f.Close() // ignore: read only
	}
}

// A name another entry of the list still has is free once that one is
// renamed; two that want each other's name stay, and so does the second of
// two that want the same.
func TestRenameManyChains(t *testing.T) {
	d := testDrive(t, map[string][]byte{
		"a": []byte("a"), "b": []byte("b"), "c": []byte("c"),
		"x": []byte("x"), "y": []byte("y"),
		"one": []byte("1"), "two": []byte("2"),
	})
	out := d.RenameMany(context.Background(), []Renaming{
		{Path: "a", Name: "b"}, {Path: "b", Name: "c"}, {Path: "c", Name: "d"},
		{Path: "x", Name: "y"}, {Path: "y", Name: "x"},
		{Path: "one", Name: "same"}, {Path: "two", Name: "same"},
		{Path: "gone", Name: "here"}, {Path: "a", Name: "bad/name"},
	}, nil, nil)
	if got := names(t, d, ""); got != "b c d one same x y" && got != "b c d same two x y" {
		t.Fatalf("left: %s", got)
	}
	taken, failed := 0, 0
	for _, o := range out {
		if o.Taken {
			taken++
		}
		if o.Err != nil {
			failed++
		}
	}
	if taken != 3 || failed != 2 {
		t.Errorf("taken %d, failed %d: %+v", taken, failed, out)
	}
}
