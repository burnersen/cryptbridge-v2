// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package server

// Loading a video from the internet into a folder of a vault, as in
// vault-player: a video file straight away, the page of a video portal
// with yt-dlp (package ytdlp: the newest release, only with its valid
// signature). The job loads into the work folder, checks the file (a real
// video of 5 MB or more) and only then puts it into the vault. Whatever
// goes wrong, nothing is left behind. It goes on with the page closed.
// The portal logins (cookies) come from the keyring, as a file of this
// one job. Before loading, the page can ask what is at an address
// (apiFetchLook): title, length, size and the qualities to choose from, or
// the videos of a playlist; and whether a video really loads
// (apiFetchCheck). When the connection fails, a video is tried again after
// a pause (fetchVideo).

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/burnersen/cryptbridge-v2/internal/drive"
	"github.com/burnersen/cryptbridge-v2/internal/jobs"
	"github.com/burnersen/cryptbridge-v2/internal/probe"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
	"github.com/burnersen/cryptbridge-v2/internal/ytdlp"
)

// fetchMin: a smaller download did not work (an error page, a teaser).
const fetchMin = 5 << 20

func (s *Server) apiYtDlp(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.ytdlp.Info())
}

// wanted is one video of a request: its address, which one of the page it
// is (ytdlp.Page.Item), the title the look found and a name of the user's.
type wanted struct {
	URL   string `json:"url"`
	Item  int    `json:"item"`
	Title string `json:"title"`
	Name  string `json:"name"`
	// There is the file of this name the folder has already, and Size how
	// large it is: such a video is not loaded, the page asks what to do. Mode
	// is the answer: "keep" both (this one gets a number), or "replace" There
	// once this one is loaded whole.
	There string `json:"there,omitempty"`
	Size  int64  `json:"size,omitempty"`
	Mode  string `json:"mode,omitempty"`
	// Other: There is another version of this film (versions.go), in the
	// folder In of the vault; Marks says what is inside ("720p h264"), and
	// Lines how high the picture of the new one is.
	Other bool   `json:"other,omitempty"`
	In    string `json:"in,omitempty"`
	Marks string `json:"marks,omitempty"`
	Lines int    `json:"lines,omitempty"`
}

// thereError: a video was not loaded because the folder has one of its name
// already (the user's wish: no "Name (2)" nobody asked for).
type thereError struct {
	file  drive.NamedFile
	other *otherFilm // nil: a file of the same name
}

func (e *thereError) Error() string { return "a video of this name is there" }

// sameTitle says whether a file is called title, whatever its ending is.
// Signs do not count: a file name cannot hold all of them.
func sameTitle(file, title string) bool {
	plain := func(s string) string {
		if ytdlp.MediaName(s) {
			s = strings.TrimSuffix(s, path.Ext(s))
		}
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, s)
	}
	want := plain(title)
	return want != "" && ytdlp.MediaName(file) && plain(file) == want
}

// there looks for a video called title in the folder of t.
func (t fetchTask) there(ctx context.Context, title string) error {
	files, err := t.d.FilesIn(ctx, t.folder)
	if err != nil {
		return err
	}
	for _, f := range files {
		if sameTitle(f.Name, title) {
			return userr.Wrap(&thereError{file: f}, http.StatusConflict, "The folder already has a video of this name.", "It was not loaded again, and nothing was changed. You choose what happens.")
		}
	}
	return nil
}

// fetchTask is what a job loads.
type fetchTask struct {
	d       *drive.Drive
	vault   string
	films   *vaultFilms // for other versions; nil: not looked for
	folder  string
	quality string
	videos  []wanted
}

// fetchLive is what the page shows of the job beside its step.
type fetchLive struct {
	Title  string        `json:"title,omitempty"` // of the video now
	N      int           `json:"n"`               // which one, from 1
	Of     int           `json:"of"`
	Speed  float64       `json:"speed,omitempty"` // bytes a second
	Left   float64       `json:"left,omitempty"`  // seconds
	Live   float64       `json:"live,omitempty"`  // seconds a live stream is recorded; "end it" goes to /api/jobs/finish
	Bytes  int64         `json:"bytes,omitempty"` // of it so far
	Failed []fetchFailed `json:"failed,omitempty"`
	Gaps   []fetchGap    `json:"gaps,omitempty"`
	// Again are the videos that did not load, as the request named them, and
	// Quality its quality: the page can send them once more.
	Again   []wanted `json:"again,omitempty"`
	Quality string   `json:"quality,omitempty"`
}

