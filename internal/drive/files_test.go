// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/operations"
	"github.com/rclone/rclone/vfs/vfscommon"
)

// names lists dir as "name" and "name/" for folders, sorted.
func names(t *testing.T, d *Drive, dir string) string {
	t.Helper()
	list, err := d.List(dir)
	if err != nil {
		t.Fatalf("list %q: %v", dir, err)
	}
	var out []string
	for _, e := range list {
		n := e.Name
		if e.Dir {
			n += "/"
		}
		out = append(out, n)
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

func read(t *testing.T, d *Drive, p string) string {
	t.Helper()
	f, _, err := d.OpenFile(p)
	if err != nil {
		t.Fatalf("open %q: %v", p, err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestValidName(t *testing.T) {
	for _, n := range []string{"a.mp4", "Film (2).mkv", "Ä ö ü", ".hidden"} {
		if !ValidName(n) {
			t.Errorf("%q should be valid", n)
		}
	}
	for _, n := range []string{"", ".", "..", "a/b", `a\b`, "a:b", " a", "a ", "a.", "x\x01", strings.Repeat("x", 151)} {
		if ValidName(n) {
			t.Errorf("%q should be invalid", n)
		}
	}
}

func TestMkdirRenameAndCaseOnly(t *testing.T) {
	ctx := context.Background()
	d := testDrive(t, map[string][]byte{"a.txt": []byte("A"), "B/c.txt": []byte("C")})
	if names(t, d, "") != "B/ a.txt" {
		t.Fatalf("start: %s", names(t, d, ""))
	}
	if _, err := d.Mkdir(ctx, "", "New"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Mkdir(ctx, "", "new"); !errors.Is(err, ErrExists) {
		t.Fatalf("taken name in other case: %v", err)
	}
	if _, err := d.Mkdir(ctx, "", "a/b"); !errors.Is(err, ErrBadName) {
		t.Fatalf("slash: %v", err)
	}
	if p, err := d.Rename(ctx, "a.txt", "renamed.txt"); err != nil || p != "renamed.txt" {
		t.Fatalf("rename: %q %v", p, err)
	}
	if _, err := d.Rename(ctx, "renamed.txt", "B"); !errors.Is(err, ErrExists) {
		t.Fatalf("rename onto a folder: %v", err)
	}
	if p, err := d.Rename(ctx, "B", "b"); err != nil || p != "b" {
		t.Fatalf("case only: %q %v", p, err)
	}
	if got := names(t, d, ""); got != "New/ b/ renamed.txt" {
		t.Fatalf("after: %s", got)
	}
	if read(t, d, "b/c.txt") != "C" || read(t, d, "renamed.txt") != "A" {
		t.Fatal("contents changed")
	}
	for _, p := range []string{"", checkFile, TrashDir, TrashDir + "/x"} {
		if _, err := d.Rename(ctx, p, "x"); !errors.Is(err, ErrProtected) {
			t.Errorf("rename %q: %v", p, err)
		}
	}
}

func TestMoveAndCopyKeepBoth(t *testing.T) {
	ctx := context.Background()
	d := testDrive(t, map[string][]byte{"a.txt": []byte("A"), "F/a.txt": []byte("old"), "G/x/y.txt": []byte("Y")})
	var prog Progress
	if err := d.Transfer(ctx, []string{"a.txt", "G"}, d, "F", true, &prog, nil); err != nil {
		t.Fatal(err)
	}
	if got := names(t, d, ""); got != "F/" {
		t.Fatalf("top after move: %s", got)
	}
	if got := names(t, d, "F"); got != "G/ a (2).txt a.txt" {
		t.Fatalf("F after move: %s", got)
	}
	if read(t, d, "F/a (2).txt") != "A" || read(t, d, "F/a.txt") != "old" || read(t, d, "F/G/x/y.txt") != "Y" {
		t.Fatal("contents")
	}
	if err := d.Transfer(ctx, []string{"F"}, d, "F/G", true, nil, nil); !errors.Is(err, ErrIntoItself) {
		t.Fatalf("into itself: %v", err)
	}
	if err := d.Transfer(ctx, []string{"F/G"}, d, "", false, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := names(t, d, ""); got != "F/ G/" || read(t, d, "G/x/y.txt") != "Y" || read(t, d, "F/G/x/y.txt") != "Y" {
		t.Fatalf("after copy: %s", got)
	}
	if err := d.Transfer(ctx, []string{"G"}, d, "", false, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := names(t, d, ""); got != "F/ G (2)/ G/" {
		t.Fatalf("copy in place: %s", got)
	}
}

// What has a name that is taken in the target stays where it is, the
// others go (the user's wish, 0.51).
func TestMoveLeavesTakenNames(t *testing.T) {
	ctx := context.Background()
	d := testDrive(t, map[string][]byte{"A.txt": []byte("new"), "b.txt": []byte("B"), "G/x.txt": []byte("X"), "H/b.txt": []byte("second"),
		"F/a.txt": []byte("old"), "F/G/y.txt": []byte("Y"), "F/here.txt": []byte("here")})
	var prog Progress
	var gone, left []string
	err := d.Move(ctx, []string{"A.txt", "b.txt", "G", "H/b.txt", "F/here.txt"}, d, "F", &prog,
		func(from, to string) { gone = append(gone, from+">"+to) }, func(p string) { left = append(left, p) })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(gone, " ") != "b.txt>F/b.txt" || strings.Join(left, " ") != "A.txt G H/b.txt" {
		t.Fatalf("gone %v, left %v", gone, left)
	}
	if got := names(t, d, "F"); got != "G/ a.txt b.txt here.txt" {
		t.Fatalf("F: %s", got)
	}
	for p, want := range map[string]string{"A.txt": "new", "F/a.txt": "old", "F/b.txt": "B", "H/b.txt": "second", "G/x.txt": "X", "F/G/y.txt": "Y"} {
		if got := read(t, d, p); got != want {
			t.Errorf("%s: %q, want %q", p, got, want)
		}
	}
}

func TestTransferBetweenVaults(t *testing.T) {
	ctx := context.Background()
	a := testDrive(t, map[string][]byte{"D/f.txt": []byte("F")})
	b := testDrive(t, map[string][]byte{"other.txt": []byte("O")})
	if err := a.Transfer(ctx, []string{"D"}, b, "", true, nil, nil); err != nil {
		t.Fatal(err)
	}
	if names(t, a, "") != "" || names(t, b, "") != "D/ other.txt" || read(t, b, "D/f.txt") != "F" {
		t.Fatalf("a: %q b: %q", names(t, a, ""), names(t, b, ""))
	}
}

func TestTrashRestoreAndPurge(t *testing.T) {
	ctx := context.Background()
	d := testDrive(t, map[string][]byte{"Films/f.mp4": []byte("F"), "Films/g.mp4": []byte("G"), "keep.txt": []byte("K")})
	if err := d.Trash(ctx, []string{"Films/f.mp4", "Films"}, "My/Vault", nil); err != nil {
		t.Fatal(err)
	}
	if got := names(t, d, ""); got != "keep.txt" {
		t.Fatalf("top hides the trash: %s", got)
	}
	list, err := d.TrashList(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("trash: %v %+v", err, list)
	}
	var file, folder TrashEntry
	for _, e := range list {
		if e.Dir {
			folder = e
		} else {
			file = e
		}
	}
	if file.Name != "f.mp4" || file.From != "Films" || file.Size != 1 || folder.Name != "Films" || folder.From != "" {
		t.Fatalf("entries: %+v", list)
	}
	note, err := readNote(ctx, d.Fs(), file.Slot)
	if err != nil || note.From != "/My-Vault/Films/f.mp4" {
		t.Fatalf("note in CryptBridge's form: %+v %v", note, err)
	}
	// The folder comes back first, then the file into it.
	if err := d.Restore(ctx, []string{folder.Slot, file.Slot}, nil); err != nil {
		t.Fatal(err)
	}
	if got := names(t, d, "Films"); got != "f.mp4 g.mp4" {
		t.Fatalf("restored: %s", got)
	}
	if list, _ := d.TrashList(ctx); len(list) != 0 {
		t.Fatalf("trash not empty: %+v", list)
	}
	// Restoring onto a taken name keeps both.
	if err := d.Trash(ctx, []string{"keep.txt"}, "V", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Upload(ctx, "keep.txt", strings.NewReader("new"), 3, time.Now(), UploadRefuse); err != nil {
		t.Fatal(err)
	}
	list, _ = d.TrashList(ctx)
	if err := d.Restore(ctx, []string{list[0].Slot}, nil); err != nil {
		t.Fatal(err)
	}
	if got := names(t, d, ""); got != "Films/ keep (2).txt keep.txt" || read(t, d, "keep (2).txt") != "K" {
		t.Fatalf("keep both: %s", got)
	}
	// Old entries go after 30 days.
	if err := d.Trash(ctx, []string{"keep.txt"}, "V", nil); err != nil {
		t.Fatal(err)
	}
	if n, err := d.PurgeTrash(ctx, time.Now().Add(29*24*time.Hour)); n != 0 || err != nil {
		t.Fatalf("purged early: %d %v", n, err)
	}
	if n, err := d.PurgeTrash(ctx, time.Now().Add(31*24*time.Hour)); n != 1 || err != nil {
		t.Fatalf("purge: %d %v", n, err)
	}
	if list, _ := d.TrashList(ctx); len(list) != 0 {
		t.Fatalf("after purge: %+v", list)
	}
	for _, s := range []string{"", "../x", ".trash", "a/b"} {
		if err := d.Restore(ctx, []string{s}, nil); !errors.Is(err, ErrBadSlot) {
			t.Errorf("slot %q: %v", s, err)
		}
	}
	if err := d.Trash(ctx, []string{""}, "V", nil); !errors.Is(err, ErrProtected) {
		t.Fatalf("trash the top: %v", err)
	}
}

func TestDeleteAndEmptyTrash(t *testing.T) {
	ctx := context.Background()
	d := testDrive(t, map[string][]byte{"a.txt": []byte("A"), "D/b.txt": []byte("B"), "c.txt": []byte("C")})
	if err := d.Delete(ctx, []string{"a.txt", "D"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := d.Trash(ctx, []string{"c.txt"}, "V", nil); err != nil {
		t.Fatal(err)
	}
	if err := d.EmptyTrash(ctx); err != nil {
		t.Fatal(err)
	}
	if got := names(t, d, ""); got != "" {
		t.Fatalf("left: %s", got)
	}
	if err := d.Delete(ctx, []string{checkFile}, nil); !errors.Is(err, ErrProtected) {
		t.Fatalf("check file: %v", err)
	}
	if _, err := d.Fs().NewObject(ctx, checkFile); err != nil {
		t.Fatalf("the check file must stay: %v", err)
	}
	if _, err := d.Stat(checkFile); err == nil {
		t.Fatal("the VFS must not show the check file")
	}
}

// Deleting is for good and the same on every cloud: nothing goes into the
// trash, folders and empty folders go too, the trash and the check file
// stay, and the next listing no longer shows what was deleted.
func TestDeleteIsForGoodAndLeavesNoTrash(t *testing.T) {
	ctx := context.Background()
	d := testDrive(t, map[string][]byte{"a.mp4": []byte("A"), "D/E/b.txt": []byte("B"), "keep.txt": []byte("K")})
	if err := d.Trash(ctx, []string{"keep.txt"}, "V", nil); err != nil {
		t.Fatal(err) // an entry an earlier version made
	}
	if _, err := d.Mkdir(ctx, "", "Empty"); err != nil {
		t.Fatal(err)
	}
	if got := names(t, d, ""); got != "D/ Empty/ a.mp4" {
		t.Fatalf("before: %s", got) // listed once, so the VFS knows them
	}
	if _, err := d.Stat("a.mp4"); err != nil {
		t.Fatal(err)
	}
	if err := d.Delete(ctx, []string{"a.mp4", "D", "Empty"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := names(t, d, ""); got != "" {
		t.Fatalf("left: %s", got)
	}
	if list, err := d.TrashList(ctx); err != nil || len(list) != 1 || list[0].Name != "keep.txt" {
		t.Fatalf("the trash must only hold the old entry: %v %v", list, err)
	}
	for _, p := range []string{"", TrashDir, TrashDir + "/x", checkFile} {
		if err := d.Delete(ctx, []string{p}, nil); !errors.Is(err, ErrProtected) {
			t.Fatalf("%q: %v", p, err)
		}
	}
	if err := d.Delete(ctx, []string{"nothing.txt"}, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

// Deleting a file the page listed is one call to the cloud, as on the
// drive: no folder is read again for it (0.27.0 listed the folder up to
// four times, which took long on a cloud). A file put there behind the
// back of the VFS shows that the listing was not read afresh.
func TestDeleteDoesNotListTheFolderAgain(t *testing.T) {
	ctx := context.Background()
	d := testDrive(t, map[string][]byte{"F/a.txt": []byte("A"), "F/b.txt": []byte("B")})
	if got := names(t, d, "F"); got != "a.txt b.txt" {
		t.Fatalf("before: %s", got)
	}
	if _, err := operations.Rcat(ctx, d.Fs(), "F/behind.txt", io.NopCloser(strings.NewReader("x")), time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if err := d.Delete(ctx, []string{"F/a.txt"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := names(t, d, "F"); got != "b.txt" {
		t.Fatalf("the folder was read again, or the file stayed: %s", got)
	}
	if _, _, err := stat(ctx, d.Fs(), "F/a.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("in the vault: %v", err)
	}
}

// A file still waiting for its upload in the VFS (written through the
// drive) must not come back after it was deleted, alone or in a folder.
func TestDeleteStopsWaitingUploads(t *testing.T) {
	ctx := context.Background()
	d := testDriveWith(t, nil, func(o *vfscommon.Options) { o.WriteBack = fs.Duration(300 * time.Millisecond) })
	write := func(p string) {
		t.Helper()
		if dir := parentOf(p); dir != "" {
			if err := d.VFS().MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		fh, err := d.VFS().OpenFile(p, os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fh.Write([]byte("written through the drive")); err != nil {
			t.Fatal(err)
		}
		if err := fh.Close(); err != nil {
			t.Fatal(err)
		}
	}
	write("w.txt")
	write("F/x.txt")
	if d.Waiting() == 0 {
		t.Skip("the uploads went through before the test could delete")
	}
	if err := d.Delete(ctx, []string{"w.txt", "F"}, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second) // longer than the wait before an upload
	d.Refresh()
	if got := names(t, d, ""); got != "" {
		t.Fatalf("came back: %s", got)
	}
	if _, _, err := stat(ctx, d.Fs(), "w.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("in the vault: %v", err)
	}
}

func TestUploadModes(t *testing.T) {
	ctx := context.Background()
	d := testDrive(t, map[string][]byte{"F/a.txt": []byte("old")})
	up := func(p, body string, mode UploadMode) (string, error) {
		return d.Upload(ctx, p, strings.NewReader(body), int64(len(body)), time.Now(), mode)
	}
	if _, err := up("F/a.txt", "new", UploadRefuse); !errors.Is(err, ErrExists) {
		t.Fatalf("refuse: %v", err)
	}
	if p, err := up("F/A.TXT", "kept", UploadKeep); err != nil || p != "F/A (2).TXT" {
		t.Fatalf("keep: %q %v", p, err)
	}
	if p, err := up("F/a.txt", "replaced", UploadReplace); err != nil || p != "F/a.txt" {
		t.Fatalf("replace: %q %v", p, err)
	}
	if p, err := up("New/Sub/b.txt", "b", UploadRefuse); err != nil || p != "New/Sub/b.txt" {
		t.Fatalf("new folders: %q %v", p, err)
	}
	if got := names(t, d, "F"); got != "A (2).TXT a.txt" || read(t, d, "F/a.txt") != "replaced" || read(t, d, "New/Sub/b.txt") != "b" {
		t.Fatalf("F: %s", got)
	}
	for _, p := range []string{"", checkFile, TrashDir + "/x", "a/../b", "F/x:y"} {
		if _, err := up(p, "x", UploadReplace); err == nil {
			t.Errorf("upload %q went through", p)
		}
	}
	if read(t, d, "F/a.txt") != "replaced" {
		t.Fatal("changed")
	}
	// A broken upload leaves nothing behind.
	if _, err := d.Upload(ctx, "broken.bin", io.LimitReader(strings.NewReader("abc"), 2), 3, time.Now(), UploadRefuse); err == nil {
		t.Fatal("short body accepted")
	}
	if got := names(t, d, ""); got != "F/ New/" {
		t.Fatalf("broken upload left: %s", got)
	}
}

func TestZip(t *testing.T) {
	ctx := context.Background()
	d := testDrive(t, map[string][]byte{"D/a.txt": []byte("A"), "D/E/b.txt": []byte("B"), "c.txt": []byte("C")})
	if err := d.Trash(ctx, []string{"c.txt"}, "V", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Mkdir(ctx, "D", "Empty"); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := d.WriteZip(ctx, &buf, []string{""}); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range zr.File {
		got = append(got, f.Name)
		if f.Name == "D/E/b.txt" {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			if string(b) != "B" {
				t.Fatalf("content %q", b)
			}
		}
	}
	sort.Strings(got)
	if want := "D/ D/E/ D/E/b.txt D/Empty/ D/a.txt"; strings.Join(got, " ") != want {
		t.Fatalf("zip has %v, want %s (no trash, no check file)", got, want)
	}
}

// An upload of the page counts as on its way while it goes into the vault
// (the tray turns busy, ending warns), and no longer once it is there.
func TestUploadCountsAsSending(t *testing.T) {
	d := testDrive(t, nil)
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, err := d.Upload(context.Background(), "film.mp4", pr, 5, time.Now(), UploadRefuse)
		done <- err
	}()
	if _, err := pw.Write([]byte("ab")); err != nil { // the upload is reading now
		t.Fatal(err)
	}
	if n := d.Sending(); n != 1 {
		t.Fatalf("sending while it goes: %d", n)
	}
	pw.Write([]byte("cde"))
	pw.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := d.Sending(); n != 0 {
		t.Fatalf("sending after it arrived: %d", n)
	}
}
