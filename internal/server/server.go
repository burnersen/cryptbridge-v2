// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package server is the local web page: the page itself, its JSON actions
// under /api/ and the files of the vaults under /stream/. It only
// translates between the page and package app.
//
// Every request passes the guard (key cookie, host name). Every action
// but the few of the lock screen also needs a session (master password).
// Reading is GET, changing is POST with JSON; every input is checked here.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/burnersen/CryptCentral/internal/access"
	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/atomicfile"
	"github.com/burnersen/CryptCentral/internal/cleanname"
	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/jobs"
	"github.com/burnersen/CryptCentral/internal/reveal"
	"github.com/burnersen/CryptCentral/internal/sheet"
	"github.com/burnersen/CryptCentral/internal/shrink"
	"github.com/burnersen/CryptCentral/internal/userr"
	"github.com/burnersen/CryptCentral/internal/yield"
	"github.com/burnersen/CryptCentral/internal/ytdlp"
)

// Options configure the server.
type Options struct {
	Port    int
	DataDir string
	Version string
	// RemoteAddress is the access from other devices set in the settings
	// file; "" leaves it to the switch on the page.
	RemoteAddress string
	// SetRemote opens the access from other devices at addr, or closes it
	// with ""; nil: not offered.
	SetRemote func(addr string) error
	Quit      func() // ends the program
	// Exe is the file of the running program and Restart starts it anew
	// (the new process waits for this one): the update on the page
	// (update.go). "" and nil: the page only says what is new.
	Exe     string
	Restart func() error
	// Service: the program runs as a service of a server and opened its
	// keyring itself (unattended.go of main): the page offers no "End the
	// program", the service manager starts and stops it.
	Service bool
	// LogFile is the program's log, for the problem report (report.go).
	LogFile string

	// Autostart switches the start with the computer; nil: not offered.
	Autostart Autostart
	// OpenWith switches the entry in the menu of the Explorer; nil: none here.
	OpenWith Autostart
}

// Autostart is a switch outside the program: the start with the computer
// (package autostart), the menu of the Explorer (package openwith).
type Autostart interface {
	Enabled() (bool, error)
	Set(on bool) error
}

// Server is the local web page.
type Server struct {
	opt       Options
	app       *app.App
	log       *slog.Logger
	guard     *guard
	sessions  *sessions
	gate      *access.Gate // tries.go
	davGate   *access.Gate
	tally     *access.Tally // tallies.go
	oldLogins sync.Once     // the folder in memory was emptied (fetch.go)
	steps     secondSteps   // second steps being set up (second.go)
	passkeys  *access.Challenges
	streams   *streams
	parts     *parts // uploads in parts (parts.go)
	prefetch  prefetcher
	jobs      *jobs.Runner
	stopJobs  context.CancelFunc
	// ffmpeg converts films (convert.go); convertSlot lets one run at a time.
	ffmpeg      *ffmpeg.Tool
	convertSlot chan struct{}
	// shrinkSlot lets one conversion run at a time (shrink.go), beside the
	// quick jobs of convertSlot; yield slows its fetching and saving while
	// a film streams.
	shrinkSlot chan struct{}
	yield      *yield.Gate
	// sources: the films jobs still need (sources.go).
	sources sources
	// repairLooks: videos looked at for faults at once (repair.go).
	repairLooks chan struct{}
	// liveSlot: films played through FFmpeg at once (live.go).
	liveSlot    chan struct{}
	subs        subCache
	thumbs      thumbWork             // the preview pictures of the rows (thumbs.go)
	sheets      sheetWork             // the overviews of films (overview.go)
	facts       kept[cleanname.Facts] // what the headers of videos said (cleanname.go)
	lengths     kept[filmLook]        // how long videos are (doubles.go)
	filmLengths kept[float64]         // the same for the rows of a list, in seconds (lengths.go)
	faults      kept[repairSeen]      // what was wrong with videos (repair.go)
	// beforeSave, only in tests, runs when a job of FFmpeg starts saving.
	beforeSave func()
	// saving, only in tests, makes the way into a vault fail.
	saving func() error
	// ytdlp loads videos of portals (fetch.go), with deno for YouTube;
	// fetchSlot lets two load at a time, lookSlot two looks at an address,
	// checkSlot one check whether a video loads. After trouble with the
	// connection a video is tried again after the pauses of fetchWaits.
	ytdlp      *ytdlp.Tool
	deno       *ytdlp.Deno
	reader     *ytdlp.Plugin
	fetchSlot  chan struct{}
	lookSlot   chan struct{}
	checkSlot  chan struct{}
	fetchWaits []time.Duration
	// partSlot lets one file handed over by the page go into its vault at a
	// time (parts.go).
	partSlot chan struct{}
	places   places   // favourites and the folders used last (places.go)
	reveal   revealer // the other programs of this computer (local.go)
	mu       sync.Mutex
	prefs    prefs
	remote   *remote // remote.go: the access from other devices, nil without
	// liveRemote is the address the access from other devices listens on,
	// "" while it is off (network.go).
	liveRemote string

	// Ending while uploads run (status.go).
	quitAsked bool // the tray asked; the page shows the question
	quitting  bool // ends once the uploads are done
	// An update or the way back runs (update.go); updateShare is how far
	// its download is (0 to 1).
	updating    bool
	helperAsked int64 // when the page asked the setup of a server for an update, 0: not
	updateShare float64
}

