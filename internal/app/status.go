// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package app

// The status of the vaults, for the page and the tray, as CryptBridge
// shows it: the uploads of the drives (rclone's write-back cache: what a
// program wrote into a drive is on this computer first and goes into the
// vault in the background), the files on their way, the space where a
// vault lives, and its size, counted on request. Plus the limits of the
// uploads, which count for all vaults together.

import (
	"context"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/accounting"
	"github.com/rclone/rclone/fs/rc"
	"github.com/rclone/rclone/fs/walk"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/jobs"
	"github.com/burnersen/CryptCentral/internal/keyring"
	"github.com/burnersen/CryptCentral/internal/userr"
)

const (
	// spaceEvery is how often the space where a vault lives is asked for.
	spaceEvery = 5 * time.Minute
	// spaceTimeout: a cloud that does not answer leaves the old value.
	spaceTimeout = 30 * time.Second

	// DefaultUploadsParallel is rclone's own --transfers.
	DefaultUploadsParallel = 4
	// MaxUploadsParallel: more uploads at once only crowd the line.
	MaxUploadsParallel = 16
	// MinUploadMBps: below it, uploading a film would take days.
	MinUploadMBps = 0.1
	// MaxUploadMBps is far above any home line.
	MaxUploadMBps = 10000
)

// Uploads are the files of the drives that are not safely in the vault yet.
type Uploads struct {
	Writing   int  `json:"writing"`   // being uploaded now
	Waiting   int  `json:"waiting"`   // waiting for their turn or for the last write
	Failed    int  `json:"failed"`    // rclone could not upload them and keeps trying
	CacheFull bool `json:"cacheFull"` // the disk of the cache is full
}

// Pending is the number of files that are not in the vault yet. rclone's
// count of open files is not used: a program keeps a written file open
// long after its upload (CryptBridge measured it on Windows).
func (u Uploads) Pending() int { return u.Writing + u.Waiting }

func (u *Uploads) add(o Uploads) {
	u.Writing += o.Writing
	u.Waiting += o.Waiting
	u.Failed += o.Failed
	u.CacheFull = u.CacheFull || o.CacheFull
}

// Transfer is one file on its way into or out of a vault.
type Transfer struct {
	Name    string  `json:"name"`
	Size    int64   `json:"size"`
	Bytes   int64   `json:"bytes"`
	Percent int     `json:"percent"`
	Speed   float64 `json:"speed"` // bytes per second
}

// Space is what the place of a vault holds: the cloud of its connection,
// or the disk of its folder. -1: unknown.
type Space struct {
	Total int64     `json:"total"`
	Used  int64     `json:"used"`
	Free  int64     `json:"free"`
	At    time.Time `json:"at"`
}

// Counting is a count of a vault's size that is running.
type Counting struct {
	Files   int64     `json:"files"`
	Bytes   int64     `json:"bytes"`
	Started time.Time `json:"started"`
}

// VaultStatus is what one vault is doing.
type VaultStatus struct {
	ID        string             `json:"id"`
	Open      bool               `json:"open"` // opened in this run (by the page or a drive)
	Uploads   Uploads            `json:"uploads"`
	Transfers []Transfer         `json:"transfers"` // files going up into the vault
	Downloads []Transfer         `json:"downloads"` // files read from it now (a film playing)
	Space     *Space             `json:"space,omitempty"`
	Size      *keyring.VaultSize `json:"size,omitempty"`
	Counting  *Counting          `json:"counting,omitempty"`
}

// State is the state of the whole program in a word, for the colour of
// the tray icon: "off" no drive, "on" drives connected, "busy" uploads
// on their way (do not switch the computer off), "problem" a drive that
// did not connect or files that could not be uploaded.
type State string

// The states of the program.
const (
	StateOff     State = "off"
	StateOn      State = "on"
	StateBusy    State = "busy"
	StateProblem State = "problem"
)

// Status is the status of all vaults.
type Status struct {
	State   State         `json:"state"`
	Uploads Uploads       `json:"uploads"` // of all vaults together
	Drives  int           `json:"drives"`  // connected drives
	Vaults  []VaultStatus `json:"vaults"`
}

// statusState is what the app keeps between two looks.
type statusState struct {
	mu       sync.Mutex
	space    map[string]*Space
	asking   map[string]bool
	counting map[string]*countRun
}

