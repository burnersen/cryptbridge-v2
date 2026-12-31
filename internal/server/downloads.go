// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

// The job behind fetch.go. Each has a folder of its own, <data>/downloads/ID,
// with what is loaded and a sealed note of what is still to do ("job"), so
// it takes breaks and goes on after a restart of the program where it was
// (0.53, the user's wish; the keyring must be open for it). For each video:
//
//	load   into <folder>/N; it goes on in there after a break
//	check  a real video, repaired if need be, with its name in the vault
//	save   into the vault, then its subtitles beside it
//
// What was loaded is not loaded again: when only the last step fails (the
// cloud does not answer, or is full), that one is tried again, for days if
// need be (saveWaits). Meanwhile the other videos go on. The logins never lie
// in this folder; they are made anew for every try, in the work folder.
// Whatever ends a job for good, nothing is left behind.

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rclone/rclone/lib/diskusage"

	"github.com/burnersen/cryptbridge-v2/internal/atomicfile"
	"github.com/burnersen/cryptbridge-v2/internal/cleanname"
	"github.com/burnersen/cryptbridge-v2/internal/drive"
	"github.com/burnersen/cryptbridge-v2/internal/jobs"
	"github.com/burnersen/cryptbridge-v2/internal/keyring"
	"github.com/burnersen/cryptbridge-v2/internal/probe"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
	"github.com/burnersen/cryptbridge-v2/internal/ytdlp"
)

const (
	downloadsFolder = "downloads"
	downloadNote    = "job"      // the sealed note in the folder of a job
	downloadLabel   = "download" // of its seal
	downloadRoom    = 1 << 30    // stays free on the disk of this computer
)

// keptFetch is the note of a job.
type keptFetch struct {
	Owner   string       `json:"owner,omitempty"` // jobs.Job.Owner
	By      string       `json:"by,omitempty"`
	Vault   string       `json:"vault"`
	Folder  string       `json:"folder"`
	How     fetchHow     `json:"how"`
	Of      int          `json:"of"`
	Items   []*fetchItem `json:"items"` // still to do
	Live    fetchLive    `json:"live"`  // what became of the others
	Paused  bool         `json:"paused,omitempty"`
	Started time.Time    `json:"started"`
}

// fetchItem is one video of a job and how far it is.
type fetchItem struct {
	wanted
	N       int       `json:"n"`                 // which one, from 1; its folder
	Stream  bool      `json:"stream,omitempty"`  // a live stream: its recording has begun
	Loaded  string    `json:"loaded,omitempty"`  // the file, in the folder of the job
	Ready   string    `json:"ready,omitempty"`   // it is checked, and this is its name
	Saved   string    `json:"saved,omitempty"`   // where it is in the vault; its subtitles are not yet
	Subs    bool      `json:"subs,omitempty"`    // it has some
	Missing int       `json:"missing,omitempty"` // parts the site does not have
	Tries   int       `json:"tries,omitempty"`   // that failed on the way to the site
	Refused int       `json:"refused,omitempty"` // that failed on the way into the vault
	Next    time.Time `json:"next,omitzero"`     // not again before

	why error // of the last one
}

// saveWaits are the pauses after a file did not get into the vault; the last
// one again and again, saveTries times in all (three days).
var (
	saveWaits = []time.Duration{30 * time.Second, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}
	saveTries = 75
)

// tryLater is an error that may be gone after a while.
type tryLater struct {
	error
	save bool // on the way into the vault
}

func (l *tryLater) Unwrap() error { return l.error }

var errBreak = errors.New("the user wants a break")

// download is a job at work.
type download struct {
	s     *Server
	dir   string
	k     *keyring.Keyring
	kept  *keptFetch
	films *vaultFilms // nil: other versions are not looked for
	now   fetchLive
	live  jobs.Live
	steps jobs.Steps
}

func (s *Server) downloadsDir() string { return filepath.Join(s.opt.DataDir, downloadsFolder) }