// prefs are the settings the page changes (kit 05, K2: the program's own
// file is JSON; the INI is for what the user edits by hand).
type prefs struct {
	LockMinutes int `json:"lockMinutes"` // 0: never lock by itself
	// Uploads into the clouds, for all vaults together (app.SetUploadLimits).
	UploadsParallel int     `json:"uploadsParallel"` // files at the same time
	UploadMaxMBps   float64 `json:"uploadMaxMBps"`   // MB/s; 0: no limit
	// The browser the program opens the page in; "": the default one.
	Browser string `json:"browser"`
	// The access from other devices in the home network (network.go).
	HomeNetwork bool `json:"homeNetwork"`
	HomePort    int  `json:"homePort"` // 0: the default
	// RemotePaused keeps the access from other devices closed, also the
	// one of the settings file (a server): switched in the terminal menu.
	RemotePaused bool `json:"remotePaused,omitempty"`
	// Servers are the other places CryptCentral runs, for the switcher
	// in the menu (servers.go).
	Servers []otherServer `json:"servers,omitempty"`
	// FirefoxLogins: the downloader may use the logins of the Firefox of this
	// computer (apiFirefoxLogins).
	FirefoxLogins bool `json:"firefoxLogins,omitempty"`
	// Looks are the looks of the page, by account ("owner": the owner).
	Looks map[string]look `json:"looks,omitempty"`
	// Searches are the saved searches, by account as the looks (search.go).
	Searches map[string][]keptSearch `json:"searches,omitempty"`
	// FirstSteps is the state of the card "First steps" (firststeps.go).
	FirstSteps firstSteps `json:"firstSteps"`
	// Shrink are the settings of converting (shrink.go); nil: CloudForge's.
	Shrink *shrink.Settings `json:"shrink,omitempty"`
	// Sheet are the settings of the overviews (overview.go); nil: the standard.
	Sheet *sheet.Settings `json:"sheet,omitempty"`
	// DiskSearch is the search over the whole computer (search.go); nil: on,
	// but not on a server.
	DiskSearch *app.DiskSearch `json:"diskSearch,omitempty"`
	// NameFilter are the words clean names leave out behind the title, as
	// the owner typed them (names.go); nil: CloudForge's list.
	NameFilter *string `json:"nameFilter,omitempty"`
}

const (
	defaultLockMinutes = 15
	maxLockMinutes     = 24 * 60
	maxBody            = 1 << 20 // JSON actions are small; an rclone.conf fits easily
	maxListBody        = 8 << 20 // maxBatch files with long paths
)

