// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

// Changing a vault: new folder, rename, move, copy, upload, delete. These
// work on rclone's file system of the vault (fs.Fs), not through the VFS:
// a move inside a cloud is then one call to the cloud instead of a
// download and an upload, and nothing waits in a write cache. The VFS is
// told afterwards which folders changed, so the next listing is fresh.
//
// Nothing here overwrites: a name that is taken gets " (2)" and so on (or
// the file stays where it was, Move),
// unless an upload asks to replace a file. Delete deletes for good; the
// trash of a vault (trash.go) only keeps what earlier versions put there. The top of the vault, its check
// file and its trash can not be renamed, moved or deleted.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/operations"
	"github.com/rclone/rclone/fs/walk"
	"github.com/rclone/rclone/lib/encoder"
	"github.com/rclone/rclone/vfs"

	"github.com/burnersen/CryptCentral/internal/oldname"
	"github.com/burnersen/CryptCentral/internal/vault"
)

const checkFile = vault.CheckFileName

// isCheckFile: the check file of the vault, or the one of a version before
// 1.0.0, which goes when the vault opens (DropTrashes). Neither is shown.
func isCheckFile(name string) bool { return name == checkFile || name == oldname.CheckFile }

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
)

// maxNameBytes keeps names short enough for the encrypted name: rclone's
// standard name encryption makes a name about 1.6 times as long, and most
// clouds allow 255 bytes.
const maxNameBytes = 150

// ValidName says whether n can be the name of a file or folder.
func ValidName(n string) bool { return validName(n, maxNameBytes) }

// MaxName is the longest name of a new file here, in bytes. A folder without
// encryption takes what the disk does, with room for the ending a file has
// while it is written.
func (d *Drive) MaxName() int {
	if d.plain != "" {
		return 230
	}
	return maxNameBytes
}

