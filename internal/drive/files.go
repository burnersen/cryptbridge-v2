// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package drive

// Changing a vault: new folder, rename, move, copy, upload, delete. These
// work on rclone's file system of the vault (fs.Fs), not through the VFS:
// a move inside a cloud is then one call to the cloud instead of a
// download and an upload, and nothing waits in a write cache. The VFS is
// told afterwards which folders changed, so the next listing is fresh.
//
// Nothing here overwrites: a name that is taken gets " (2)" and so on,
// unless an upload asks to replace a file. Delete deletes for good; the
// trash of a vault (trash.go) only keeps what earlier versions put there. The top of the vault, its check
// file and its trash can not be renamed, moved or deleted.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/operations"
	"github.com/rclone/rclone/fs/walk"
)

const checkFile = ".cryptbridge-vault"

var (
	// ErrBadName: a name with a slash, a control character, "." or "..",
	// or one that is too long.
	ErrBadName = errors.New("invalid name")
	// ErrExists: the name is taken in the target folder.
	ErrExists = errors.New("name taken")
	// ErrProtected: the top of the vault, its check file or its trash.
	ErrProtected = errors.New("protected path")
	// ErrIntoItself: a folder can not go into itself or a folder below it.
	ErrIntoItself = errors.New("folder into itself")
	// ErrNotFound: the file or folder does not exist (any more).
	ErrNotFound = errors.New("not found")
	// ErrStillThere: the cloud took the delete, but still lists the file.
	ErrStillThere = errors.New("still there after the delete")
)

// maxNameBytes keeps names short enough for the encrypted name: rclone's
// standard name encryption makes a name about 1.6 times as long, and most
// clouds allow 255 bytes.
const maxNameBytes = 150

// ValidName says whether n can be the name of a file or folder.
func ValidName(n string) bool {
	if n == "" || n == "." || n == ".." || len(n) > maxNameBytes || !utf8.ValidString(n) {
		return false
	}
	if strings.TrimSpace(n) != n || strings.HasSuffix(n, ".") {
		return false // Windows can not keep these
	}
	for _, r := range n {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`/\:*?"<>|`, r) {
			return false
		}
	}
	return true
}

// Protected tells the paths the user can not change, and that do not
// count as the content of a vault: the top, the check file, the trash.
func Protected(p string) bool { return protected(p) }

// protected are the paths the user can not change.
func protected(p string) bool {
	return p == "" || p == checkFile || p == TrashDir || strings.HasPrefix(p, TrashDir+"/")
}

// Internal reports whether p is the check file or in the trash: no file of
// the user, never shown or changed from outside (WebDAV).
func Internal(p string) bool { return p != "" && protected(p) }

// Progress counts the work of a long change. Safe to use from several
// goroutines; a nil Progress counts nothing.
type Progress struct {
	files, done, bytes atomic.Int64
}

func (p *Progress) add(files, bytes int64) {
	if p != nil {
		p.files.Add(files)
		p.bytes.Add(bytes)
	}
}

func (p *Progress) step() {
	if p != nil {
		p.done.Add(1)
	}
}

// Counts returns files done, files in all and bytes in all.
func (p *Progress) Counts() (done, files, bytes int64) {
	if p == nil {
		return 0, 0, 0
	}
	return p.done.Load(), p.files.Load(), p.bytes.Load()
}

// Fs is rclone's file system of the vault.
func (d *Drive) Fs() fs.Fs { return d.vfs.Fs() }

// forget tells the VFS that p changed: its folder is read afresh, and for
// a folder also everything below it.
func (d *Drive) forget(p string, dir bool) {
	root, err := d.vfs.Root()
	if err != nil {
		d.vfs.FlushDirCache()
		return
	}
	kind := fs.EntryObject
	if dir {
		kind = fs.EntryDirectory
	}
	root.ForgetPath(p, kind)
	if p != "" {
		root.ForgetPath(parentOf(p), fs.EntryDirectory)
	}
}

func parentOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return ""
}