// New makes the server. The key of the page is read from the data folder
// or made there.
func New(opt Options, a *app.App, log *slog.Logger) (*Server, error) {
	g, err := loadGuard(filepath.Join(opt.DataDir, "page.key"), opt.Port)
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(context.Background())
	s := &Server{opt: opt, app: a, log: log, guard: g, gate: access.NewGate(time.Now), davGate: access.NewGate(time.Now), passkeys: access.NewChallenges(time.Now), streams: newStreams(), jobs: jobs.New(ctx), stopJobs: stop}
	s.reveal = revealer{show: reveal.Show, open: reveal.OpenWith}
	s.prefs = s.loadPrefs()
	s.tally = s.openTally()
	s.parts = newParts(opt.DataDir)
	s.parts.sweep(time.Now())
	a.SetArriving(s.parts.Arriving)
	s.ffmpeg = ffmpeg.New(filepath.Join(opt.DataDir, "ffmpeg"))
	s.followFFmpeg(ctx)
	s.convertSlot = make(chan struct{}, 1)
	s.shrinkSlot = make(chan struct{}, 1)
	s.repairLooks = make(chan struct{}, looksAtOnce)
	s.yield = yield.New()
	a.SetDiskSearch(s.diskSearch(), s.yield.Streaming)
	shrink.Prepare(ffmpeg.Adopt)
	s.liveSlot = make(chan struct{}, maxLive)
	s.ytdlp = ytdlp.New(filepath.Join(opt.DataDir, "yt-dlp"), log)
	s.deno = ytdlp.NewDeno(filepath.Join(opt.DataDir, "deno"))
	s.reader = ytdlp.NewPlugin(filepath.Join(opt.DataDir, "yt-dlp-plugin"))
	s.fetchSlot = make(chan struct{}, 2)
	s.lookSlot = make(chan struct{}, 2)
	s.checkSlot = make(chan struct{}, 1)
	s.fetchWaits = []time.Duration{30 * time.Second, 2 * time.Minute}
	s.partSlot = make(chan struct{}, 1)
	if err := os.RemoveAll(s.workDir()); err != nil { // what a crash left
		log.Warn("work folder not emptied", "err", err)
	}
	app.SetUploadLimits(s.prefs.UploadsParallel, s.prefs.UploadMaxMBps)
	s.sessions = newSessions(func() time.Duration {
		s.mu.Lock()
		defer s.mu.Unlock()
		return time.Duration(s.prefs.LockMinutes) * time.Minute
	})
	left, _ := os.ReadDir(s.downloadsDir()) // ignore: none yet
	a.WhenOpen(sync.OnceFunc(func() { s.resumeDownloads(left) }))
	return s, nil
}

// followFFmpeg fetches the FFmpeg of this version in the background when
// an earlier one was installed (0.38.3): an update that moves the pin must
// not leave the server without preview pictures, live playing and
// converting until someone clicks "Install" again.
func (s *Server) followFFmpeg(ctx context.Context) {
	if !s.ffmpeg.OlderInstalled() {
		return
	}
	go func() {
		s.log.Info("fetching the new FFmpeg", "version", s.ffmpeg.Info().Version)
		if _, err := s.ffmpeg.Install(ctx, nil); err != nil {
			s.log.Warn("new FFmpeg not fetched, the page offers it", "err", err)
			return
		}
		s.log.Info("new FFmpeg ready", "version", s.ffmpeg.Info().Version)
	}()
}

// Address is the address to show and to open in the browser (0.67, the
// user's wish: no key in the address bar or the history): the bare one once
// there is a master password (a new browser asks for it at the door, once
// for 400 days), before that the one with the key, because the first master
// password is only chosen there.
func (s *Server) Address() string {
	if s.app.HasKeyring() {
		return "http://" + ListenAddr(s.opt.Port) + "/"
	}
	return s.guard.URL()
}

// Browser is the browser chosen to open the page in; "" the default one.
func (s *Server) Browser() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prefs.Browser
}

// LockAll locks every open page (the tray's "Lock now"). Films that play
// go on playing.
func (s *Server) LockAll() {
	s.sessions.endAll()
	s.log.Info("locked from the tray")
}

// Close stops the running jobs (what they did stays done) and waits for
// them a moment.
func (s *Server) Close() {
	s.stopJobs()
	done := make(chan struct{})
	go func() { s.jobs.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		s.log.Warn("jobs did not end in time")
	}
}

func (s *Server) prefsPath() string { return filepath.Join(s.opt.DataDir, "settings.json") }

func defaultPrefs() prefs {
	return prefs{LockMinutes: defaultLockMinutes, UploadsParallel: app.DefaultUploadsParallel}
}

