// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Loading a video from the internet into a folder of a vault, as in
// vault-player: a video file straight away, the page of a video portal
// with yt-dlp (package ytdlp: the newest release, only with its valid
// signature). The job itself, with its breaks and tries, is in downloads.go.
// The portal logins (cookies) come from the keyring, as a file of this
// one job, and from Firefox when the user allowed it. Before loading, the page can ask what is at an address
// (apiFetchLook): title, length, size and the qualities to choose from, or
// the videos of a playlist; and whether a video really loads
// (apiFetchCheck).

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/jobs"
	"github.com/burnersen/CryptCentral/internal/probe"
	"github.com/burnersen/CryptCentral/internal/ramdir"
	"github.com/burnersen/CryptCentral/internal/userr"
	"github.com/burnersen/CryptCentral/internal/ytdlp"
)

// A smaller download did not work (an error page, a teaser). Until 0.52 it
// was 5 MB, too much for a short clip of YouTube or Instagram.
const (
	fetchMin      = 1 << 20
	fetchMinSound = 100 << 10
)

func leastOf(quality string) int64 {
	if ytdlp.IsSound(quality) {
		return fetchMinSound
	}
	return fetchMin
}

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

// there looks for a video called title in the folder of t; when only the
// sound is wanted, for a song.
func (t fetchTask) there(ctx context.Context, title string) error {
	files, err := t.d.FilesIn(ctx, t.folder)
	if err != nil {
		return err
	}
	for _, f := range files {
		if sameTitle(f.Name, title) && (drive.KindOf(f.Name) == "audio") == ytdlp.IsSound(t.quality) {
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
	Again []wanted `json:"again,omitempty"`
	fetchHow
	// Login is the site that wanted a login (of a single video; of several it
	// stands with each).
	Login string `json:"login,omitempty"`
	// NoSubs are the videos that have no subtitles in the wanted languages.
	NoSubs []string `json:"noSubs,omitempty"`
	// Wait: nothing can be done before this.
	Wait *fetchWait `json:"wait,omitempty"`
}

// fetchHow is how the videos of a request are loaded.
type fetchHow struct {
	Quality  string `json:"quality,omitempty"`
	Clean    bool   `json:"clean,omitempty"` // give them clean names (package cleanname)
	Subs     string `json:"subs,omitempty"`  // ytdlp.Page.Subs
	AutoSubs bool   `json:"autoSubs,omitempty"`
	Overview bool   `json:"overview,omitempty"` // make the overview of each film (overview.go)
}

// fetchWait is why a job waits, and until when.
type fetchWait struct {
	Title string            `json:"title"`
	Until int64             `json:"until"` // Unix seconds
	Msg   string            `json:"msg"`
	Hint  string            `json:"hint"`
	Args  map[string]string `json:"args,omitempty"`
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
	Login string            `json:"login,omitempty"` // the site that wants one
}

// apiFetch starts the job: POST /api/files/fetch {vault, path, quality, clean,
// subs, autoSubs, videos: [{url, item, title, name}]}; path is the folder the videos go
// into. One video may also come as {url, name} (a page cached before 0.43).
func (s *Server) apiFetch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
		fetchHow
		Videos []wanted `json:"videos"`
		URL    string   `json:"url"`
		Name   string   `json:"name"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	if len(req.Videos) == 0 {
		req.Videos = []wanted{{URL: req.URL, Name: req.Name}}
	}
	folder, err := drive.Clean(req.Path)
	if err != nil || !ytdlp.ValidQuality(req.Quality) || !ytdlp.ValidSubs(req.Subs) || len(req.Videos) > ytdlp.ListMax {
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
	keep := &keptFetch{Vault: req.Vault, Folder: folder, How: req.fetchHow, Of: len(req.Videos)}
	if !who.owner {
		keep.Owner, keep.By = who.account.ID, who.account.Name
	}
	for i, v := range req.Videos {
		keep.Items = append(keep.Items, &fetchItem{wanted: v, N: i + 1})
	}
	id, err := s.startDownload(keep)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, map[string]string{"job": id})
}

// loadVideo loads the video into dir and gives the file; what an earlier try
// left there is gone on with. work is for what may not stay: the logins.
func (s *Server) loadVideo(ctx context.Context, dir, work string, v wanted, how fetchHow, steps jobs.Steps, report ytdlp.Progress) (string, error) {
	u, err := ytdlp.PublicURL(ctx, v.URL)
	if err != nil {
		return "", err
	}
	direct := filepath.Join(dir, "direct")
	cookies := s.app.CookieFile()
	steps("load", -1)
	if v.Item == 0 && (!ytdlp.IsSound(how.Quality) || drive.KindOf(u.Path) == "audio") {
		file, err := ytdlp.Direct(ctx, u, cookies, s.app.LoginAgent(u.Hostname()), direct, report)
		if err != nil || file != "" {
			return file, err
		}
	}
	// A web page: one for yt-dlp.
	page, err := s.portalPage(ctx, work, u, steps)
	if err != nil {
		return "", err
	}
	page.Item, page.Quality, page.Finish = v.Item, how.Quality, jobs.Finishing(ctx)
	page.Subs, page.AutoSubs = how.Subs, how.AutoSubs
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
	return ytdlp.Portal(ctx, page, dir, report)
}

// portalPage makes everything ready that yt-dlp needs for the page u:
// yt-dlp itself, Deno where the site needs it, the logins as files in work.
func (s *Server) portalPage(ctx context.Context, work string, u *url.URL, steps jobs.Steps) (ytdlp.Page, error) {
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
	logins, err := s.loginsFor(work, u.Hostname())
	if err == nil && len(logins) > 0 {
		page.Login, page.More = logins[0], logins[1:]
	}
	return page, err
}

// loginDirs are the folders for the logins of one run of yt-dlp, which takes
// them only as plain files: in memory where there is such a folder, or when
// that is full in work. dropWork removes both.
func (s *Server) loginDirs(work string) []string {
	if ram := ramdir.RamFolder("cryptcentral", s.opt.DataDir); ram != "" {
		s.oldLogins.Do(func() { ramdir.EmptyFolder(ram) }) // what a crash left
		dir := filepath.Join(ram, filepath.Base(work))
		if err := os.MkdirAll(dir, 0o700); err == nil {
			return []string{dir, work}
		}
	}
	return []string{work}
}

// dropWork removes the folder of newWork and its logins in memory.
func (s *Server) dropWork(work string) {
	_ = os.RemoveAll(work) // ignore: emptied at the next start
	if ram := ramdir.RamFolder("cryptcentral", s.opt.DataDir); ram != "" {
		_ = os.RemoveAll(filepath.Join(ram, filepath.Base(work))) // ignore: in memory only
	}
}

// loginsFor are the logins for the site of host, in the order they are
// tried: the kept cookies when there are some of this site, else Firefox's
// (when the user allowed them) first.
func (s *Server) loginsFor(work, host string) (list []ytdlp.Login, err error) {
	dirs := s.loginDirs(work)
	if cookies := s.app.CookieFile(); cookies != "" { // all of them: a player can come from another site
		l := ytdlp.Login{Agent: s.app.LoginAgent(host)}
		for _, dir := range dirs {
			l.Cookies = filepath.Join(dir, "cookies.txt")
			if err = os.WriteFile(l.Cookies, []byte(cookies), 0o600); err == nil {
				break
			}
		}
		if err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	s.mu.Lock()
	firefox := s.prefs.FirefoxLogins
	s.mu.Unlock()
	if !firefox {
		return list, nil
	}
	var l ytdlp.Login
	for _, dir := range dirs {
		if l, err = ytdlp.FirefoxLogin(filepath.Join(dir, "firefox")); err != nil || l.Browser != "firefox" {
			break // a copy was made, or there is no Firefox
		}
	}
	if err != nil {
		s.log.Warn("the logins of Firefox cannot be used", "err", err)
		return list, nil
	}
	if s.app.HasLogin(host) {
		return append(list, l), nil
	}
	return append([]ytdlp.Login{l}, list...), nil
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
	defer s.dropWork(work)
	page, err := s.portalPage(ctx, work, u, func(string, float64) {})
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
	defer s.dropWork(work)
	page, err := s.portalPage(ctx, work, u, func(string, float64) {})
	if err != nil {
		return err
	}
	page.Item, page.Quality = item, quality
	page.FFmpeg, _ = s.ffmpeg.Path() // not there yet: the first part comes without it as well
	file, err := ytdlp.Check(ctx, page, work)
	if err == nil && file != "" { // a short one, complete already
		_, _, err = checkVideo(file, "", leastOf(quality))
	}
	return err
}

// containerExt: the ending of a file by what is inside.
var containerExt = map[string]string{"mp4": ".mp4", "mov": ".mov", "matroska": ".mkv", "webm": ".webm"}

// checkVideo lets only a real video (or song) of least bytes through and
// gives the name it gets in the vault (wanted, or else the name of file) and
// what its headers say.
func checkVideo(file, wanted string, least int64) (string, probe.Info, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", probe.Info{}, err
	}
	defer f.Close() // read only
	fi, err := f.Stat()
	if err != nil {
		return "", probe.Info{}, err
	}
	if fi.Size() < least {
		return "", probe.Info{}, userr.New(http.StatusUnprocessableEntity, "The download is so small that it cannot be the video.", "Nothing was kept. If the video only plays when logged in, save the cookies of the site under Menu > Portal logins.")
	}
	base := filepath.Base(file)
	info, err := probe.File(f, fi.Size(), base)
	known := err == nil && info.Known
	media := false
	for _, st := range info.Streams {
		media = media || st.Type == "video" || st.Type == "audio"
	}
	if (known && !media) || (!known && !ytdlp.MediaName(base)) {
		return "", probe.Info{}, userr.New(http.StatusUnprocessableEntity, "The download is no video.", "Nothing was kept. Check the address in your browser.")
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
	return name, info, nil
}

// The portal logins, for the owner and, since 0.50 (the user's wish), the
// administrators, whose downloads use them anyway: GET /api/logins, POST
// /api/logins {text, site}, POST /api/logins/delete {site}. The cookies
// themselves never go back to the page. A text without the name of its site
// is answered with needSite, and the page asks. Firefox's logins are for the
// owner alone to allow: POST /api/logins/firefox {on}.
func (s *Server) apiLogins(w http.ResponseWriter, r *http.Request) {
	list, err := s.app.Logins()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.mu.Lock()
	firefox := s.prefs.FirefoxLogins
	s.mu.Unlock()
	writeJSON(w, map[string]any{"logins": list, "ytdlp": s.ytdlp.Info(),
		"firefox": map[string]bool{"found": ytdlp.HasFirefox(), "on": firefox, "may": whoOf(r).owner}})
}

func (s *Server) apiFirefoxLogins(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On bool `json:"on"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	s.mu.Lock()
	p := s.prefs
	s.mu.Unlock()
	p.FirefoxLogins = req.On
	if err := s.savePrefs(p); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusInternalServerError, "The settings could not be saved.", "The log has the details."))
		return
	}
	writeJSON(w, map[string]bool{"on": req.On})
}

func (s *Server) apiSaveLogins(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
		Site string `json:"site"` // of a text that does not name it
	}
	// A cookies.txt can be larger than the other JSON actions.
	if err := json.NewDecoder(io.LimitReader(r.Body, 3*ytdlp.CookiesMax)).Decode(&req); err != nil {
		s.fail(w, r, userr.Wrap(err, http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	sites, needSite, err := s.app.SaveLogins(req.Text, req.Site)
	if needSite {
		writeJSON(w, map[string]any{"needSite": true})
		return
	}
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
