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
// one job.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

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

// apiFetch starts the job: POST /api/files/fetch {vault, path, url, name};
// path is the folder the video goes into.
func (s *Server) apiFetch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
		URL   string `json:"url"`
		Name  string `json:"name"`
	}
	if err := readJSON(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	folder, err := drive.Clean(req.Path)
	if err != nil {
		s.fail(w, r, userr.New(http.StatusBadRequest, "The request is not valid.", "Reload the page."))
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name != "" && !drive.ValidName(req.Name) {
		s.fail(w, r, userr.New(http.StatusBadRequest, "This file name cannot be used.", "Leave it empty, or choose a name without / \\ : * ? \" < > |."))
		return
	}
	if !whoOf(r).sees(req.Vault, folder) {
		s.fail(w, r, errNotShared())
		return
	}
	u, err := ytdlp.PublicURL(r.Context(), strings.TrimSpace(req.URL))
	if err != nil {
		s.fail(w, r, err)
		return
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
	info := jobOf(r, jobs.Job{Kind: "fetch", Vault: req.Vault, Count: 1, Title: u.Hostname()})
	id := s.jobs.StartSteps(info, func(ctx context.Context, _ *drive.Progress, steps jobs.Steps) error {
		err := s.fetchVideo(ctx, d, folder, u.String(), req.Name, steps)
		if err != nil && !errors.Is(err, context.Canceled) {
			s.log.Warn("job failed", "kind", "fetch", "site", u.Hostname(), "err", err)
		}
		return err
	})
	writeJSON(w, map[string]string{"job": id})
}

// fetchVideo is the job. Two load at a time, a third waits.
func (s *Server) fetchVideo(ctx context.Context, d *drive.Drive, folder, address, name string, steps jobs.Steps) error {
	steps("queue", -1)
	select {
	case s.fetchSlot <- struct{}{}:
		defer func() { <-s.fetchSlot }()
	case <-ctx.Done():
		return ctx.Err()
	}
	work, err := s.newWork("fetch-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work) // ignore the error: emptied at the next start
	file, err := s.loadVideo(ctx, work, address, steps)
	if err != nil {
		return err
	}
	name, err = checkVideo(file, name)
	if err != nil {
		return err
	}
	steps("save", 0)
	return s.saveWork(ctx, d, file, path.Join(folder, name), steps)
}

// loadVideo loads the address into work and gives the file.
func (s *Server) loadVideo(ctx context.Context, work, address string, steps jobs.Steps) (string, error) {
	u, err := ytdlp.PublicURL(ctx, address)
	if err != nil {
		return "", err
	}
	direct := filepath.Join(work, "direct")
	if err := os.Mkdir(direct, 0o700); err != nil {
		return "", err
	}
	cookies := s.app.CookieFile()
	share := func(f float64) { steps("load", f) }
	steps("load", -1)
	file, err := ytdlp.Direct(ctx, u, cookies, direct, share)
	if err != nil || file != "" {
		return file, err
	}
	// A web page: one for yt-dlp.
	if !s.ytdlp.Info().Available {
		return "", userr.New(http.StatusUnprocessableEntity, "The address is a web page, not a video file.", "Pages of video portals need yt-dlp, which has no program for this computer.")
	}
	steps("tool", -1)
	exe, err := s.ytdlp.Ready(ctx, func(done, total int64) { steps("tool", float64(done)/float64(total)) })
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return "", ctx.Err()
		case errors.Is(err, ytdlp.ErrSignature):
			return "", userr.Wrap(err, http.StatusBadGateway, "yt-dlp was not installed: its signature is not valid.", "Nothing was changed. Try again later; if this stays, please report it.")
		}
		return "", userr.Wrap(err, http.StatusBadGateway, "yt-dlp could not be downloaded.", "Check the internet connection and try again. The log has the details.")
	}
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
	cookieFile := ""
	if cookies != "" {
		cookieFile = filepath.Join(work, "cookies.txt")
		if err := os.WriteFile(cookieFile, []byte(cookies), 0o600); err != nil {
			return "", err
		}
	}
	steps("load", -1)
	return ytdlp.Portal(ctx, exe, u.String(), cookieFile, ff, work, share)
}

// containerExt: the ending of a file by what is inside.
var containerExt = map[string]string{"mp4": ".mp4", "mov": ".mov", "matroska": ".mkv", "webm": ".webm"}

// checkVideo lets only a real video (or song) of 5 MB or more through and
// gives the name it gets in the vault: wanted, or else the name of file.
func checkVideo(file, wanted string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close() // read only
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	if fi.Size() < fetchMin {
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

// The portal logins, for the owner only: GET /api/logins, POST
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
	s.log.Info("portal logins saved", "sites", len(sites))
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