// loadPrefs reads settings.json. A value that is not valid is warned about
// and replaced by its default; the others stay (kit K4). A file of an
// older version lacks the upload values: they get their defaults.
func (s *Server) loadPrefs() prefs {
	def := defaultPrefs()
	raw, err := readFileLimited(s.prefsPath())
	if err != nil {
		return def
	}
	p := def
	if err := json.Unmarshal(raw, &p); err != nil {
		s.log.Warn("settings.json is invalid, using defaults", "err", err)
		return def
	}
	if p.LockMinutes < 0 || p.LockMinutes > maxLockMinutes {
		s.log.Warn("settings.json: lockMinutes is invalid, using the default", "value", p.LockMinutes)
		p.LockMinutes = def.LockMinutes
	}
	if p.UploadsParallel == 0 {
		p.UploadsParallel = def.UploadsParallel
	}
	if app.CheckUploadLimits(p.UploadsParallel, 0) != nil {
		s.log.Warn("settings.json: uploadsParallel is invalid, using the default", "value", p.UploadsParallel)
		p.UploadsParallel = def.UploadsParallel
	}
	if list, err := cleanServers(p.Servers); err != nil {
		s.log.Warn("settings.json: servers is invalid, using none", "err", err)
		p.Servers = nil
	} else if len(list) > 0 {
		p.Servers = list
	}
	p.Looks = cleanLooks(p.Looks)
	p.Searches = cleanSearches(p.Searches)
	if p.HomePort != 0 && (p.HomePort < 1024 || p.HomePort > 65535) {
		s.log.Warn("settings.json: homePort is invalid, using the default", "value", p.HomePort)
		p.HomePort = 0
	}
	if app.CheckUploadLimits(1, p.UploadMaxMBps) != nil {
		s.log.Warn("settings.json: uploadMaxMBps is invalid, using no limit", "value", p.UploadMaxMBps)
		p.UploadMaxMBps = 0
	}
	return p
}

func (s *Server) savePrefs(p prefs) error {
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicfile.Write(s.prefsPath(), raw, 0o600); err != nil {
		return err
	}
	s.mu.Lock()
	s.prefs = p
	s.mu.Unlock()
	return nil
}

// Handler is the whole page behind the guard.
func (s *Server) Handler() http.Handler {
	return renewCookies(s.guard.wrap(s.localMux(s.ownerMux()), s.door, s.streams.isLink), func(*http.Request) bool { return false })
}

