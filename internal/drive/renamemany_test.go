// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package drive

import (
	"context"
	"testing"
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
