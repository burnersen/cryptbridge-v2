// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

// No half uploads left in a vault (0.50.1, the user's pCloud vault, films
// loaded straight into its drive). rclone uploads to some clouds (pCloud,
// SFTP, SMB, FTP) under a name of its own first, "film.mp4.1a2b3c4d.partial",
// and gives the file its real name when it is whole. An upload is stopped
// when the file is renamed, changed or deleted meanwhile, which programs do
// that write into a drive: rclone then wants to remove the half file, but
// asks with the very context that was just cancelled, so the request never
// leaves the computer and the file stays for good, up to the size of the
// film. noTrash, the layer every upload of a vault goes through, therefore
// removes it here, with a context of its own.
//
// Known fault of rclone, open as of 29.12.2026: removeFailedPartialCopy in
// its fs/operations/copy.go, the same in 1.76.0, 1.76.1 and the development
// state of 26.12.2026. Whether a newer rclone still has it: let drop return
// at once and run TestStoppedUploadLeavesNothing. While it fails that way,
// this file is needed.

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"regexp"
	"sync"
	"time"

	"github.com/rclone/rclone/fs"
)

// partialName is the name rclone gives an upload on its way: a checksum of
// eight digits and its suffix.
var partialName = regexp.MustCompile(`\.[0-9a-f]{8}\.partial$`)

const dropTime = 20 * time.Second // for removing one half file

// partials knows which half files are being uploaded or removed right now:
// the next try of the same file has the same name.
type partials struct {
	mu   sync.Mutex
	free *sync.Cond // a name in gone is free again
	busy map[string]int
	gone map[string]bool
	hide map[string]bool // not shown: on their way, or about to be removed

	// again: a cloud can keep what arrived a moment after the upload was
	// stopped, so it is looked at again after these times.
	again []time.Duration
}

func newPartials() *partials {
	p := &partials{busy: map[string]int{}, gone: map[string]bool{}, hide: map[string]bool{},
		again: []time.Duration{10 * time.Second, time.Minute}}
	p.free = sync.NewCond(&p.mu)
	return p
}

// begin notes an upload; it waits while a file of this name is removed.
func (p *partials) begin(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for p.gone[name] {
		p.free.Wait()
	}
	p.busy[name]++
	p.hide[name] = true
}

func (p *partials) end(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.busy[name]--; p.busy[name] <= 0 {
		delete(p.busy, name)
	}
}

// show ends hiding a name: the file has its real one now, or could not be
// removed, and then the user must be able to see and delete it.
func (p *partials) show(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.busy[name] == 0 {
		delete(p.hide, name)
	}
}

// visible leaves the half files of running uploads out of a listing.
func (p *partials) visible(entries fs.DirEntries) fs.DirEntries {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.hide) == 0 {
		return entries
	}
	kept := make(fs.DirEntries, 0, len(entries))
	for _, e := range entries {
		if !p.hide[e.Remote()] {
			kept = append(kept, e)
		}
	}
	return kept
}

// drop removes the half file name at once and looks again later. The caller
// has ended its upload; one that began anew is left alone.
func (p *partials) drop(ctx context.Context, f fs.Fs, name string) {
	ctx = context.WithoutCancel(ctx)
	p.remove(ctx, f, name)
	go func() {
		for _, wait := range p.again {
			time.Sleep(wait)
			p.remove(ctx, f, name)
		}
		p.show(name)
	}()
}

func (p *partials) remove(ctx context.Context, f fs.Fs, name string) {
	p.mu.Lock()
	if p.busy[name] > 0 || p.gone[name] {
		p.mu.Unlock()
		return
	}
	p.gone[name] = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.gone, name)
		p.free.Broadcast()
		p.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(ctx, dropTime)
	defer cancel()
	o, err := f.NewObject(ctx, name)
	if err == nil {
		err = o.Remove(ctx)
	}
	if err != nil && !errors.Is(err, fs.ErrorObjectNotFound) && !errors.Is(err, fs.ErrorDirNotFound) {
		slog.Warn("a half upload could not be removed", "err", err) // no name: it is private
	}
}

// List leaves out what is only on its way.
func (n noTrash) List(ctx context.Context, dir string) (fs.DirEntries, error) {
	entries, err := n.Fs.List(ctx, dir)
	return n.half.visible(entries), err
}

func (n noTrash) listP(do func(context.Context, string, fs.ListRCallback) error) func(context.Context, string, fs.ListRCallback) error {
	if do == nil {
		return nil
	}
	return func(ctx context.Context, dir string, callback fs.ListRCallback) error {
		return do(ctx, dir, func(entries fs.DirEntries) error { return callback(n.half.visible(entries)) })
	}
}

// Put uploads a file; a half one never stays.
func (n noTrash) Put(ctx context.Context, in io.Reader, src fs.ObjectInfo, options ...fs.OpenOption) (fs.Object, error) {
	name := src.Remote()
	if !partialName.MatchString(name) {
		return n.Fs.Put(ctx, in, src, options...)
	}
	n.half.begin(name)
	o, err := n.Fs.Put(ctx, in, src, options...)
	n.half.end(name)
	if err == nil && ctx.Err() != nil {
		// Whole, but stopped before it got its name: rclone would only give
		// up with the next request.
		err = ctx.Err()
	}
	if err != nil {
		n.half.drop(ctx, n.Fs, name)
		return nil, err
	}
	return o, nil
}

// move gives a file its new name; an upload that was stopped just then does
// not stay under its own name.
func (n noTrash) move(do func(context.Context, fs.Object, string) (fs.Object, error)) func(context.Context, fs.Object, string) (fs.Object, error) {
	if do == nil {
		return nil
	}
	return func(ctx context.Context, src fs.Object, remote string) (fs.Object, error) {
		o, err := do(ctx, src, remote)
		if err != nil && ctx.Err() != nil && partialName.MatchString(src.Remote()) {
			n.half.drop(ctx, n.Fs, src.Remote())
		} else if err == nil {
			n.half.show(src.Remote())
		}
		return o, err
	}
}