// ownerMux is the owner's page: behind the guard on this computer, and
// over HTTPS for a signed-in owner on a server (owner.go).
func (s *Server) ownerMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.servePage)
	mux.HandleFunc("GET /assets/{file}", s.serveAsset)
	mux.HandleFunc("GET /manifest.webmanifest", s.serveAsset)
	mux.HandleFunc("GET /sw.js", s.serveAsset)
	mux.HandleFunc("GET /stream/", s.serveStream)
	iconRoutes(mux)

	// Lock screen: without a session.
	mux.HandleFunc("GET /api/state", s.apiState)
	mux.HandleFunc("POST /api/setup", requireJSON(s.apiSetup))
	mux.HandleFunc("POST /api/unlock", requireJSON(s.apiUnlock))
	mux.HandleFunc("POST /api/reset", requireJSON(s.apiReset))
	mux.HandleFunc("POST /api/lock", requireJSON(s.apiLock))

	// Everything else: with a session.
	for pattern, h := range map[string]http.HandlerFunc{
		"POST /api/quit":               requireJSON(s.apiQuit),
		"GET /api/status":              s.apiStatus,
		"POST /api/vaults/count":       requireJSON(s.apiCount),
		"POST /api/vaults/count/stop":  requireJSON(s.apiCountStop),
		"GET /api/vaults":              s.apiVaults,
		"POST /api/vaults/inspect":     requireJSON(s.apiInspect),
		"POST /api/vaults/add":         requireJSON(s.apiAddVault),
		"POST /api/vaults/create":      requireJSON(s.apiCreateVault),
		"POST /api/folders/add":        requireJSON(s.apiAddFolder),
		"POST /api/vaults/update":      requireJSON(s.apiUpdateVault),
		"POST /api/vaults/remove":      requireJSON(s.apiRemoveVault),
		"POST /api/vaults/sheet":       requireJSON(s.apiSheet),
		"POST /api/vaults/export":      requireJSON(s.apiExport),
		"GET /api/thumb":               s.apiThumb,
		"GET /api/thumbs":              s.apiThumbsUsed,
		"POST /api/overview":           requireJSON(s.apiOverview),
		"POST /api/lengths":            requireJSON(s.apiLengths),
		"GET /api/overview/settings":   s.apiOverviewSettings,
		"POST /api/overview/settings":  requireJSON(s.apiSetOverviewSettings),
		"POST /api/overview/preview":   requireJSON(s.apiOverviewPreview),
		"POST /api/overview/start":     requireJSON(s.apiOverviewStart),
		"POST /api/overview/save":      requireJSON(s.apiOverviewSave),
		"POST /api/overview/picture":   requireJSON(s.apiOverviewPicture),
		"POST /api/thumbs/clear":       requireJSON(s.apiThumbsClear),
		"POST /api/thumbs/pick":        requireJSON(s.apiThumbPick),
		"POST /api/vaults/import/peek": requireJSON(s.apiImportPeek),
		"POST /api/vaults/import":      requireJSON(s.apiImportExport),
		"GET /api/drives":              s.apiDrives,
		"POST /api/drives/connect":     requireJSON(s.apiConnectDrive),
		"POST /api/drives/disconnect":  requireJSON(s.apiDisconnectDrive),
		"POST /api/drives/auto":        requireJSON(s.apiAutoConnect),
		"POST /api/drives/winfsp":      requireJSON(s.apiInstallWinFsp),
		"POST /api/vaults/usefolder":   requireJSON(s.apiUseFolder),
		"GET /api/profiles":            s.apiProfiles,
		"GET /api/list":                s.apiList,
		"GET /api/changes":             s.apiChanges,
		"GET /api/search":              s.apiSearch,
		"GET /api/searches":            s.apiSearches,
		"GET /api/disks/search":        s.apiDiskSearch,
		"POST /api/disks/search":       requireJSON(s.apiSetDiskSearch),
		"POST /api/disks/check":        requireJSON(s.apiCheckDisks),
		"POST /api/searches":           requireJSON(s.apiSetSearches),
		"GET /api/places":              s.apiPlaces,
		"POST /api/places":             requireJSON(s.apiSetPlaces),
		"POST /api/refresh":            requireJSON(s.apiRefresh),
		"POST /api/open":               requireJSON(s.apiOpen),
		"POST /api/link":               requireJSON(s.apiLink),
		"POST /api/probe":              requireJSON(s.apiProbe),
		"GET /api/text":                s.apiText,
		"POST /api/position":           requireJSON(s.apiPosition),
		"GET /api/continue":            s.apiContinue,
		"POST /api/continue/hide":      requireJSON(s.apiContinueHide),
		"POST /api/continue/clear":     requireJSON(s.apiContinueClear),
		"GET /api/remotes":             s.apiRemotes,
		"GET /api/backends":            s.apiBackends,
		"POST /api/remotes/import":     requireJSON(s.apiImport),
		"GET /api/import/first":        s.apiFirst,
		"POST /api/import/first":       requireJSON(s.apiImportFirst),
		"POST /api/remotes/create":     requireJSON(s.apiCreateRemote),
		"POST /api/remotes/remove":     requireJSON(s.apiRemoveRemote),
		"POST /api/remotes/app":        requireJSON(s.apiRemoteApp),
		"POST /api/remotes/signin":     requireJSON(s.apiSignIn),
		"POST /api/remotes/answer":     requireJSON(s.apiAnswer),
		"GET /api/remotes/signinlink":  s.apiSignInLink,
		"POST /api/remotes/return":     requireJSON(s.apiSignInReturn),
		"POST /api/remotes/label":      requireJSON(s.apiRemoteLabel),
		"GET /api/remotes/space":       s.apiRemoteSpace,
		"POST /api/browse":             requireJSON(s.apiBrowse),
		"GET /api/disks":               s.apiDisks,
		"GET /api/settings":            s.apiSettings,
		"GET /api/browsers":            s.apiBrowsers,
		"POST /api/settings":           requireJSON(s.apiSaveSettings),
		"POST /api/master/change":      requireJSON(s.apiChangeMaster),
		"GET /api/autostart":           s.apiAutostart,
		"POST /api/autostart":          requireJSON(s.apiSetAutostart),
		"POST /api/files/mkdir":        requireJSON(s.apiMkdir),
		"POST /api/files/rename":       requireJSON(s.apiRename),
		"POST /api/files/names/list":   requireJSON(s.apiCleanList),
		"POST /api/files/names/look":   requireJSON(s.apiCleanNames),
		"POST /api/files/names/apply":  requireJSON(s.apiCleanApply),
		"POST /api/doubles":            requireJSON(s.apiDoubles),
		"POST /api/doubles/look":       requireJSON(s.apiDoublesLook),
		"GET /api/files/names/words":   s.apiNameWords,
		"POST /api/files/names/words":  requireJSON(s.apiSetNameWords),
		"POST /api/files/transfer":     requireJSON(s.apiTransfer),
		"POST /api/files/trash":        requireJSON(s.apiTrash),
		"POST /api/files/delete":       requireJSON(s.apiDelete),
		"POST /api/files/zip":          requireJSON(s.apiZip),
		"POST /api/files/info":         requireJSON(s.apiInfo),
		"POST /api/files/sizes":        requireJSON(s.apiSizes),
		"POST /api/files/mp4":          requireJSON(s.apiMP4),
		"POST /api/mp4/look":           requireJSON(s.apiMP4Look),
		"POST /api/mp4/start":          requireJSON(s.apiMP4Start),
		"POST /api/files/cut":          requireJSON(s.apiCut),
		"POST /api/files/cut/keys":     requireJSON(s.apiCutKeys),
		"GET /api/ffmpeg":              s.apiFFmpeg,
		"POST /api/ffmpeg/install":     requireJSON(s.apiFFmpegInstall),
		"GET /api/shrink/settings":     s.apiShrinkSettings,
		"POST /api/shrink/settings":    requireJSON(s.apiSetShrinkSettings),
		"POST /api/shrink/look":        requireJSON(s.apiShrinkLook),
		"POST /api/shrink/start":       requireJSON(s.apiShrinkStart),
		"POST /api/repair/look":        requireJSON(s.apiRepairLook),
		"POST /api/repair/start":       requireJSON(s.apiRepairStart),
		"POST /api/files/fetch":        requireJSON(s.apiFetch),
		"POST /api/files/fetch/look":   requireJSON(s.apiFetchLook),
		"POST /api/files/fetch/check":  requireJSON(s.apiFetchCheck),
		"GET /api/ytdlp":               s.apiYtDlp,
		"GET /api/servers":             s.apiServers,
		"GET /api/look":                s.apiLook,
		"POST /api/look":               requireJSON(s.apiSetLook),
		"GET /api/rescue":              s.apiRescue,
		"GET /api/report":              s.apiReport,
		"GET /api/update":              s.apiUpdate,
		"POST /api/update/check":       requireJSON(s.apiUpdateCheck),
		"POST /api/update/install":     requireJSON(s.apiUpdateInstall),
		"POST /api/update/back":        requireJSON(s.apiUpdateBack),
		"POST /api/servers":            requireJSON(s.apiSetServers),
		"POST /api/tries":              requireJSON(s.apiTries),
		"GET /api/firststeps":          s.apiFirstSteps,
		"POST /api/firststeps":         requireJSON(s.apiSetFirstSteps),
		"GET /api/logins":              s.apiLogins,
		"POST /api/logins":             requireJSON(s.apiSaveLogins),
		"POST /api/logins/delete":      requireJSON(s.apiDeleteLogin),
		"POST /api/logins/firefox":     requireJSON(s.apiFirefoxLogins),
		"PUT /api/upload":              s.apiUpload,
		"GET /api/upload/part":         s.apiPartState,
		"PUT /api/upload/part":         s.apiPartPut,
		"POST /api/upload/finish":      requireJSON(s.apiPartFinish),
		"POST /api/upload/forget":      requireJSON(s.apiPartForget),
		"GET /api/second":              s.apiSecondState,
		"POST /api/second":             requireJSON(s.apiSecond),
		"POST /api/passkeys":           requireJSON(s.apiPasskeys),
		"POST /api/players/add":        requireJSON(s.apiAddPlayer),
		"POST /api/players/remove":     requireJSON(s.apiRemovePlayer),
		"GET /api/accounts":            s.apiAccounts,
		"POST /api/accounts/add":       requireJSON(s.apiAddAccount),
		"POST /api/accounts/change":    requireJSON(s.apiChangeAccount),
		"POST /api/accounts/remove":    requireJSON(s.apiRemoveAccount),
		"GET /api/accounts/ticks":      s.apiTicks,
		"POST /api/accounts/tick":      requireJSON(s.apiTick),
		"POST /api/network":            requireJSON(s.apiNetwork),
		"GET /api/firewall":            s.apiFirewall,
		"POST /api/firewall/allow":     requireJSON(s.apiAllowFirewall),
		"GET /api/jobs":                s.apiJobs,
		"POST /api/jobs/cancel":        requireJSON(s.apiCancelJob),
		"POST /api/jobs/finish":        requireJSON(s.apiFinishJob),
		"POST /api/jobs/pause":         requireJSON(s.apiPauseJob),
		"POST /api/jobs/clear":         requireJSON(s.apiClearJobs),
	} {
		mux.HandleFunc(pattern, s.needSession(h))
	}
	return securityHeaders(mux)
}