// fetchGap is a video that was loaded without parts the site does not have.
type fetchGap struct {
	Title string `json:"title"`
	Parts int    `json:"parts"`
}

// fetchFailed is a video of several that did not load.
type fetchFailed struct {
	Title string            `json:"title"`
	Msg   string            `json:"msg"`
	Hint  string            `json:"hint"`
	Args  map[string]string `json:"args,omitempty"`
}

// apiFetch starts the job: POST /api/files/fetch {vault, path, quality,
// videos: [{url, item, title, name}]}; path is the folder the videos go
// into. One video may also come as {url, name} (a page cached before 0.43).
func (s *Server) apiFetch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault   string   `json:"vault"`
		Path    string   `json:"path"`
		Quality string   `json:"quality"`
		Videos  []wanted `json:"videos"`
		URL     string   `json:"url"`
		Name    string   `json:"name"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if len(req.Videos) == 0 {
		req.Videos = []wanted{{URL: req.URL, Name: req.Name}}
	}
	folder, err := drive.Clean(req.Path)
	if err != nil || !ytdlp.ValidQuality(req.Quality) || len(req.Videos) > ytdlp.ListMax {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	who := whoOf(r)
	if !who.sees(req.Vault, folder) {
		s.fail(w, r, errNotShared())
		return
	}
	checked := map[string]bool{} // the hosts, each looked up once
	for i := range req.Videos {
		v := &req.Videos[i]
		v.URL, v.Name, v.Title = strings.TrimSpace(v.URL), strings.TrimSpace(v.Name), strings.TrimSpace(v.Title)
		if v.Name != "" && !drive.ValidName(v.Name) {
			s.fail(w, r, userr.New(http.StatusBadRequest, "This file name cannot be used.", "Leave it empty, or choose a name without / \\ : * ? \" < > |."))
			return
		}
		if v.Mode != "" && v.Mode != "keep" && (v.Mode != "replace" || !drive.ValidName(v.There) || !ytdlp.MediaName(v.There)) {
			s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
			return
		}
		if v.Other && v.Mode == "replace" { // it deletes this file, once the new one is there
			if v.In, err = drive.Clean(v.In); err != nil || !who.sees(req.Vault, path.Join(v.In, v.There)) {
				s.fail(w, r, errNotShared())
				return
			}
		}
		u, err := ytdlp.ParseURL(v.URL)
		if err == nil && !checked[u.Hostname()] {
			_, err = ytdlp.PublicURL(r.Context(), v.URL)
			checked[u.Hostname()] = true
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if v.Title == "" {
			v.Title = u.Hostname()
		}
	}
	d, err := s.app.Drive(req.Vault)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if folder != "" {
		if e, err := d.Stat(folder); err != nil || !e.Dir {
			s.fail(w, r, userr.New(http.StatusNotFound, "The folder is not there any more.", "Reload the page."))
			return
		}
	}
	task := fetchTask{d: d, vault: req.Vault, folder: folder, quality: req.Quality, videos: req.Videos}
	if slices.ContainsFunc(req.Videos, func(v wanted) bool { return v.Mode == "" }) {
		task.films = newVaultFilms(d, s.nameRules(), func(p string) bool { return who.sees(req.Vault, p) })
	}
	info := jobOf(r, jobs.Job{Kind: "fetch", Vault: req.Vault, Dir: folder, Count: len(req.Videos), Title: req.Videos[0].Title})
	id := s.jobs.StartLive(info, func(ctx context.Context, _ *drive.Progress, steps jobs.Steps, live jobs.Live) error {
		return s.fetchJob(ctx, task, steps, live)
	})
	writeJSON(w, map[string]string{"job": id})
}

// fetchJob loads the videos of one request one after the other. A single
// one fails with its own reason; of several the others go on, and the page
// lists what did not load.
func (s *Server) fetchJob(ctx context.Context, t fetchTask, steps jobs.Steps, live jobs.Live) error {
	if t.films != nil {
		go t.films.read(ctx)
	}
	now := fetchLive{Of: len(t.videos), Quality: t.quality}
	for i, v := range t.videos {
		now.N, now.Title, now.Speed, now.Left = i+1, v.Title, 0, 0
		live(now)
		missing := 0
		err := s.fetchVideo(ctx, t, v, steps, func(r ytdlp.Report) {
			if r.Title != "" {
				now.Title = r.Title
			}
			now.Speed, now.Left = r.Speed, max(r.Left, 0)
			now.Live, now.Bytes = r.Live.Seconds(), r.Bytes
			missing = max(missing, r.Missing)
			live(now)
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			if missing > 0 {
				now.Gaps = append(slices.Clone(now.Gaps), fetchGap{Title: now.Title, Parts: missing})
			}
			continue
		}
		site := v.URL
		if u, uerr := ytdlp.ParseURL(v.URL); uerr == nil {
			site = u.Hostname()
		}
		s.log.Warn("video not loaded", "site", site, "err", err)
		v.Title, v.There, v.Size, v.Mode = now.Title, "", 0, ""
		v.Other, v.In, v.Marks, v.Lines = false, "", "", 0
		if have := (*thereError)(nil); errors.As(err, &have) {
			v.There, v.Size = have.file.Name, have.file.Size
			if o := have.other; o != nil {
				v.Other, v.In, v.Marks, v.Lines = true, o.in, o.marks, o.lines
			}
		}
		now.Again = append(slices.Clone(now.Again), v)
		if len(t.videos) == 1 {
			live(now)
			return err
		}
		failed := fetchFailed{Title: now.Title, Msg: "Something went wrong.", Hint: "The log file has the details."}
		if ue, ok := userr.As(fileErr(err)); ok {
			failed.Msg, failed.Hint, failed.Args = ue.Msg, ue.Hint, ue.Args
		}
		now.Failed = append(slices.Clone(now.Failed), failed)
	}
	now.Speed, now.Left = 0, 0
	live(now)
	if n := len(now.Failed); n > 0 {
		return userr.New(http.StatusBadGateway, "{failed} of {n} videos did not load.", "The others are in the folder.").
			With("failed", strconv.Itoa(n)).With("n", strconv.Itoa(len(t.videos)))
	}
	return nil
}

// fetchVideo loads one video and puts it into the vault. After trouble with
// the connection it waits and tries again; the others go on meanwhile.
func (s *Server) fetchVideo(ctx context.Context, t fetchTask, v wanted, steps jobs.Steps, report ytdlp.Progress) error {
	for try := 0; ; try++ {
		err := s.fetchOnce(ctx, t, v, steps, report)
		if err == nil || ctx.Err() != nil || try >= len(s.fetchWaits) || !ytdlp.OnTheWay(err) {
			return err
		}
		s.log.Info("video: the connection failed, one more try after a pause", "pause", s.fetchWaits[try], "err", err)
		report(ytdlp.Report{Left: -1})
		steps("again", -1)
		select {
		case <-time.After(s.fetchWaits[try]):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// fetchOnce is one try of fetchVideo. Two load at a time, a third waits; a
// live stream does not count.
func (s *Server) fetchOnce(ctx context.Context, t fetchTask, v wanted, steps jobs.Steps, report ytdlp.Progress) error {
	// Known before anything is loaded: the name the user chose, or the title
	// the look found.
	said := cmp.Or(v.Name, v.Title)
	if v.Mode == "" {
		if err := t.there(ctx, said); err != nil {
			return err
		}
	}
	steps("queue", -1)
	select {
	case s.fetchSlot <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	release := sync.OnceFunc(func() { <-s.fetchSlot })
	defer release()
	work, err := s.newWork("fetch-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work) // ignore the error: emptied at the next start
	least := int64(fetchMin)
	loading, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	looked := make(chan struct{}) // another version was looked for
	look := func(r ytdlp.Report) {
		title := said
		go func() {
			defer close(looked)
			if err := s.otherVersion(loading, t, title, r); err != nil {
				stop(err)
			}
		}()
	}
	begun := v.Mode != "" || t.films == nil
	if begun {
		close(looked)
	}
	file, err := s.loadVideo(loading, work, v, t.quality, steps, func(r ytdlp.Report) {
		if r.Live > 0 {
			least = 0 // ended by the user after a minute, it is still what the user wanted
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
			look(r)
		}
		steps("load", r.Share)
		report(r)
	})
	if err == nil && begun {
		select {
		case <-looked:
		case <-time.After(versionsLast): // it is loaded, nobody waits long for a slow cloud
		}
	}
	if err, have := context.Cause(loading), (*thereError)(nil); ctx.Err() == nil && errors.As(err, &have) {
		return err
	}
	if err != nil {
		return err
	}
	name, err := checkVideo(file, v.Name, least)
	if err != nil {
		return err
	}
	report(ytdlp.Report{Left: -1})
	s.mendFilm(ctx, file, nil, false, func() { steps("repair", -1) })
	if ctx.Err() != nil {
		return ctx.Err()
	}
	steps("save", 0)
	mode, target := drive.UploadKeep, path.Join(t.folder, name)
	switch {
	case v.Mode == "replace" && !v.Other && strings.EqualFold(name, v.There):
		mode = drive.UploadReplace
	case v.Mode == "" && least > 0: // what was recorded of a live stream is there only once
		if err := t.there(ctx, name); err != nil {
			return err // it came while this one was loading
		}
		mode = drive.UploadRefuse
	}
	if _, err = s.saveWorkAs(ctx, t.d, file, target, time.Now(), mode, steps); err != nil || v.Mode != "replace" || mode == drive.UploadReplace {
		return err
	}
	if v.Other {
		return t.dropOther(ctx, v)
	}
	// The old one has another ending. It goes only now that the new one is
	// in the folder, and only when it still is what the user was asked about.
	files, err := t.d.FilesIn(ctx, t.folder)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(files, func(f drive.NamedFile) bool { return f.Name == v.There }) {
		return nil
	}
	return t.d.Delete(ctx, []string{path.Join(t.folder, v.There)}, &drive.Progress{})
}

// loadVideo loads the video into work and gives the file.
func (s *Server) loadVideo(ctx context.Context, work string, v wanted, quality string, steps jobs.Steps, report ytdlp.Progress) (string, error) {
	u, err := ytdlp.PublicURL(ctx, v.URL)
	if err != nil {
		return "", err
	}
	direct := filepath.Join(work, "direct")
	if err := os.Mkdir(direct, 0o700); err != nil {
		return "", err
	}
	cookies := s.app.CookieFile()
	steps("load", -1)
	if v.Item == 0 {
		file, err := ytdlp.Direct(ctx, u, cookies, s.app.LoginAgent(u.Hostname()), direct, report)
		if err != nil || file != "" {
			return file, err
		}
	}
	// A web page: one for yt-dlp.
	page, err := s.portalPage(ctx, work, u, cookies, steps)
	if err != nil {
		return "", err
	}
	page.Item, page.Quality, page.Finish = v.Item, quality, jobs.Finishing(ctx)
	// FFmpeg joins the picture and the sound of a portal's video.
	ff, ok := s.ffmpeg.Path()
	if !ok && s.ffmpeg.Info().Available {
		steps("download", 0)
		ff, err = s.ffmpeg.Install(ctx, func(done, total int64) { steps("download", float64(done)/float64(total)) })
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", userr.Wrap(err, http.StatusBadGateway, "FFmpeg could not be downloaded.", "Check the internet connection and try again. The log has the details.")
		}
	}
	page.FFmpeg = ff
	steps("load", -1)
	return ytdlp.Portal(ctx, page, work, report)
}

// portalPage makes everything ready that yt-dlp needs for the page u:
// yt-dlp itself, Deno where the site needs it, the cookies as a file in work.
func (s *Server) portalPage(ctx context.Context, work string, u *url.URL, cookies string, steps jobs.Steps) (ytdlp.Page, error) {
	page := ytdlp.Page{URL: u.String(), Another: func(way string, err error) {
		s.log.Info("video: one more try", "site", u.Hostname(), "way", way, "err", err)
	}}
	if !s.ytdlp.Info().Available {
		return page, userr.New(http.StatusUnprocessableEntity, "The address is a web page, not a video file.", "Pages of video portals need yt-dlp, which has no program for this computer.")
	}
	steps("tool", -1)
	var err error
	page.Exe, err = s.ytdlp.Ready(ctx, func(done, total int64) { steps("tool", float64(done)/float64(total)) })
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return page, ctx.Err()
		case errors.Is(err, ytdlp.ErrSignature):
			return page, userr.Wrap(err, http.StatusBadGateway, "yt-dlp was not installed: its signature is not valid.", "Nothing was changed. Try again later; if this stays, please report it.")
		}
		return page, userr.Wrap(err, http.StatusBadGateway, "yt-dlp could not be downloaded.", "Check the internet connection and try again. The log has the details.")
	}
	page.Deno, err = s.deno.For(ctx, u, func(done, total int64) { steps("tool", float64(done)/float64(total)) })
	if ctx.Err() != nil {
		return page, ctx.Err()
	}
	if err != nil { // yt-dlp tries without it, as before 0.43
		s.log.Warn("Deno could not be installed, yt-dlp goes on without it", "err", err)
	}
	if page.Plugins, err = s.reader.Ready(); err != nil { // the sites yt-dlp knows do not need it
		s.log.Warn("yt-dlp goes on without the closer look at pages", "err", err)
	}
	page.Agent = s.app.LoginAgent(u.Hostname())
	if cookies != "" {
		page.Cookies = filepath.Join(work, "cookies.txt")
		if err := os.WriteFile(page.Cookies, []byte(cookies), 0o600); err != nil {
			return page, err
		}
	}
	return page, nil
}

// apiFetchLook says which videos are at an address, before anything is
// loaded: POST /api/files/fetch/look {url, quality, list}. list: the whole
// list when the address names a video and its list.
func (s *Server) apiFetchLook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL     string `json:"url"`
		Quality string `json:"quality"`
		List    bool   `json:"list"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if !ytdlp.ValidQuality(req.Quality) {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	ctx := r.Context()
	select { // a look is quick; many at once would make a site refuse us
	case s.lookSlot <- struct{}{}:
		defer func() { <-s.lookSlot }()
	case <-ctx.Done():
		return
	}
	found, err := s.lookAt(ctx, strings.TrimSpace(req.URL), req.Quality, req.List)
	if ctx.Err() != nil {
		return // the page does not wait any more
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, found)
}