func validName(n string, longest int) bool {
	if n == "" || n == "." || n == ".." || len(n) > longest || !utf8.ValidString(n) {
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

// protected is Drive.protected for a vault.
func protected(p string) bool {
	return p == "" || isCheckFile(p) || p == TrashDir || strings.HasPrefix(p, TrashDir+"/")
}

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
func (d *Drive) Fs() fs.Fs { return d.f }

// forget tells the VFS that p changed: its folder is read afresh, and for
// a folder also everything below it.
func (d *Drive) forget(p string, dir bool) {
	defer d.news.bump() // pages showing this vault look again
	defer d.index.mark(p)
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
	if dir {
		stale(root, p)
	}
}

// stale makes the VFS read the folder dir again on its next listing.
// ForgetPath alone does not when the folder or one below it holds a file
// that waits for its upload (a virtual entry): rclone then keeps the old
// listing as it is, and a folder just made beside it stayed hidden
// (0.29.14, found on a server whose drive had uploads waiting). A path
// below dir marks dir itself stale; the waiting files stay listed.
func stale(root *vfs.Dir, dir string) {
	root.ForgetPath(path.Join(dir, "\x00"), fs.EntryObject)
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
	// What a folder of this computer does not list has a name too: a
	// copy would take the place of a link.
	if l, ok := f.(localFolder); ok {
		there, _ := os.ReadDir(fullPath(l.dir, dir)) // ignore: it was listed above
		for _, e := range there {
			name := encoder.OS.ToStandardName(e.Name())
			if _, ok := out[strings.ToLower(name)]; !ok {
				out[strings.ToLower(name)] = nameKind{name: name, dir: e.IsDir()}
			}
		}
	}
	return out, nil
}

// NamedFile is a file of a folder; Size is -1 when it is not known.
type NamedFile struct {
	Name string
	Size int64
}

// FilesIn gives the files right in the folder dir, those that still wait
// for their upload too.
func (d *Drive) FilesIn(ctx context.Context, dir string) ([]NamedFile, error) {
	dir, err := Clean(dir)
	if err != nil {
		return nil, err
	}
	entries, err := d.Fs().List(ctx, dir)
	if err != nil && !errors.Is(err, fs.ErrorDirNotFound) {
		return nil, err
	}
	var files []NamedFile
	entries.ForObject(func(o fs.Object) { files = append(files, NamedFile{path.Base(o.Remote()), o.Size()}) })
	for _, p := range d.waitingFiles() {
		if p = strings.TrimPrefix(p, "/"); parentOf(p) == dir {
			files = append(files, NamedFile{path.Base(p), -1})
		}
	}
	return files, nil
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

// FreeStem returns stem, or "stem (2)" and so on, so that in the folder dir
// no file has that name with one of these endings: files that belong
// together, as a film and its subtitles, keep the same name.
func (d *Drive) FreeStem(ctx context.Context, dir, stem string, endings []string) (string, error) {
	if dir == "." { // path.Dir of a file at the top
		dir = ""
	}
	dir, err := Clean(dir)
	if err != nil {
		return "", err
	}
	taken, err := namesIn(ctx, d.Fs(), dir)
	if err != nil {
		return "", err
	}
	name := stem
	for i := 2; slices.ContainsFunc(endings, func(e string) bool { _, ok := taken[strings.ToLower(name+e)]; return ok }); i++ {
		name = fmt.Sprintf("%s (%d)", stem, i)
	}
	return name, nil
}

// Mkdir makes the folder name in dir and returns its path.
func (d *Drive) Mkdir(ctx context.Context, dir, name string) (string, error) {
	defer d.forgetSizes(dir)

	dir, err := Clean(dir)
	if err != nil {
		return "", err
	}
	if !ValidName(name) {
		return "", ErrBadName
	}
	p := path.Join(dir, name)
	if d.protected(p) || d.closed(dir) {
		return "", d.refused()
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
	defer d.forgetSizes(p)

	p, err := Clean(p)
	if err != nil {
		return "", err
	}
	if d.protected(p) {
		return "", d.refused()
	}
	if !ValidName(name) {
		return "", ErrBadName
	}
	dir := parentOf(p)
	to := path.Join(dir, name)
	if to == p {
		return p, nil
	}
	if d.protected(to) {
		return "", d.refused()
	}
	f := d.Fs()
	link, _, _ := d.linkAt(ctx, p) // ignore: one that leads nowhere gets a new name too
	var obj fs.Object
	var isDir bool
	if !link {
		if obj, isDir, err = stat(ctx, f, p); err != nil {
			return "", err
		}
	}
	taken, err := namesIn(ctx, f, dir)
	if err != nil {
		return "", err
	}
	sameName := strings.EqualFold(path.Base(p), name)
	if _, ok := taken[strings.ToLower(name)]; ok && !sameName {
		return "", ErrExists
	}
	if link {
		err := os.Rename(d.diskPath(p), d.diskPath(to))
		d.forget(dir, true)
		if err != nil {
			return "", err
		}
		return to, nil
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
	return d.transfer(ctx, paths, target, dir, moving, prog, done, nil)
}

// Move is Transfer for moving, but what has a name that is taken in the
// target stays where it is, a folder with all that is in it: left is
// called with its path, and the others go on.
func (d *Drive) Move(ctx context.Context, paths []string, target *Drive, dir string, prog *Progress, done func(from, to string), left func(p string)) error {
	return d.transfer(ctx, paths, target, dir, true, prog, done, left)
}

func (d *Drive) transfer(ctx context.Context, paths []string, target *Drive, dir string, moving bool, prog *Progress, done func(from, to string), left func(p string)) error {
	defer d.forgetSizes(paths...)
	defer func() { target.forgetSizes(dir) }() // dir as cleaned below

	dir, err := Clean(dir)
	if err != nil {
		return err
	}
	if target.closed(dir) {
		return target.refused()
	}
	src, dst := d.Fs(), target.Fs()
	type item struct {
		p     string
		obj   fs.Object
		isDir bool
		link  bool // goes as a link where that is possible
	}
	var items []item
	for _, raw := range paths {
		p, err := Clean(raw)
		if err != nil {
			return err
		}
		if d.mayNotLeave(p, moving) {
			return d.refused()
		}
		if target == d && (dir == p || strings.HasPrefix(dir+"/", p+"/")) {
			return ErrIntoItself
		}
		if d.intoItself(p, target, dir) {
			return ErrIntoItself
		}
		link, obj, err := d.linkAt(ctx, p)
		if link && moving && target.guard == nil {
			return ErrLinkStays
		}
		isDir := link && obj == nil && err == nil
		if !link {
			obj, isDir, err = stat(ctx, src, p)
		}
		if err != nil && !(link && target.guard != nil) {
			return err
		}
		items = append(items, item{p, obj, isDir, link})
	}
	taken, err := namesIn(ctx, dst, dir)
	if err != nil {
		return err
	}
	if left != nil {
		// A file on its way to the cloud has its name already.
		for _, p := range target.waitingFiles() {
			if below, ok := strings.CutPrefix("/"+p, path.Join("/", dir)+"/"); ok || dir == "" {
				name, _, isDir := strings.Cut(strings.TrimPrefix(below, "/"), "/")
				taken[strings.ToLower(name)] = nameKind{name: name, dir: isDir}
			}
		}
		stay := func(it item) bool {
			if target == d && parentOf(it.p) == dir {
				return false // already there
			}
			name := strings.ToLower(path.Base(it.p))
			if _, ok := taken[name]; ok {
				left(it.p)
				return true
			}
			taken[name] = nameKind{name: path.Base(it.p), dir: it.isDir} // two of one name: the first goes
			return false
		}
		items = slices.DeleteFunc(items, stay)
	}
	for _, it := range items {
		if it.obj != nil {
			prog.add(1, it.obj.Size())
		}
	}
	var stayed error
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if moving && target == d && parentOf(it.p) == dir {
			continue // already there
		}
		name := path.Base(it.p)
		if left == nil {
			name = freeName(name, taken, it.isDir)
			taken[strings.ToLower(name)] = nameKind{name: name, dir: it.isDir}
		}
		to := path.Join(dir, name)
		if asLink := it.link && target.guard != nil; asLink {
			err = placeLink(d.diskPath(it.p), target.diskPath(to), moving)
			if err == nil && it.obj != nil {
				prog.step()
			}
			// Windows lets not everyone make links: then a copy of what it
			// leads to.
			if err != nil && !moving && (it.obj != nil || it.isDir) {
				err = copyTo(ctx, src, it.p, it.obj, it.isDir, dst, to, prog)
			}
		} else if moving {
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
		if errors.Is(err, ErrSomeStay) {
			stayed, err = err, nil // the others go on
		}
		if err != nil {
			return err
		}
		if done != nil {
			done(it.p, to)
		}
	}
	return stayed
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
	}, true); err != nil {
		return err
	}
	if err := operations.Rmdirs(ctx, src, p, false); err != nil {
		if _, ok := src.(localFolder); ok {
			return errors.Join(ErrSomeStay, err)
		}
		return err
	}
	return nil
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
	}, false)
}

// eachFile makes the folders below p again below to in dst and calls fn
// for every file, with its new path. Links of this computer go as links to
// another place of it, into a vault they do not go.
func eachFile(ctx context.Context, src fs.Fs, p string, dst fs.Fs, to string, prog *Progress, fn func(fs.Object, string) error, moving bool) error {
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
	rel := func(remote string) string {
		return path.Join(to, strings.TrimPrefix(strings.TrimPrefix(remote, p), "/"))
	}
	if err := dst.Mkdir(ctx, to); err != nil {
		return err
	}
	for _, dir := range dirs {
		if err := dst.Mkdir(ctx, rel(dir)); err != nil {
			return err
		}
	}
	for _, dir := range append(dirs, p) {
		placeLinks(src, dir, dst, rel(dir), moving)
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
// not stick on some clouds (pCloud on a server). A cloud may still keep
// what was deleted in its own trash.
//
// It works as deleting on the drive does, and is as fast (0.27.1): the VFS
// knows the file from the listing the page shows, deletes it in the cloud
// with one call, drops its copy in the cache, stops an upload of it that
// still waits (which would bring it back) and takes it out of its listing.
// No folder is listed again for it. A folder is purged with one call; only
// the folder it was in is read afresh. The cloud is asked first only for
// what the VFS does not know.
//
// In a folder without encryption it goes into the trash of the computer
// (deletePlain).
func (d *Drive) Delete(ctx context.Context, paths []string, prog *Progress) error {
	defer d.forgetSizes(paths...)

	for _, raw := range paths {
		p, err := Clean(raw)
		if err != nil {
			return err
		}
		if d.protected(p) {
			return d.refused()
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		prog.add(1, 0)
		err = d.deleteOne(ctx, p)
		prog.step()
		if err != nil {
			return err
		}
	}
	return nil
}

// deleteOne deletes one file or folder.
func (d *Drive) deleteOne(ctx context.Context, p string) error {
	if d.Plain() {
		return d.deletePlain(p)
	}
	node, err := d.vfs.Stat(p)
	switch {
	case err != nil:
		// The VFS does not know it (any more): the cloud decides.
	case node.IsDir():
		return d.deleteDir(ctx, p, node)
	default:
		if node.Remove() == nil {
			return nil // gone in the cloud, the cache and the listing
		}
		// The VFS may hold an old view of the file: the cloud decides.
	}
	obj, isDir, err := stat(ctx, d.Fs(), p)
	d.forget(parentOf(p), true) // the listing was not right: read afresh
	if err != nil {
		return err
	}
	if isDir {
		return d.deleteDir(ctx, p, nil)
	}
	return operations.DeleteFile(ctx, obj)
}

// deleteDir removes a folder with all it holds: one call to the cloud.
// While uploads wait, its files first go one by one through the VFS (node,
// if the VFS knows the folder), so that none of them comes back.
func (d *Drive) deleteDir(ctx context.Context, p string, node vfs.Node) error {
	if node != nil && d.Waiting() > 0 {
		err := node.RemoveAll()
		d.forget(parentOf(p), true)
		if err == nil {
			return nil
		}
		// Not final: the purge removes the rest, if there is any.
		if _, _, err := stat(ctx, d.Fs(), p); errors.Is(err, ErrNotFound) {
			return nil
		}
	}
	err := operations.Purge(ctx, d.Fs(), p)
	d.forget(p, true)
	d.forget(parentOf(p), true)
	if errors.Is(err, fs.ErrorDirNotFound) {
		return nil // gone already
	}
	return err
}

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
	defer d.forgetSizes(p)

	p, err := Clean(p)
	if err != nil {
		return "", err
	}
	if p == "" || d.protected(p) {
		return "", d.refused()
	}
	for _, part := range strings.Split(p, "/") {
		if !validName(part, d.MaxName()) {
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
			if link, _, _ := d.linkAt(ctx, path.Join(dir, have.name)); link { // ignore: where it leads does not matter
				return "", ErrExists
			}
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