// needSession lets a request through only with a live session and an open
// keyring.
func (s *Server) needSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Saving the position while a film plays counts as use: whoever
		// watches is there.
		// A page that only waits for a paused download does not (files.js).
		if !s.app.Unlocked() || !s.sessions.valid(r, r.URL.Path != "/api/jobs" || r.URL.Query().Get("quiet") == "") {
			s.fail(w, r, userr.New(http.StatusUnauthorized, "The program is locked.", "Unlock it with the master password."))
			return
		}
		next(w, withWho(r, who{owner: true}))
	}
}

// securityHeaders go on every answer (kit S14). The page loads nothing
// from other servers and runs no inline script or style.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN") // two windows side by side are this page in frames (panes.js)
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' blob: data:; "+
			"media-src 'self' blob:; connect-src 'self'; worker-src 'self'; manifest-src 'self'; object-src 'none'; "+
			"frame-src 'self'; frame-ancestors 'self'; base-uri 'none'; form-action 'self'")
		if !strings.HasPrefix(r.URL.Path, "/stream/") && !strings.HasPrefix(r.URL.Path, "/assets/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// writeJSON answers with v as JSON.
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// The connection is gone; nothing more can be told.
		return
	}
}

// apiError is the JSON form of an error: message and hint as English
// source texts with values for {name}; the page translates them.
type apiError struct {
	Error struct {
		Msg  string            `json:"msg"`
		Hint string            `json:"hint"`
		Args map[string]string `json:"args,omitempty"`
	} `json:"error"`
}

