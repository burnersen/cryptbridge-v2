// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// CryptCentral opens rclone crypt vaults wherever they are (a folder on
// this computer, a folder of a cloud app such as pCloud Drive or MEGA, a
// network drive, or a cloud through rclone) and shows them in the browser:
// play films and music, look at pictures, search, continue watching. The
// keys of all vaults are kept in one keyring behind a master password.
//
// Where things are:
//
//	main.go              start, flags, exit codes; the only place that calls os.Exit
//	oldname.go           the first start after the rename of 1.0.0: folders, autostart, file name
//	goon_*.go            goes on from the renamed program file
//	serve.go             starts the local web page, a second start opens the running one
//	browser.go           opens the browser chosen in the settings
//	errors.go            UserError: what the user sees, what only goes to the log
//	output.go            console output: [OK] [INFO] [WARN] [ERROR]
//	logging.go           log file with rotation; rclone's lines go there too
//	paths.go             where settings, log and data live
//	config.go            settings file (INI): defaults, checks, missing keys
//	files.go             atomic writes, backups
//	console_*.go         Windows: console of a terminal, message box on an error
//	desktop.go           tray icon and autostart around the program
//	commands.go          commands for the running program: menu, status, vault on/off, streaming
//	takeover.go          the commands import and uploads for the server setup (takeover, moving)
//	report.go            the command report (a problem report for the developer)
//	menu.go              the menu in the terminal, the traffic line and the live view
//	trayclient.go        the tray icon of a server's desktop (a second process)
//	internal/vault       rclone crypt vaults: open, check keys, create safely, find
//	internal/keyring     master password, keys of the vaults, cloud connections
//	internal/rcloneconf  rclone's configuration kept in the keyring, import, new connections
//	internal/tuning      read and cache values per kind of use (CryptBridge's profiles)
//	internal/drive       an opened vault: rclone's VFS, listing, search, seeking reads
//	internal/library     positions for "continue watching", encrypted
//	internal/app         holds it all together
//	internal/server      the local web page: guard, sessions, JSON actions, streams
//	internal/control     the local door for the commands: a Unix socket only the user opens
//	internal/web         the page itself (HTML, CSS, JS, icons), built into the program
//	internal/tray        icon in the notification area or desktop tray
//	internal/reveal      a file shown in the file manager, opened with another program
//	internal/browsers    the browsers of this computer, opening the page in one
//	internal/autostart   start with the computer (Windows Run key, XDG autostart)
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/openwith"
)

// version is set by the release build with
//
//	go build -ldflags "-X main.version=1.2.3"
//
// Local builds say "dev". Never edit it by hand: the tag is the only source.
var version = "dev"

const (
	appName = "CryptCentral" // shown to users, file names on Windows
	appID   = "cryptcentral" // lower case: Linux paths, log file name
)

// Exit codes. They are part of the interface: scripts rely on them, the help
// text and the README list them. Program specific codes start at 10.
const (
	exitOK        = 0  // ended normally (from the page, Ctrl+C or the window closed)
	exitError     = 1  // something failed; the message says what to do
	exitUsage     = 2  // wrong call: unknown flag, extra argument
	exitCancelled = 3  // stopped by the user before the page was running
	exitRunning   = 10 // another copy runs already; its page was opened
)

func main() {
	stdout, stderr, noConsole := prepareConsole()
	args := os.Args[1:]
	// Errors are kept to show them in a window when there is no console
	// (Windows, started by double-click or at log-in).
	var shown bytes.Buffer
	if noConsole {
		stderr = io.MultiWriter(stderr, &shown)
	}
	code := runDesktop(args, stdout, stderr)
	switch {
	case code == exitOK || code == exitRunning:
	case noConsole:
		// Only failures: a wrong call (exit code 2) comes from a script or
		// a terminal, never from a double-click, and must not wait for a click.
		if code == exitError {
			showErrorWindow(appName, plainText(shown.String()))
		}
	case launchedByDoubleClick():
		// Started by double-click, the console window would close at once and
		// take an error message with it. The wait ends by itself after a minute.
		waitForEnter(os.Stdin, os.Stdout, time.Minute)
	}
	os.Exit(code)
}