// startDownload begins a new job and gives its id.
func (s *Server) startDownload(kept *keptFetch) (string, error) {
	k, err := s.app.Keyring()
	if err != nil {
		return "", err
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails (Go 1.24 and newer)
	kept.Started = time.Now()
	dl := &download{s: s, dir: filepath.Join(s.downloadsDir(), hex.EncodeToString(b)), k: k, kept: kept}
	if err := os.MkdirAll(dl.dir, 0o700); err != nil {
		return "", userr.Wrap(err, http.StatusInternalServerError, "The download could not be started.", "The log has the details.")
	}
	if err := dl.note(); err != nil {
		_ = os.RemoveAll(dl.dir) // ignore: removed at the next start
		return "", userr.Wrap(err, http.StatusInternalServerError, "The download could not be started.", "The log has the details.")
	}
	return dl.start(), nil
}

// resumeDownloads goes on with the jobs the last run of the program left:
// left are their folders, listed before a new one can begin. Called once, as
// soon as the keyring is open.
func (s *Server) resumeDownloads(left []os.DirEntry) {
	k, err := s.app.Keyring()
	if err != nil {
		return
	}
	var list []*download
	for _, e := range left {
		dl := &download{s: s, dir: filepath.Join(s.downloadsDir(), e.Name()), k: k, kept: &keptFetch{}}
		data, err := os.ReadFile(filepath.Join(dl.dir, downloadNote))
		if err == nil {
			data, err = k.Unseal(downloadLabel, data)
		}
		if err == nil {
			err = json.Unmarshal(data, dl.kept)
		}
		if err != nil || len(dl.kept.Items) == 0 {
			s.log.Warn("a download of the last run cannot go on, its folder is removed", "err", err)
			_ = os.RemoveAll(dl.dir) // ignore: tried again at the next start
			continue
		}
		list = append(list, dl)
	}
	slices.SortFunc(list, func(a, b *download) int { return a.kept.Started.Compare(b.kept.Started) })
	for _, dl := range list {
		dl.start()
	}
	if len(list) > 0 {
		s.log.Info("downloads of the last run go on", "jobs", len(list))
	}
}

// note writes down how far the job is.
func (dl *download) note() error {
	data, err := json.Marshal(dl.kept)
	if err != nil {
		return err
	}
	if data, err = dl.k.Seal(downloadLabel, data); err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(dl.dir, downloadNote), data, 0o600)
}

// noted is note while the job runs: without it only a restart would go back
// a step.
func (dl *download) noted() {
	if err := dl.note(); err != nil {
		dl.s.log.Warn("the state of a download could not be written", "err", err)
	}
}

func (dl *download) start() string {
	k := dl.kept
	info := jobs.Job{Kind: "fetch", Owner: k.Owner, By: k.By, Vault: k.Vault, Dir: k.Folder, Count: k.Of,
		Title: k.Items[0].Title, Pauses: true, Paused: k.Paused, Lasts: true}
	return dl.s.jobs.StartLive(info, func(ctx context.Context, _ *drive.Progress, steps jobs.Steps, live jobs.Live) error {
		dl.steps, dl.live, dl.now = steps, live, k.Live
		dl.now.Of, dl.now.fetchHow = k.Of, k.How
		err := dl.run(ctx)
		if ctx.Err() == nil || context.Cause(ctx) == jobs.ErrStopped { // else the program ends: it goes on next time
			if rerr := os.RemoveAll(dl.dir); rerr != nil {
				dl.s.log.Warn("the folder of a download could not be removed", "err", rerr)
			}
		}
		return err
	})
}

// who may see what the job loads: the one who started it, as things are now.
func (dl *download) who() (who, bool) {
	if dl.kept.Owner == "" {
		return who{owner: true}, true
	}
	acc, ok := dl.s.app.Account(dl.kept.Owner)
	return who{account: acc}, ok
}

// run does the videos one after the other. A single one fails with its own
// reason; of several the others go on, and the page lists what did not load.
func (dl *download) run(ctx context.Context) error {
	var last error
	for len(dl.kept.Items) > 0 {
		if err := dl.takeBreak(ctx); err != nil {
			return err
		}
		item, err := dl.nextItem(ctx)
		if err != nil {
			return err
		}
		if item == nil {
			continue
		}
		dl.now.N, dl.now.Title, dl.now.Speed, dl.now.Left = item.N, item.Title, 0, 0
		dl.now.Wait = nil
		dl.live(dl.now)
		err = dl.one(ctx, item)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		dl.now.Live, dl.now.Bytes = 0, 0
		if errors.Is(err, errBreak) || dl.waits(item, err) {
			dl.noted()
			continue
		}
		if last = err; err != nil {
			dl.failed(item, err)
		} else if item.Missing > 0 {
			dl.now.Gaps = append(slices.Clone(dl.now.Gaps), fetchGap{Title: dl.now.Title, Parts: item.Missing})
		}
		dl.kept.Items = slices.DeleteFunc(dl.kept.Items, func(i *fetchItem) bool { return i == item })
		dl.kept.Live = dl.now
		if len(dl.kept.Items) > 0 {
			dl.noted()
		}
		if err := os.RemoveAll(dl.folderOf(item)); err != nil {
			dl.s.log.Warn("the folder of a video could not be removed", "err", err) // it goes with the job
		}
	}
	dl.now.Speed, dl.now.Left = 0, 0
	dl.live(dl.now)
	if dl.kept.Of == 1 {
		return last
	}
	if n := len(dl.now.Failed); n > 0 {
		return userr.New(http.StatusBadGateway, "{failed} of {n} videos did not load.", "The others are in the folder.").
			With("failed", strconv.Itoa(n)).With("n", strconv.Itoa(dl.kept.Of))
	}
	return nil
}