func (s *Server) lookAt(ctx context.Context, address, quality string, list bool) (*ytdlp.Found, error) {
	u, err := ytdlp.PublicURL(ctx, address)
	if err != nil {
		return nil, err
	}
	cookies := s.app.CookieFile()
	if found, err := ytdlp.LookDirect(ctx, u, cookies, s.app.LoginAgent(u.Hostname())); err != nil || found != nil {
		return found, err
	}
	work, err := s.newWork("look-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work) // ignore the error: emptied at the next start
	page, err := s.portalPage(ctx, work, u, cookies, func(string, float64) {})
	if err != nil {
		return nil, err
	}
	page.Quality = quality
	return ytdlp.Look(ctx, page, work, list)
}

// checkTime: a site that needs longer for the first part of a video is
// neither a yes nor a no.
const checkTime = 45 * time.Second

// fetchCheck is the answer of a check.
type fetchCheck struct {
	State string            `json:"state"` // yes, no or maybe
	Msg   string            `json:"msg,omitempty"`
	Hint  string            `json:"hint,omitempty"`
	Args  map[string]string `json:"args,omitempty"`
}

// apiFetchCheck says whether the video of a page really loads: POST
// /api/files/fetch/check {url, item, quality}. It begins like the download
// and stops after the first part; nothing of it is kept.
func (s *Server) apiFetchCheck(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL     string `json:"url"`
		Item    int    `json:"item"`
		Quality string `json:"quality"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if !ytdlp.ValidQuality(req.Quality) || req.Item < 0 {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	ctx := r.Context()
	select { // one at a time, and never in the way of a look
	case s.checkSlot <- struct{}{}:
		defer func() { <-s.checkSlot }()
	case <-ctx.Done():
		return
	}
	limited, cancel := context.WithTimeout(ctx, checkTime)
	defer cancel()
	err := s.checkLoads(limited, strings.TrimSpace(req.URL), req.Item, req.Quality)
	if err != nil && limited.Err() != nil {
		err = userr.Wrap(limited.Err(), http.StatusGatewayTimeout, "The site is slow to answer.", "You can load the video all the same.")
	}
	answer := fetchCheck{State: "yes"}
	switch ue, ok := userr.As(err); {
	case ctx.Err() != nil:
		return // the page does not wait any more
	case err == nil:
	case ok:
		answer = fetchCheck{State: "no", Msg: ue.Msg, Hint: ue.Hint, Args: ue.Args}
		if errors.Is(err, context.DeadlineExceeded) || ytdlp.OnTheWay(err) {
			answer.State = "maybe"
		}
	default:
		s.fail(w, r, err)
		return
	}
	writeJSON(w, answer)
}

func (s *Server) checkLoads(ctx context.Context, address string, item int, quality string) error {
	u, err := ytdlp.PublicURL(ctx, address)
	if err != nil {
		return err
	}
	work, err := s.newWork("look-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work) // ignore the error: emptied at the next start
	page, err := s.portalPage(ctx, work, u, s.app.CookieFile(), func(string, float64) {})
	if err != nil {
		return err
	}
	page.Item, page.Quality = item, quality
	page.FFmpeg, _ = s.ffmpeg.Path() // not there yet: the first part comes without it as well
	file, err := ytdlp.Check(ctx, page, work)
	if err == nil && file != "" { // a short one, complete already
		_, err = checkVideo(file, "", fetchMin)
	}
	return err
}

// containerExt: the ending of a file by what is inside.
var containerExt = map[string]string{"mp4": ".mp4", "mov": ".mov", "matroska": ".mkv", "webm": ".webm"}

// checkVideo lets only a real video (or song) of least bytes through and
// gives the name it gets in the vault: wanted, or else the name of file.
func checkVideo(file, wanted string, least int64) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close() // read only
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	if fi.Size() < least {
		return "", userr.New(http.StatusUnprocessableEntity, "The download is smaller than 5 MB, so it did not work.", "Nothing was kept. If the video only plays when logged in, save the cookies of the site under Menu > Portal logins.")
	}
	base := filepath.Base(file)
	info, err := probe.File(f, fi.Size(), base)
	known := err == nil && info.Known
	media := false
	for _, st := range info.Streams {
		media = media || st.Type == "video" || st.Type == "audio"
	}
	if (known && !media) || (!known && !ytdlp.MediaName(base)) {
		return "", userr.New(http.StatusUnprocessableEntity, "The download is no video.", "Nothing was kept. Check the address in your browser.")
	}
	ext := strings.ToLower(path.Ext(base))
	if !ytdlp.MediaName(base) {
		ext = containerExt[info.Container]
		base += ext
	}
	name := base
	if wanted != "" {
		name = wanted
		if !ytdlp.MediaName(name) {
			name += ext
		}
	}
	if !drive.ValidName(name) {
		name = "video" + ext
	}
	return name, nil
}

// The portal logins, for the owner and, since 0.50 (the user's wish), the
// administrators, whose downloads use them anyway: GET /api/logins, POST
// /api/logins {text}, POST /api/logins/delete {site}. The cookies
// themselves never go back to the page.
func (s *Server) apiLogins(w http.ResponseWriter, r *http.Request) {
	list, err := s.app.Logins()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]any{"logins": list, "ytdlp": s.ytdlp.Info()})
}

func (s *Server) apiSaveLogins(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	// A cookies.txt can be larger than the other JSON actions.
	if err := json.NewDecoder(io.LimitReader(r.Body, 3*ytdlp.CookiesMax)).Decode(&req); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	sites, err := s.app.SaveLogins(req.Text)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.Info("portal logins saved", "sites", len(sites), "by", whoOf(r).account.Name)
	writeJSON(w, map[string]any{"sites": sites})
}

func (s *Server) apiDeleteLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Site string `json:"site"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.app.DeleteLogin(req.Site); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