// lastResort ends the program at once, past every deferred clean-up: only
// for an ending that hangs (serve.go). What waits for its upload stays in
// the cache and goes on at the next start. A variable, so a test can
// watch it instead of ending.
var lastResort = func() { os.Exit(exitError) }

type options struct {
	showVersion bool
	debug       bool
	noBrowser   bool
	autostart   bool
	noTray      bool
	afterUpdate int      // the process this one replaces (selfupdate.go)
	open        string   // the file or folder the Explorer opened with the program (package openwith)
	command     []string // a command for the running program (commands.go)
}

// run is main without os.Exit: deferred cleanup always runs, and tests can
// call it with their own arguments and writers.
func run(args []string, stdout, stderr io.Writer) (code int) {
	return runWith(context.Background(), args, stdout, stderr, nil)
}

// running is what the tray needs from the program once its page runs.
type running struct {
	Page    func() string     // the address of the page as it is now
	Browser func() string     // the browser chosen in the settings; "" the default
	Lock    func()            // locks every open page
	Quit    func() (ask bool) // ends, or reports that the page must ask first
	Status  func() app.Status // the status of the vaults
}

// runWith also takes a context that ends the program and a function that
// is told about the page once it runs (tray, tests).
func runWith(parent context.Context, args []string, stdout, stderr io.Writer, started func(running)) (code int) {
	out := newOutput(stdout, stderr)
	logger := slog.New(slog.DiscardHandler)
	// First defer: a panic anywhere below ends here, with a message instead
	// of a stack trace and an exit code instead of a crash.
	defer catchCrash(out, &logger, &code)

	opts, err := parseFlags(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	if err != nil {
		return finish(out, logger, "", err)
	}
	if opts.showVersion {
		fmt.Fprintf(stdout, "%s %s\n", appName, version)
		return exitOK
	}

	paths, err := defaultPaths()
	// The update helper of a server asks for the setup without a home folder.
	if err != nil && !slices.Equal(opts.command, []string{"setup-script"}) {
		return finish(out, logger, "", err)
	}
	// Commands talk to the running program and write nothing into its log
	// (root's call through sudo would make a log of its own).
	if len(opts.command) == 0 && menuWanted(args, paths) {
		opts.command = []string{"menu"}
	}
	if len(opts.command) == 0 {
		if err := serverStartRefused(args, setupSettings); err != nil {
			return finish(out, logger, "", err)
		}
	}
	if len(opts.command) > 0 {
		ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
		defer stop()
		return finish(out, logger, "", runCommand(ctx, opts.command, out, stdout, commandPaths(paths)))
	}
	// Before anything is opened: what a version before 1.0.0 left moves to
	// the name of today (oldname.go).
	waitErr := waitForOld(opts.afterUpdate)
	paths, moved, again, err := takeOverOldName(paths)
	if err != nil {
		return finish(out, logger, "", err)
	}
	if again != "" {
		if l, closeLog, err := openLog(paths.LogFile, slog.LevelInfo); err == nil { // else there is no note of it
			logMoved(l, moved)
			_ = closeLog() // ignore: the program writes on from its new file
		}
		if moved = nil; goOnAs(again, args) == nil {
			return exitOK
		}
		moved = []string{"the renamed program did not start, this one goes on"}
	}
	level := slog.LevelInfo
	if opts.debug {
		level = slog.LevelDebug
	}
	l, closeLog, err := openLog(paths.LogFile, level)
	if err != nil {
		// Without a log the program still works; the user hears about it once.
		out.Warn("No log file (" + err.Error() + "). The program continues without one.")
	} else {
		logger = l
		defer closeLog()
	}
	logger.Info("start", "version", version, "args", withoutPaths(args))
	if waitErr != nil {
		logger.Warn("start after an update", "err", waitErr)
	}
	logMoved(logger, moved)

	loaded, err := loadConfig(paths.ConfigFile)
	if err != nil {
		return finish(out, logger, paths.LogFile, err)
	}
	reportConfig(out, logger, paths.ConfigFile, loaded)
	cfg := loaded.Config
	if opts.noBrowser || opts.autostart {
		cfg.OpenBrowser = false
	}

	if opts.open != "" {
		cfg.OpenBrowser = true // that is what was asked for
	}

	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()

	err = serve(ctx, cfg, paths, out, logger, opts, started)
	if errors.Is(err, errAlreadyRunning) {
		return exitRunning
	}
	return finish(out, logger, paths.LogFile, err)
}

func parseFlags(args []string, stderr io.Writer) (options, error) {
	var opts options
	fs := flag.NewFlagSet(appName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&opts.showVersion, "version", false, "print the version and exit")
	fs.BoolVar(&opts.debug, "debug", false, "write more details to the log file, rclone's too")
	fs.BoolVar(&opts.noBrowser, "no-browser", false, "do not open the browser (the address is shown)")
	fs.BoolVar(&opts.autostart, "autostart", false, "started at log-in: wait in the tray, open no browser")
	fs.BoolVar(&opts.noTray, "no-tray", false, "no icon in the tray")
	fs.IntVar(&opts.afterUpdate, "after-update", 0, "used by the update: wait for the process with this number to end, then start")
	fs.StringVar(&opts.open, openwith.Flag, "", "a file or folder of this computer the page opens (the menu of the Explorer uses it)")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "%s %s\n\nUsage:\n  %s [flags]\n  %s COMMAND\n\nStarts the page in the browser. Close the window or press Ctrl+C to end.\n\nFlags:\n", appName, version, appID, appID)
		fs.PrintDefaults()
		fmt.Fprint(stderr, `
Commands for the running program (Linux, a server most of all; a plain
start in a terminal opens the menu when the program runs already):
  menu                    the menu: status, traffic, vaults, streaming, setup
  status                  the status of every vault and of streaming
  traffic                 what goes up to and down from the clouds, live
  vault on|off NAME       a vault's folder on or off, also after a restart
  vault remove NAME       remove a vault from this computer (the cloud is not touched)
  streaming on|off        the access from other devices (page and WebDAV)
  2fa [off NAME]          who has a second step at the sign-in; off when a phone is gone
  tray                    the tray icon of a server's desktop
  open                    the page in the browser (asks for the master password)
  install                 Linux desktop: into ~/.local/bin and the start menu, then start
  uninstall               takes that out again (on a server: the setup's uninstall)
  setup [COMMAND]         the server setup the program carries (sudo cryptcentral-setup)
  setup-script            prints that setup (to read it, or bash -x)
  import FILE [NAME]      the clouds and vaults of an rclone configuration
                          (NAME: a vault of the first CryptBridge)
  uploads                 waits until every file is uploaded into its vault
  report                  saves a problem report for the developer (no names, no paths)
`)
		fmt.Fprint(stderr, "\nExit codes:\n  0 ended normally\n  1 something failed (the message says what to do)\n  2 wrong call\n  3 stopped before the page was running\n  10 the program runs already; its page was opened\n")
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return opts, err
		}
		// The flag package has already printed the problem and the usage.
		return opts, usageError("")
	}
	if fs.NArg() > 0 {
		if !commandNames[fs.Arg(0)] {
			fs.Usage()
			return opts, usageError("unexpected argument: " + fs.Arg(0))
		}
		opts.command = fs.Args()
	}
	return opts, nil
}

// withoutPaths are the arguments for the log: names of files stay out of it.
func withoutPaths(args []string) []string {
	out := slices.Clone(args)
	for i, a := range out {
		if strings.HasPrefix(strings.TrimLeft(a, "-"), openwith.Flag+"=") {
			out[i] = "-" + openwith.Flag + "=..."
		}
	}
	return out
}

// pageAt is the address of the page that goes to the file or folder path.
// What stands behind # never leaves the browser.
func pageAt(address, path string) string {
	if path = openwith.Path(path); path == "" {
		return address
	}
	return address + "#open=" + url.QueryEscape(path)
}

func reportConfig(out *output, logger *slog.Logger, path string, l configLoad) {
	if l.Created {
		out.Info("Settings file created with default values: " + path)
		logger.Info("config created", "path", path)
	}
	for _, key := range l.Added {
		out.Info("New setting added to " + path + ": " + key + " (a copy of the old file is next to it, ending in .bak)")
		logger.Info("config key added", "key", key)
	}
	for _, w := range l.Warnings {
		out.Warn(w)
		logger.Warn("config", "problem", w)
	}
}