// fail is the one place that answers with an error: the user sees message
// and hint, the log gets the technical cause.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var body apiError
	status := http.StatusInternalServerError
	if ue, ok := userr.As(err); ok {
		status = userr.Status(err)
		body.Error.Msg, body.Error.Hint, body.Error.Args = ue.Msg, ue.Hint, ue.Args
		if ue.Err != nil || status >= 500 {
			s.log.Warn(ue.Msg, "path", r.URL.Path, "cause", fmt.Sprint(ue.Err))
		}
	} else {
		body.Error.Msg = "Something went wrong."
		body.Error.Hint = "The log file has the details."
		s.log.Error("unexpected error", "path", r.URL.Path, "err", err)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body) // ignore: the connection may be gone
}

// readJSON reads the body into v, limited in size.
func readJSON(r *http.Request, v any) error { return readBody(r, v, maxBody) }

// readList is readJSON for a request that names many files (maxBatch).
func readList(r *http.Request, v any) error { return readBody(r, v, maxListBody) }

func readBody(r *http.Request, v any, most int64) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, most))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return userr.Wrap(err, http.StatusBadRequest, "The request is not valid.", "Reload the page.")
	}
	return nil
}

// readFileLimited reads a small file of the program.
func readFileLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close() // read only
	return io.ReadAll(io.LimitReader(f, maxBody))
}