type countRun struct {
	Counting
	cancel context.CancelFunc
}

func (s *statusState) init() {
	if s.space == nil {
		s.space = map[string]*Space{}
		s.asking = map[string]bool{}
		s.counting = map[string]*countRun{}
	}
}

// Status gives the status of every vault; while locked (no keyring yet)
// it is empty. Asking for the space starts in the background when it is
// due, so this answers at once.
func (a *App) Status() Status {
	out := Status{State: StateOff, Vaults: []VaultStatus{}}
	k, err := a.keyringOrErr()
	if err != nil {
		return out
	}
	vaults := k.Data().Vaults
	ups, downs := transfersByFs()
	arriving := a.arrivingNow()
	a.mu.Lock()
	open := make(map[string]*drive.Drive, len(a.open))
	for id, d := range a.open {
		open[id] = d
	}
	drives := len(a.mounts)
	problems := len(a.driveErrs)
	a.mu.Unlock()

	a.stat.mu.Lock()
	a.stat.init()
	a.stat.mu.Unlock()
	for _, v := range vaults {
		vs := VaultStatus{ID: v.ID, Size: v.Size, Transfers: []Transfer{}, Downloads: []Transfer{}}
		if d, ok := open[v.ID]; ok {
			vs.Open = true
			vs.Uploads = uploadsOf(d.VFS().Stats())
			vs.Uploads.Writing += d.Sending() // uploads of the page, past the VFS
			f := fs.ConfigString(d.VFS().Fs())
			if list, ok := ups[f]; ok {
				vs.Transfers = list
			}
			if list, ok := downs[f]; ok {
				vs.Downloads = list
			}
		}
		a.stat.mu.Lock()
		if sp := a.stat.space[v.ID]; sp != nil {
			cp := *sp
			vs.Space = &cp
		}
		if c := a.stat.counting[v.ID]; c != nil {
			cp := c.Counting
			vs.Counting = &cp
		}
		due := (vs.Space == nil || a.now().Sub(vs.Space.At) >= spaceEvery) && !a.stat.asking[v.ID]
		if due {
			a.stat.asking[v.ID] = true
		}
		a.stat.mu.Unlock()
		if due {
			go a.askSpace(v)
		}
		vs.Uploads.Writing += arriving[v.ID] // in pieces on their way to this computer
		out.Uploads.add(vs.Uploads)
		out.Vaults = append(out.Vaults, vs)
	}
	out.Drives = drives
	switch {
	case problems > 0 || out.Uploads.Failed > 0 || out.Uploads.CacheFull:
		out.State = StateProblem
	case out.Uploads.Pending() > 0:
		out.State = StateBusy
	case drives > 0:
		out.State = StateOn
	}
	return out
}

// PendingUploads counts the files of all vaults that are not in their
// vault yet.
func (a *App) PendingUploads() int {
	drives, page := a.uploadsNow()
	return drives + page
}

// PageUploads counts the files a page is sending just now: a restart would
// cut them off. Files from a drive wait in the cache on the disk and go on by
// themselves after it.
func (a *App) PageUploads() int {
	_, page := a.uploadsNow()
	return page
}

func (a *App) uploadsNow() (drives, page int) {
	a.mu.Lock()
	open := make([]*drive.Drive, 0, len(a.open))
	for _, d := range a.open {
		open = append(open, d)
	}
	a.mu.Unlock()
	for _, d := range open {
		drives += uploadsOf(d.VFS().Stats()).Pending()
		page += d.Sending()
	}
	for _, c := range a.arrivingNow() {
		page += c
	}
	return drives, page
}

// uploadsOf reads the counts of rclone's cache from the statistics of a
// VFS (the same as rclone's "vfs/stats").
func uploadsOf(stats rc.Params) Uploads {
	cache, ok := stats["diskCache"].(rc.Params)
	if !ok {
		return Uploads{}
	}
	num := func(key string) int {
		if n, ok := cache[key].(int); ok {
			return n
		}
		return 0
	}
	full, _ := cache["outOfSpace"].(bool) // missing: not full
	return Uploads{Writing: num("uploadsInProgress"), Waiting: num("uploadsQueued"), Failed: num("erroredFiles"), CacheFull: full}
}