func (dl *download) folderOf(item *fetchItem) string {
	return filepath.Join(dl.dir, strconv.Itoa(item.N))
}

// takeBreak waits for as long as the user wants a break.
func (dl *download) takeBreak(ctx context.Context) error {
	for {
		on, next := jobs.Paused(ctx)
		if on != dl.kept.Paused {
			dl.kept.Paused = on
			dl.noted()
		}
		if !on {
			return nil
		}
		dl.now.Speed, dl.now.Left, dl.now.Wait = 0, 0, nil
		dl.live(dl.now)
		dl.steps("paused", -1)
		select {
		case <-next:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// nextItem is the next video whose time has come. When all have to wait, it
// waits for the first of them; nil: the user pressed a button, look again.
func (dl *download) nextItem(ctx context.Context) (*fetchItem, error) {
	now := time.Now()
	first := dl.kept.Items[0]
	for _, i := range dl.kept.Items {
		if !i.Next.After(now) {
			return i, nil
		}
		if i.Next.Before(first.Next) {
			first = i
		}
	}
	w := &fetchWait{Title: first.Title, Until: first.Next.Unix(), Msg: "Something went wrong.", Hint: "The log file has the details."}
	if first.why == nil { // of the last run of the program: try at once
		return first, nil
	}
	if ue, ok := userr.As(fileErr(first.why)); ok {
		w.Msg, w.Hint, w.Args = ue.Msg, ue.Hint, ue.Args
	}
	dl.now.N, dl.now.Title, dl.now.Speed, dl.now.Left, dl.now.Wait = first.N, first.Title, 0, 0, w
	dl.live(dl.now)
	step := "again"
	if first.Refused > 0 {
		step = "saveagain"
	}
	dl.steps(step, -1)
	_, next := jobs.Paused(ctx)
	timer := time.NewTimer(time.Until(first.Next))
	defer timer.Stop()
	select {
	case <-timer.C:
		return first, nil
	case <-next: // a break, or "try now"
		for _, i := range dl.kept.Items {
			i.Next = time.Time{}
		}
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// waits decides whether item is tried again after err, and when.
func (dl *download) waits(item *fetchItem, err error) bool {
	var l *tryLater
	if !errors.As(err, &l) {
		return false
	}
	var pause time.Duration
	if l.save {
		if item.Refused >= saveTries {
			return false
		}
		pause = saveWaits[min(item.Refused, len(saveWaits)-1)]
		item.Refused++
	} else {
		if item.Tries >= len(dl.s.fetchWaits) {
			return false
		}
		pause = dl.s.fetchWaits[item.Tries]
		item.Tries++
	}
	item.Next, item.why, item.Title = time.Now().Add(pause), l.error, dl.now.Title
	dl.s.log.Info("video: one more try after a pause", "pause", pause, "into the vault", l.save, "err", l.error)
	return true
}

// failed notes a video that did not load, for good.
func (dl *download) failed(item *fetchItem, err error) {
	v, site := item.wanted, item.URL
	if u, uerr := ytdlp.ParseURL(v.URL); uerr == nil {
		site = u.Hostname()
	}
	dl.s.log.Warn("video not loaded", "site", site, "err", err)
	v.Title, v.There, v.Size, v.Mode = dl.now.Title, "", 0, ""
	v.Other, v.In, v.Marks, v.Lines = false, "", "", 0
	if have := (*thereError)(nil); errors.As(err, &have) {
		v.There, v.Size = have.file.Name, have.file.Size
		if o := have.other; o != nil {
			v.Other, v.In, v.Marks, v.Lines = true, o.in, o.marks, o.lines
		}
	}
	login := ""
	if ytdlp.NeedsLogin(err) {
		login = ytdlp.SiteOf(site)
	}
	dl.now.Again = append(slices.Clone(dl.now.Again), v)
	if dl.kept.Of == 1 {
		dl.now.Login = login
		return
	}
	failed := fetchFailed{Title: dl.now.Title, Msg: "Something went wrong.", Hint: "The log file has the details.", Login: login}
	if ue, ok := userr.As(fileErr(err)); ok {
		failed.Msg, failed.Hint, failed.Args = ue.Msg, ue.Hint, ue.Args
	}
	dl.now.Failed = append(slices.Clone(dl.now.Failed), failed)
}

// one brings one video into the vault, from where it is.
func (dl *download) one(ctx context.Context, item *fetchItem) error {
	k := dl.kept
	me, ok := dl.who()
	if !ok || !me.sees(k.Vault, k.Folder) {
		return errNotShared()
	}
	d, err := dl.s.app.Drive(k.Vault)
	if err != nil { // after a restart a cloud or a stick may not be there yet
		if ue, ok := userr.As(err); ok && ue.Status == http.StatusNotFound {
			return err
		}
		return &tryLater{err, true}
	}
	if dl.films == nil && item.Mode == "" {
		dl.films = newVaultFilms(d, dl.s.nameRules(), func(p string) bool {
			me, ok := dl.who()
			return ok && me.sees(k.Vault, p)
		})
		go dl.films.read(ctx)
	}
	t := fetchTask{d: d, vault: k.Vault, films: dl.films, folder: k.Folder, quality: k.How.Quality}
	// Known before anything is loaded: the name the user chose, or the title
	// the look found.
	if item.Mode == "" && item.Loaded == "" && !item.Stream {
		if err := t.there(ctx, cmp.Or(item.Name, item.Title)); err != nil {
			if have := (*thereError)(nil); errors.As(err, &have) || ctx.Err() != nil {
				return err
			}
			return &tryLater{err, true} // the vault does not answer
		}
	}
	// Two load at a time, a third waits; a live stream does not count.
	dl.steps("queue", -1)
	on, next := jobs.Paused(ctx)
	if on {
		return errBreak
	}
	select {
	case dl.s.fetchSlot <- struct{}{}:
	case <-next:
		return errBreak
	case <-ctx.Done():
		return ctx.Err()
	}
	release := sync.OnceFunc(func() { <-dl.s.fetchSlot })
	defer release()
	if item.Loaded == "" {
		if err := dl.load(ctx, t, item, release); err != nil {
			return err
		}
	}
	if item.Ready == "" {
		if err := dl.check(ctx, item); err != nil {
			return err
		}
	}
	return dl.save(ctx, t, item)
}

// load loads the video of item into its folder. release gives the place of
// the two back.
func (dl *download) load(ctx context.Context, t fetchTask, item *fetchItem, release func()) error {
	s, v := dl.s, item.wanted
	work, err := s.newWork("fetch-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work) // ignore the error: emptied at the next start
	dir := dl.folderOf(item)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if item.Stream { // its recording ended with the program: what there is of it is kept
		ff, _ := s.ffmpeg.Path() // there, or nothing could be recorded
		file, err := ytdlp.Leftover(ctx, ytdlp.Page{FFmpeg: ff}, dir)
		if err != nil {
			return err
		}
		return dl.loaded(item, file)
	}
	said := cmp.Or(v.Name, v.Title)
	loading, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	looked := make(chan struct{}) // another version was looked for
	begun := v.Mode != "" || t.films == nil || ytdlp.IsSound(t.quality)
	if begun {
		close(looked)
	}
	// A break ends the loading; a live stream knows none, it would lose what
	// comes meanwhile.
	streams := make(chan struct{})
	go func() {
		for {
			on, next := jobs.Paused(loading)
			if on {
				stop(errBreak)
				return
			}
			select {
			case <-next:
			case <-streams:
				return
			case <-loading.Done():
				return
			}
		}
	}()
	roomSeen := false
	file, err := s.loadVideo(loading, dir, work, v, dl.kept.How, dl.steps, func(r ytdlp.Report) {
		if r.Live > 0 && !item.Stream {
			item.Stream = true
			close(streams)
			jobs.Hold(ctx, true) // a restart would end it
			dl.noted()
			release() // it takes hours, the other videos need not wait for it
		}
		if r.Title != "" && r.Title != said && v.Name == "" && v.Mode == "" && r.Live == 0 {
			said = r.Title // the site's own title, as the download begins
			if err, have := t.there(ctx, said), (*thereError)(nil); errors.As(err, &have) {
				stop(err)
			}
		}
		if !begun && r.Live == 0 && (r.Title != "" || r.Share >= 0) {
			begun = true
			title := said
			go func() {
				defer close(looked)
				if err := s.otherVersion(loading, t, title, r); err != nil {
					stop(err)
				}
			}()
		}
		if r.Total > 0 && !roomSeen {
			roomSeen = true
			go func() {
				if err := dl.room(loading, t, dir, r); err != nil {
					stop(err)
				}
			}()
		}
		item.Missing = max(item.Missing, r.Missing)
		dl.report(r)
	})
	jobs.Hold(ctx, false)
	if err == nil && begun {
		select {
		case <-looked:
		case <-time.After(versionsLast): // it is loaded, nobody waits long for a slow cloud
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	why, have := context.Cause(loading), (*thereError)(nil)
	switch {
	case why != nil && errors.As(why, &have):
		return why
	case err == nil:
		return dl.loaded(item, file)
	case why != nil: // a break, no room
		return why
	case ytdlp.OnTheWay(err):
		return &tryLater{err, false}
	}
	return err
}

// report shows how far the loading is.
func (dl *download) report(r ytdlp.Report) {
	if r.Title != "" {
		dl.now.Title = r.Title
	}
	dl.now.Speed, dl.now.Left = r.Speed, max(r.Left, 0)
	dl.now.Live, dl.now.Bytes = r.Live.Seconds(), r.Bytes
	dl.live(dl.now)
	dl.steps("load", r.Share)
}

// loaded notes that file, in the folder of the job, is the video.
func (dl *download) loaded(item *fetchItem, file string) error {
	rel, err := filepath.Rel(dl.dir, file)
	if err != nil {
		return err
	}
	item.Loaded = rel
	dl.noted()
	return nil
}

// size writes a number of bytes for the user ("12.3 GB").
func size(n int64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%d MB", max(n, 0)>>20)
}

// room is an error when the video of r surely does not fit. What a site says
// of the size is often an estimate, so a tenth is let pass.
func (dl *download) room(ctx context.Context, t fetchTask, dir string, r ytdlp.Report) error {
	need := r.Total / 10 * 9
	if du, err := diskusage.New(dir); err == nil {
		here, have := need+downloadRoom, int64(du.Available)+folderBytes(dir)
		if r.Pieces {
			here += need // put together into a second file
		}
		if have < here {
			return userr.New(http.StatusInsufficientStorage, "The disk of this computer has too little room for this video.",
				"It needs about {need} for the moment, {free} are free. Nothing was loaded.").
				With("need", size(here)).With("free", size(have))
		}
	}
	if free := dl.s.app.FreeNow(ctx, t.vault, t.d, t.folder); free >= 0 && free < need {
		return errVaultFull(r.Total, free)
	}
	return nil
}

func errVaultFull(need, free int64) error {
	return userr.New(http.StatusInsufficientStorage, "The vault has too little room for this video.",
		"It needs about {need}, {free} are free.").With("need", size(need)).With("free", size(free))
}

// folderBytes is the size of all files in dir.
func folderBytes(dir string) (n int64) {
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error { // ignore: a file may go in between
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// check looks at the loaded file, repairs it if need be, and gives it its
// name in the vault.
func (dl *download) check(ctx context.Context, item *fetchItem) error {
	file := filepath.Join(dl.dir, item.Loaded)
	least := leastOf(dl.kept.How.Quality)
	if item.Stream {
		least = 0 // ended by the user after a minute, it is still what the user wanted
	}
	name, info, err := checkVideo(file, item.Name, least)
	if err != nil {
		return err
	}
	dl.now.Speed, dl.now.Left = 0, 0
	dl.live(dl.now)
	if drive.KindOf(name) == "video" {
		dl.s.mendFilm(ctx, file, nil, false, func() { dl.steps("repair", -1) })
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if dl.kept.How.Clean && item.Name == "" {
		name = dl.s.cleanOf(ctx, file, name, info)
	}
	item.Ready = name
	dl.noted()
	return nil
}

// cleanOf is the clean name of a loaded file that would be called name.
func (s *Server) cleanOf(ctx context.Context, file, name string, info probe.Info) string {
	rules := s.nameRules()
	if !cleanname.IsVideo(name) {
		return cleanname.Plain(name, false, rules)
	}
	facts, ok := cleanname.FromProbe(info)
	if !ok {
		in, found, err := s.ffmpeg.Inspect(ctx, func() (io.ReadSeekCloser, error) { return os.Open(file) }, time.Now())
		if err == nil && found {
			facts = cleanname.Facts{Codec: in.Codec, Breite: in.Width, Hoehe: in.Height,
				HDRBekannt: in.HDRKnown, HDR: in.HDR, Behaelter: cleanname.Container(in.Format, name)}
		}
	}
	return cleanname.Video(name, facts, rules)
}

// save puts the video into the vault, and its subtitles beside it.
func (dl *download) save(ctx context.Context, t fetchTask, item *fetchItem) error {
	s, v := dl.s, item.wanted
	file := filepath.Join(dl.dir, item.Loaded)
	fi, err := os.Stat(file)
	if err != nil {
		return err // somebody emptied the folder
	}
	dl.now.Speed, dl.now.Left = 0, 0
	dl.live(dl.now)
	dl.steps("save", 0)
	if item.Saved == "" {
		if free := s.app.FreeNow(ctx, t.vault, t.d, t.folder); free >= 0 && free < fi.Size() {
			return &tryLater{errVaultFull(fi.Size(), free), true}
		}
		mode, target := drive.UploadKeep, path.Join(t.folder, item.Ready)
		switch {
		case v.Mode == "replace" && !v.Other && strings.EqualFold(item.Ready, v.There):
			mode = drive.UploadReplace
		case v.Mode == "" && !item.Stream: // what was recorded of a live stream is there only once
			if err := t.there(ctx, item.Ready); err != nil {
				return saveErr(ctx, err) // it came while this one was loading
			}
			mode = drive.UploadRefuse
		}
		saved, err := s.saveWorkAs(ctx, t.d, file, target, time.Now(), mode, dl.steps)
		if err != nil {
			return saveErr(ctx, err)
		}
		item.Saved, item.Refused = saved, 0
		dl.noted()
		if v.Mode == "replace" && mode != drive.UploadReplace {
			if err := t.dropOld(ctx, v); err != nil {
				return err
			}
		}
	}
	if err := dl.saveSubs(ctx, t, item, file); err != nil {
		return err
	}
	if dl.kept.How.Overview {
		s.sheetOfLoaded(ctx, t.d, t.vault, file, item.Saved, dl.steps)
	}
	return ctx.Err()
}

// saveErr sorts what kept a file out of the vault: most of it is worth
// another try, a name the vault does not take is not.
func saveErr(ctx context.Context, err error) error {
	have := (*thereError)(nil)
	if ctx.Err() != nil || errors.As(err, &have) || errors.Is(err, drive.ErrExists) || errors.Is(err, drive.ErrBadName) || errors.Is(err, drive.ErrProtected) {
		return err
	}
	return &tryLater{err, true}
}

// dropOld deletes the video that v replaces, now that the new one is in the
// folder, and only when it still is what the user was asked about.
func (t fetchTask) dropOld(ctx context.Context, v wanted) error {
	if v.Other {
		return t.dropOther(ctx, v)
	}
	// It has another ending than the new one.
	files, err := t.d.FilesIn(ctx, t.folder)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(files, func(f drive.NamedFile) bool { return f.Name == v.There }) {
		return nil
	}
	return t.d.Delete(ctx, []string{path.Join(t.folder, v.There)}, &drive.Progress{})
}

// saveSubs puts the subtitles of item beside its video, under its name.
func (dl *download) saveSubs(ctx context.Context, t fetchTask, item *fetchItem, file string) error {
	if dl.kept.How.Subs == "" || item.Stream || ytdlp.IsSound(t.quality) || strings.HasPrefix(filepath.ToSlash(item.Loaded), strconv.Itoa(item.N)+"/direct/") {
		return nil
	}
	subs := ytdlp.SubsOf(file)
	if len(subs) == 0 && !item.Subs {
		dl.now.NoSubs = append(slices.Clone(dl.now.NoSubs), dl.now.Title)
		return nil
	}
	item.Subs = true
	dl.noted()
	had := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	is := strings.TrimSuffix(item.Saved, path.Ext(item.Saved))
	for _, sub := range subs {
		target := is + strings.TrimPrefix(filepath.Base(sub), had)
		if _, err := dl.s.saveWorkAs(ctx, t.d, sub, target, time.Now(), drive.UploadKeep, dl.steps); err != nil {
			return saveErr(ctx, err)
		}
		if err := os.Remove(sub); err != nil { // so another try does not bring it again
			return err
		}
	}
	return nil
}