// stat says what p is in the file system: a file (with its object) or a
// folder.
func stat(ctx context.Context, f fs.Fs, p string) (fs.Object, bool, error) {
	if p == "" {
		return nil, true, nil
	}
	obj, err := f.NewObject(ctx, p)
	if err == nil {
		return obj, false, nil
	}
	if !errors.Is(err, fs.ErrorObjectNotFound) && !errors.Is(err, fs.ErrorIsDir) && !errors.Is(err, fs.ErrorNotAFile) {
		return nil, false, err
	}
	names, err := namesIn(ctx, f, parentOf(p))
	if err != nil {
		return nil, false, err
	}
	if kind, ok := names[strings.ToLower(path.Base(p))]; ok && kind.dir && kind.name == path.Base(p) {
		return nil, true, nil
	}
	return nil, false, ErrNotFound
}

type nameKind struct {
	name string
	dir  bool
}

// namesIn lists the names in dir, by their lower case (Windows and some
// clouds do not tell "a" from "A"). A missing folder has no names.
func namesIn(ctx context.Context, f fs.Fs, dir string) (map[string]nameKind, error) {
	entries, err := f.List(ctx, dir)
	if errors.Is(err, fs.ErrorDirNotFound) {
		return map[string]nameKind{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make(map[string]nameKind, len(entries))
	for _, e := range entries {
		name := path.Base(e.Remote())
		_, isDir := e.(fs.Directory)
		out[strings.ToLower(name)] = nameKind{name: name, dir: isDir}
	}
	return out, nil
}

// freeName returns name, or "name (2).ext" and so on when it is taken.
func freeName(name string, taken map[string]nameKind, dir bool) string {
	if _, ok := taken[strings.ToLower(name)]; !ok {
		return name
	}
	base, ext := name, ""
	if !dir {
		if e := path.Ext(name); e != "" && e != name {
			base, ext = strings.TrimSuffix(name, e), e
		}
	}
	for i := 2; ; i++ {
		n := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, ok := taken[strings.ToLower(n)]; !ok {
			return n
		}
	}
}

// Mkdir makes the folder name in dir and returns its path.
func (d *Drive) Mkdir(ctx context.Context, dir, name string) (string, error) {
	dir, err := Clean(dir)
	if err != nil {
		return "", err
	}
	if !ValidName(name) {
		return "", ErrBadName
	}
	p := path.Join(dir, name)
	if protected(p) || strings.HasPrefix(dir, TrashDir) {
		return "", ErrProtected
	}
	f := d.Fs()
	taken, err := namesIn(ctx, f, dir)
	if err != nil {
		return "", err
	}
	if _, ok := taken[strings.ToLower(name)]; ok {
		return "", ErrExists
	}
	if err := f.Mkdir(ctx, p); err != nil {
		return "", err
	}
	d.forget(dir, true)
	return p, nil
}

// Rename gives p a new name in the same folder and returns the new path.
func (d *Drive) Rename(ctx context.Context, p, name string) (string, error) {
	p, err := Clean(p)
	if err != nil {
		return "", err
	}
	if protected(p) {
		return "", ErrProtected
	}
	if !ValidName(name) {
		return "", ErrBadName
	}
	dir := parentOf(p)
	to := path.Join(dir, name)
	if to == p {
		return p, nil
	}
	if protected(to) {
		return "", ErrProtected
	}
	f := d.Fs()
	obj, isDir, err := stat(ctx, f, p)
	if err != nil {
		return "", err
	}
	taken, err := namesIn(ctx, f, dir)
	if err != nil {
		return "", err
	}
	sameName := strings.EqualFold(path.Base(p), name)
	if _, ok := taken[strings.ToLower(name)]; ok && !sameName {
		return "", ErrExists
	}
	if sameName {
		// Only the case changes. A system that does not tell "a" from "A"
		// would see the target as already there: go by a free name.
		tmp := path.Join(dir, freeName(name+".renaming", taken, isDir))
		if err := move(ctx, f, p, obj, isDir, f, tmp, nil); err != nil {
			return "", err
		}
		obj, _, err = stat(ctx, f, tmp)
		if err != nil {
			return "", err
		}
		p = tmp
	}
	err = move(ctx, f, p, obj, isDir, f, to, nil)
	d.forget(dir, true)
	if isDir {
		d.forget(p, true)
	}
	if err != nil {
		return "", err
	}
	return to, nil
}

// Transfer moves or copies the files and folders paths of d into the
// folder dir of target (which may be d itself). A name that is taken
// there gets a free one. It stops at the first error; what was done until
// then stays done. done is called for every file or folder that arrived,
// with its old and new path (may be nil).
func (d *Drive) Transfer(ctx context.Context, paths []string, target *Drive, dir string, moving bool, prog *Progress, done func(from, to string)) error {
	dir, err := Clean(dir)
	if err != nil {
		return err
	}
	if strings.HasPrefix(dir+"/", TrashDir+"/") {
		return ErrProtected
	}
	src, dst := d.Fs(), target.Fs()
	type item struct {
		p     string
		obj   fs.Object
		isDir bool
	}
	var items []item
	for _, raw := range paths {
		p, err := Clean(raw)
		if err != nil {
			return err
		}
		if protected(p) {
			return ErrProtected
		}
		if target == d && (dir == p || strings.HasPrefix(dir+"/", p+"/")) {
			return ErrIntoItself
		}
		obj, isDir, err := stat(ctx, src, p)
		if err != nil {
			return err
		}
		items = append(items, item{p, obj, isDir})
	}
	for _, it := range items {
		if !it.isDir {
			prog.add(1, it.obj.Size())
		}
	}
	taken, err := namesIn(ctx, dst, dir)
	if err != nil {
		return err
	}
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if moving && target == d && parentOf(it.p) == dir {
			continue // already there
		}
		name := freeName(path.Base(it.p), taken, it.isDir)
		taken[strings.ToLower(name)] = nameKind{name: name, dir: it.isDir}
		to := path.Join(dir, name)
		if moving {
			err = move(ctx, src, it.p, it.obj, it.isDir, dst, to, prog)
		} else {
			err = copyTo(ctx, src, it.p, it.obj, it.isDir, dst, to, prog)
		}
		if moving {
			d.forget(parentOf(it.p), true)
			if it.isDir {
				d.forget(it.p, true)
			}
		}
		target.forget(dir, true)
		if err != nil {
			return err
		}
		if done != nil {
			done(it.p, to)
		}
	}
	return nil
}

// move moves one file or folder from p in src to to in dst. A folder goes
// in one step where the cloud can do that (DirMove), else file by file.
func move(ctx context.Context, src fs.Fs, p string, obj fs.Object, isDir bool, dst fs.Fs, to string, prog *Progress) error {
	if !isDir {
		_, err := operations.Move(ctx, dst, nil, to, obj)
		prog.step()
		return err
	}
	if do := dst.Features().DirMove; do != nil && sameFs(src, dst) {
		err := do(ctx, src, p, to)
		if err == nil {
			return nil
		}
		if !errors.Is(err, fs.ErrorCantDirMove) && !errors.Is(err, fs.ErrorDirExists) {
			return err
		}
	}
	if err := eachFile(ctx, src, p, dst, to, prog, func(o fs.Object, remote string) error {
		_, err := operations.Move(ctx, dst, nil, remote, o)
		return err
	}); err != nil {
		return err
	}
	return operations.Rmdirs(ctx, src, p, false)
}

// copyTo copies one file or folder from p in src to to in dst.
func copyTo(ctx context.Context, src fs.Fs, p string, obj fs.Object, isDir bool, dst fs.Fs, to string, prog *Progress) error {
	if !isDir {
		_, err := operations.Copy(ctx, dst, nil, to, obj)
		prog.step()
		return err
	}
	return eachFile(ctx, src, p, dst, to, prog, func(o fs.Object, remote string) error {
		_, err := operations.Copy(ctx, dst, nil, remote, o)
		return err
	})
}

// eachFile makes the folders below p again below to in dst and calls fn
// for every file, with its new path.
func eachFile(ctx context.Context, src fs.Fs, p string, dst fs.Fs, to string, prog *Progress, fn func(fs.Object, string) error) error {
	var dirs []string
	var objs []fs.Object
	err := walk.ListR(ctx, src, p, true, -1, walk.ListAll, func(entries fs.DirEntries) error {
		for _, e := range entries {
			switch x := e.(type) {
			case fs.Object:
				objs = append(objs, x)
			case fs.Directory:
				dirs = append(dirs, x.Remote())
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, o := range objs {
		prog.add(1, o.Size())
	}
	rel := func(remote string) string { return path.Join(to, strings.TrimPrefix(remote, p+"/")) }
	if err := dst.Mkdir(ctx, to); err != nil {
		return err
	}
	for _, dir := range dirs {
		if err := dst.Mkdir(ctx, rel(dir)); err != nil {
			return err
		}
	}
	for _, o := range objs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := fn(o, rel(o.Remote())); err != nil {
			return fmt.Errorf("%s: %w", o.Remote(), err)
		}
		prog.step()
	}
	return nil
}

// sameFs: both are the same vault, so a move inside the cloud works.
func sameFs(a, b fs.Fs) bool {
	return a.Name() == b.Name() && a.Root() == b.Root()
}

// Delete removes files and folders for good. Deleting never goes through
// the trash of the vault any more (0.27): a move into .trash failed or did
// not stick on some clouds (pCloud on a server), so the page said "deleted"
// while the file stayed. A cloud may still keep it in its own trash.
//
// A file goes through the VFS when the VFS knows it: that also drops its
// copy in the cache and stops an upload of it that still waits, which would
// otherwise bring it back. A folder is purged in one call; while uploads
// wait, its files first go one by one through the VFS for the same reason.
// At the end the cloud is asked again: what is still there is an error, so
// the page never says "deleted" for a file that stayed.
func (d *Drive) Delete(ctx context.Context, paths []string, prog *Progress) error {
	f := d.Fs()
	for _, raw := range paths {
		p, err := Clean(raw)
		if err != nil {
			return err
		}
		if protected(p) {
			return ErrProtected
		}
		obj, isDir, err := stat(ctx, f, p)
		switch {
		case errors.Is(err, ErrNotFound):
			// Not in the cloud yet: a file written through the drive that
			// still waits for its upload. Only the VFS knows it.
			err = d.deleteWaiting(p)
		case err != nil:
		case isDir:
			err = d.deleteDir(ctx, p)
		default:
			prog.add(1, 0)
			err = d.deleteFile(ctx, p, obj)
		}
		prog.step()
		d.forget(parentOf(p), true)
		if isDir {
			d.forget(p, true)
		}
		if err == nil {
			err = d.checkGone(ctx, p)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// deleteFile removes one file, through the VFS when it knows the file.
func (d *Drive) deleteFile(ctx context.Context, p string, obj fs.Object) error {
	if node, err := d.vfs.Stat(p); err == nil && !node.IsDir() {
		if err := node.Remove(); err == nil {
			return nil
		}
		// The VFS may hold an old view of the file: the cloud decides.
	}
	err := operations.DeleteFile(ctx, obj)
	if errors.Is(err, fs.ErrorObjectNotFound) {
		return nil // gone already, as the VFS removed it
	}
	return err
}

// deleteWaiting removes what only the VFS knows (its upload still waits).
func (d *Drive) deleteWaiting(p string) error {
	node, err := d.vfs.Stat(p)
	if err != nil {
		return ErrNotFound
	}
	return node.RemoveAll()
}

// deleteDir removes a folder with all it holds.
func (d *Drive) deleteDir(ctx context.Context, p string) error {
	if d.Waiting() > 0 {
		if node, err := d.vfs.Stat(p); err == nil && node.IsDir() {
			// Errors are not final here: the purge below removes the rest.
			_ = node.RemoveAll() // ignore: the purge and checkGone decide
		}
		if _, _, err := stat(ctx, d.Fs(), p); errors.Is(err, ErrNotFound) {
			return nil // the VFS removed it all already
		}
	}
	err := operations.Purge(ctx, d.Fs(), p)
	if errors.Is(err, fs.ErrorDirNotFound) {
		return nil // the VFS removed it all already
	}
	return err
}

// checkGone asks the cloud whether p is really gone, a few times over a
// few seconds (a cloud may answer a listing before the delete counts).
func (d *Drive) checkGone(ctx context.Context, p string) error {
	f := d.Fs()
	for try := 0; ; try++ {
		_, _, err := stat(ctx, f, p)
		switch {
		case errors.Is(err, ErrNotFound), errors.Is(err, fs.ErrorDirNotFound):
			return nil
		case err != nil:
			return err
		case try == checkGoneTries-1:
			d.Refresh()
			return fmt.Errorf("%s: %w", p, ErrStillThere)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(checkGonePause):
		}
		if dc, ok := f.(fs.DirCacheFlusher); ok {
			dc.DirCacheFlush() // ask the cloud, not what rclone remembers
		}
	}
}

// How often and how far apart checkGone asks.
var (
	checkGoneTries = 4
	checkGonePause = time.Second
)

// UploadMode says what an upload does when the name is taken.
type UploadMode string

const (
	UploadRefuse  UploadMode = ""        // answer ErrExists
	UploadReplace UploadMode = "replace" // write over the file
	UploadKeep    UploadMode = "keep"    // keep both: the new one gets a free name
)

// Upload writes the file p (its folders are made) from body with size
// bytes and returns its path, which differs from p with UploadKeep.
func (d *Drive) Upload(ctx context.Context, p string, body io.Reader, size int64, modified time.Time, mode UploadMode) (string, error) {
	p, err := Clean(p)
	if err != nil {
		return "", err
	}
	if p == "" || protected(p) {
		return "", ErrProtected
	}
	for _, part := range strings.Split(p, "/") {
		if !ValidName(part) {
			return "", ErrBadName
		}
	}
	d.sending.Add(1)
	defer d.sending.Add(-1)
	f := d.Fs()
	dir := parentOf(p)
	if dir != "" {
		if err := f.Mkdir(ctx, dir); err != nil {
			return "", err
		}
	}
	taken, err := namesIn(ctx, f, dir)
	if err != nil {
		return "", err
	}
	in := io.NopCloser(body)
	if have, ok := taken[strings.ToLower(path.Base(p))]; ok {
		switch {
		case have.dir:
			return "", ErrExists
		case mode == UploadKeep:
			p = path.Join(dir, freeName(path.Base(p), taken, false))
		case mode == UploadReplace:
			// Replace the file under its old name (also its case), so a
			// cloud that allows two files of one name keeps only one.
			old, err := f.NewObject(ctx, path.Join(dir, have.name))
			if err != nil {
				return "", err
			}
			if _, err := operations.RcatSize(ctx, f, old.Remote()+".uploading", in, size, modified, nil); err != nil {
				if obj, e := f.NewObject(context.WithoutCancel(ctx), old.Remote()+".uploading"); e == nil {
					_ = obj.Remove(context.WithoutCancel(ctx)) // ignore: the upload error is what counts
				}
				return "", err
			}
			up, err := f.NewObject(ctx, old.Remote()+".uploading")
			if err != nil {
				return "", err
			}
			if _, err := operations.Move(ctx, f, old, old.Remote(), up); err != nil {
				return "", err
			}
			d.forget(dir, true)
			return old.Remote(), nil
		default:
			return "", ErrExists
		}
	}
	if _, err := operations.RcatSize(ctx, f, p, in, size, modified, nil); err != nil {
		// What arrived of an upload that broke off is no file of the user.
		if obj, e := f.NewObject(context.WithoutCancel(ctx), p); e == nil {
			_ = obj.Remove(context.WithoutCancel(ctx)) // ignore: the upload error is what counts
		}
		return "", err
	}
	d.forget(dir, true)
	return p, nil
}