// transfersByFs gives the files on their way into a vault (ups) and out
// of it (downs: the cache reading a film), by the file system of the vault
// (rclone's config string). A file copied from one vault into another
// counts as going up into the other.
func transfersByFs() (ups, downs map[string][]Transfer) {
	ups, downs = map[string][]Transfer{}, map[string][]Transfer{}
	var list []rc.Params
	for _, st := range transferStats() {
		stats, err := st.RemoteStats(false)
		if err != nil {
			continue
		}
		more, _ := stats["transferring"].([]rc.Params) // none: nothing on its way
		list = append(list, more...)
	}
	for _, t := range list {
		name, _ := t["name"].(string)
		tr := Transfer{Name: name}
		// The types of rclone's rcStats (1.76.0); a field missing or of
		// another type stays 0, the row is shown without it.
		tr.Size, _ = t["size"].(int64)
		tr.Bytes, _ = t["bytes"].(int64)
		tr.Percent, _ = t["percentage"].(int)
		tr.Speed, _ = t["speed"].(float64)
		src, _ := t["srcFs"].(string)
		dst, _ := t["dstFs"].(string)
		switch {
		case dst != "":
			ups[dst] = append(ups[dst], tr)
		case src != "":
			downs[src] = append(downs[src], tr)
		}
	}
	for _, m := range []map[string][]Transfer{ups, downs} {
		for f := range m {
			sort.Slice(m[f], func(i, j int) bool { return m[f][i].Name < m[f][j].Name })
		}
	}
	return ups, downs
}

// transferStats gives rclone's global stats and those of every job: a job
// counts its transfers in a group of its own, the global stats do not
// hold them.
func transferStats() []*accounting.StatsInfo {
	out := []*accounting.StatsInfo{accounting.GlobalStats()}
	call := rc.Calls.Get("core/group-list")
	if call == nil {
		return out
	}
	res, err := call.Fn(context.Background(), nil)
	if err != nil {
		return out
	}
	names, _ := res["groups"].([]string) // none: no job ran yet
	for _, n := range append([]string(nil), names...) {
		if strings.HasPrefix(n, jobs.GroupPrefix) {
			out = append(out, accounting.StatsGroup(context.Background(), n))
		}
	}
	return out
}

// askSpace asks the cloud or the disk of a vault how much space it has.
func (a *App) askSpace(v keyring.Vault) {
	defer func() {
		a.stat.mu.Lock()
		delete(a.stat.asking, v.ID)
		a.stat.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(a.ctx, spaceTimeout)
	defer cancel()
	f, err := openVaultFs(ctx, v)
	if err != nil {
		return // the vault shows its problem where it is used
	}
	sp := a.spaceOf(ctx, f, v.ID)
	a.stat.mu.Lock()
	a.stat.space[v.ID] = sp
	a.stat.mu.Unlock()
}

// FreeNow asks how much room a vault has right now; -1: its cloud does not
// say, or not in time. dir is the folder it is for: a disk of "This
// computer" can hold others.
func (a *App) FreeNow(ctx context.Context, id string, d *drive.Drive, dir string) int64 {
	if free, ok := d.FreeIn(dir); ok {
		return free
	}
	ctx, cancel := context.WithTimeout(ctx, spaceTimeout)
	defer cancel()
	return a.spaceOf(ctx, d.Fs(), id).Free
}

func (a *App) spaceOf(ctx context.Context, f fs.Fs, id string) *Space {
	about := f.Features().About
	sp := &Space{Total: -1, Used: -1, Free: -1, At: a.now()}
	if about != nil {
		u, err := about(ctx)
		if err != nil {
			a.log.Debug("space of a vault", "vault", id, "err", err)
		} else {
			value := func(p *int64) int64 {
				if p == nil {
					return -1
				}
				return *p
			}
			sp.Total, sp.Used, sp.Free = value(u.Total), value(u.Used), value(u.Free)
			if sp.Free < 0 && sp.Total >= 0 && sp.Used >= 0 {
				sp.Free = sp.Total - sp.Used
			}
		}
	}
	return sp
}

// CountSize starts counting the files of a vault (all but its trash). The
// result is kept with the vault; the page shows the count while it runs.
func (a *App) CountSize(id string) error {
	k, err := a.keyringOrErr()
	if err != nil {
		return err
	}
	v, ok := findVault(k.Data(), id)
	if !ok {
		return errNoVault()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	run := &countRun{Counting: Counting{Started: a.now()}, cancel: cancel}
	a.stat.mu.Lock()
	a.stat.init()
	if a.stat.counting[id] != nil {
		a.stat.mu.Unlock()
		cancel()
		return nil // counting already
	}
	a.stat.counting[id] = run
	a.stat.mu.Unlock()
	go a.count(ctx, v, run)
	return nil
}

// CancelCount stops counting the size of a vault.
func (a *App) CancelCount(id string) {
	a.stat.mu.Lock()
	defer a.stat.mu.Unlock()
	a.stat.init()
	if c := a.stat.counting[id]; c != nil {
		c.cancel()
	}
}

func (a *App) count(ctx context.Context, v keyring.Vault, run *countRun) {
	defer func() {
		run.cancel()
		a.stat.mu.Lock()
		delete(a.stat.counting, v.ID)
		a.stat.mu.Unlock()
	}()
	f, err := openVaultFs(ctx, v)
	if err != nil {
		a.log.Warn("size of a vault: not opened", "vault", v.ID, "err", err)
		return
	}
	var files, bytes int64
	err = walk.ListR(ctx, f, "", true, -1, walk.ListObjects, func(entries fs.DirEntries) error {
		entries.ForObject(func(o fs.Object) {
			if !v.Plain && drive.Protected(o.Remote()) {
				return
			}
			files++
			if s := o.Size(); s > 0 {
				bytes += s
			}
		})
		a.stat.mu.Lock()
		run.Files, run.Bytes = files, bytes
		a.stat.mu.Unlock()
		return nil
	})
	if err != nil {
		if ctx.Err() == nil {
			a.log.Warn("size of a vault: counting failed", "vault", v.ID, "err", err)
		}
		return
	}
	k, err := a.keyringOrErr()
	if err != nil {
		return
	}
	size := &keyring.VaultSize{Bytes: bytes, Files: files, At: a.now().UTC()}
	if err := k.Update(func(d *keyring.Data) error {
		for i := range d.Vaults {
			if d.Vaults[i].ID == v.ID {
				d.Vaults[i].Size = size
			}
		}
		return nil
	}); err != nil {
		a.log.Warn("size of a vault: not saved", "vault", v.ID, "err", err)
	}
	a.log.Info("size of a vault counted", "vault", v.ID, "files", files, "bytes", bytes)
}

// SetUploadLimits sets how the vaults write into their clouds, for all of
// them together and at once, also for uploads already running: parallel
// files uploaded at the same time (below 1: rclone's default), mbps the
// upload speed in MB/s (1 MB = 1,000,000 bytes; 0: no limit). The speed
// limit works where rclone talks to the network, so a vault in a folder
// on this computer (a cloud app, a disk) and every download stay at full
// speed.
func SetUploadLimits(parallel int, mbps float64) {
	if parallel < 1 {
		parallel = DefaultUploadsParallel
	}
	// rclone's write-back reads Transfers each time it starts an upload
	// (rclone 1.76.0, vfs/vfscache/writeback); a plain int written while
	// it may read it, as rclone's own "options/set" does.
	fs.GetConfig(context.Background()).Transfers = parallel
	rate := fs.BwPair{Rx: -1, Tx: -1}
	if b := math.Round(mbps * 1e6); b > 0 {
		rate.Tx = fs.SizeSuffix(b)
	}
	bwMu.Lock()
	defer bwMu.Unlock()
	if bwSet && rate == bwNow {
		return // rclone logs every change; a save of other settings is none
	}
	bwSet, bwNow = true, rate
	accounting.TokenBucket.SetBwLimit(rate)
}

var (
	bwMu  sync.Mutex
	bwSet bool      // SetUploadLimits handed a rate to rclone
	bwNow fs.BwPair // that rate
)

// CheckUploadLimits tells whether the limits of the uploads can be used.
func CheckUploadLimits(parallel int, mbps float64) error {
	if parallel < 1 || parallel > MaxUploadsParallel {
		return userr.New(http.StatusBadRequest, "Uploads at the same time must be between 1 and 16.", "4 suits most lines.")
	}
	if mbps != 0 && (mbps < MinUploadMBps || mbps > MaxUploadMBps) {
		return userr.New(http.StatusBadRequest, "The upload speed must be between 0.1 and 10000 MB/s.", "Leave it empty for no limit.")
	}
	return nil
}
