// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strings"

	"golang.org/x/term"

	"github.com/burnersen/cryptbridge-v2/internal/browsers"
	"github.com/burnersen/cryptbridge-v2/internal/control"
	"github.com/burnersen/cryptbridge-v2/internal/tray"
	"github.com/burnersen/cryptbridge-v2/internal/userr"
	"github.com/burnersen/cryptbridge-v2/internal/web"
)

// The commands of the program in a terminal, for a server most of all:
//
//	cryptbridge-v2                    the menu, when the program runs already (the service)
//	cryptbridge-v2 menu               the menu
//	cryptbridge-v2 status             the status of every vault and of streaming, once
//	cryptbridge-v2 traffic            what goes up and down, live
//	cryptbridge-v2 vault on|off NAME  a vault's folder on or off (also after a restart)
//	cryptbridge-v2 vault remove NAME  a vault off this computer (nothing in the cloud is touched)
//	cryptbridge-v2 vault export|import FILE  vaults with their clouds into a file and back (exportcmd.go)
//	cryptbridge-v2 streaming on|off   the access from other devices (page and WebDAV)
//	cryptbridge-v2 2fa [off NAME]     who has a second step at the sign-in; off when a phone is gone (NAME: master or an account)
//	cryptbridge-v2 tray               the tray icon of a server's desktop
//	cryptbridge-v2 open               the page in the browser, with its key (an icon of the desktop)
//	cryptbridge-v2 install            this computer's desktop: the start menu, the icon (install.go)
//	cryptbridge-v2 setup [COMMAND]    the server setup, built into the program (setupscript.go)
//	cryptbridge-v2 uninstall          the server setup's uninstall, or the desktop's (install.go)
//	cryptbridge-v2 import, uploads    for the setup: taking over a server, moving (takeover.go)
//
// They talk to the running program through its control door (package
// control); none of them starts the program itself.

// commandNames are the first words the program takes as a command.
var commandNames = map[string]bool{"menu": true, "status": true, "traffic": true, "vault": true,
	"streaming": true, "2fa": true, "tray": true, "open": true, "setup": true, "setup-script": true,
	"install": true, "uninstall": true,
	"import": true, "uploads": true, "report": true}

// The setup of a server (linux/setup.sh) and where it keeps its answers.
const (
	setupCommand   = "cryptbridge-v2-setup"
	setupInstalled = "/usr/local/sbin/cryptbridge-v2-setup"
	setupSettings  = "/etc/cryptbridge-v2/settings"
)

// stdin is where answers come from; tests replace it.
var stdin io.Reader = os.Stdin

// cli is what a command works with.
type cli struct {
	ctx    context.Context
	out    *output
	stdout io.Writer
	in     *bufio.Reader
	de     bool   // German texts
	socket string // the control door of the program
	owner  string // the user the program runs as, when known from the setup
	client *control.Client
}

func newCLI(ctx context.Context, out *output, stdout io.Writer, paths appPaths) *cli {
	c := &cli{ctx: ctx, out: out, stdout: stdout, in: bufio.NewReader(stdin), de: tray.German()}
	c.socket, c.owner = controlSocket(paths)
	c.client = control.Dial(c.socket)
	return c
}

// t picks the text in the language of the terminal.
func (c *cli) t(en, de string) string {
	if c.de {
		return de
	}
	return en
}

// controlSocket is the door of the program to talk to: root (sudo) talks to
// the program of the user the server setup named, everyone else to their
// own program.
func controlSocket(paths appPaths) (socket, owner string) {
	owner = setupUser(setupSettings)
	if os.Geteuid() == 0 && owner != "" {
		if u, err := user.Lookup(owner); err == nil && u.HomeDir != "" {
			return control.SocketPath(filepath.Join(u.HomeDir, ".local", "state", appID)), owner
		}
	}
	return control.SocketPath(paths.DataDir), owner
}

// setupUser reads the user of the program from the answers of the server
// setup ("" when there is no setup). setup.sh writes the value with %q; a
// user name needs no quotes.
func setupUser(file string) string {
	raw, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "CB2_USER="); ok {
			return strings.Trim(v, `'"`)
		}
	}
	return ""
}

// menuWanted: a plain start in a terminal while the program runs already
// (the service of a server) opens the menu instead of a second copy.
func menuWanted(args []string, paths appPaths) bool {
	if !plainStartInTerminal(args) {
		return false
	}
	socket, _ := controlSocket(paths)
	ctx, cancel := context.WithTimeout(context.Background(), menuProbe)
	defer cancel()
	_, err := control.Dial(socket).Status(ctx)
	return err == nil
}

func plainStartInTerminal(args []string) bool {
	return len(args) == 0 && control.Supported() && isTerminal(os.Stdin) && isTerminal(os.Stdout)
}

// serverStartRefused: on a server the program runs as its service only. A
// plain start in a terminal while the service is down would make a copy of
// its own (as root: with a keyring of root's), so it explains instead.
func serverStartRefused(args []string, settings string) error {
	owner := setupUser(settings)
	if owner == "" || !plainStartInTerminal(args) {
		return nil
	}
	return userError(nil, "The service of CryptBridge-v2 does not run (on this server the program runs as the service of "+owner+").",
		"Start it with: sudo systemctl start cryptbridge-v2   (what went wrong: journalctl -u cryptbridge-v2)")
}

func isTerminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

// runCommand runs a command and returns what finish shows.
func runCommand(ctx context.Context, args []string, out *output, stdout io.Writer, paths appPaths) error {
	if !control.Supported() {
		return userError(nil, "The commands "+strings.Join(args, " ")+" are only on Linux.",
			"On Windows the tray icon and the page have everything.")
	}
	c := newCLI(ctx, out, stdout, paths)
	switch args[0] {
	case "menu":
		return c.noMore(args, 1, c.menu)
	case "status":
		return c.noMore(args, 1, c.status)
	case "traffic":
		return c.noMore(args, 1, c.traffic)
	case "tray":
		return c.noMore(args, 1, c.trayIcon)
	case "open":
		return c.noMore(args, 1, c.openPage)
	case "setup":
		return c.runSetup(args[1:]...)
	case "setup-script":
		return c.noMore(args, 1, c.printSetupScript)
	case "install":
		return c.noMore(args, 1, c.install)
	case "uninstall":
		return c.noMore(args, 1, c.uninstall)
	case "streaming":
		if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
			return usageError("use: " + appID + " streaming on|off")
		}
		return c.setStreaming(args[1] == "on")
	case "2fa":
		return c.second(args[1:])
	case "vault":
		return c.vaultCommand(args[1:])
	case "import":
		return c.importCommand(args[1:])
	case "uploads":
		return c.noMore(args, 1, c.uploads)
	case "report":
		return c.noMore(args, 1, func() error { return c.report(paths) })
	}
	return usageError("unknown command: " + args[0])
}

func (c *cli) noMore(args []string, n int, f func() error) error {
	if len(args) > n {
		return usageError("unexpected argument: " + args[n])
	}
	return f()
}

func (c *cli) vaultCommand(args []string) error {
	if len(args) == 0 {
		return c.status()
	}
	switch args[0] {
	case "export":
		return c.exportVaults(args[1:])
	case "import":
		return c.importVaults(args[1:])
	}
	if len(args) != 2 || (args[0] != "on" && args[0] != "off" && args[0] != "remove") {
		return usageError("use: " + appID + " vault on|off|remove NAME (a name with spaces in quotes), vault export FILE [NAME ...], vault import FILE")
	}
	st, err := c.statusOrErr()
	if err != nil {
		return err
	}
	v, err := c.findVault(st, args[1])
	if err != nil {
		return err
	}
	if args[0] == "remove" {
		return c.remove(v)
	}
	return c.switchVault(v, args[0] == "on")
}

// statusOrErr asks the program for its status; an error explains what to
// do when it cannot be reached.
func (c *cli) statusOrErr() (control.Status, error) {
	st, err := c.client.Status(c.ctx)
	if err != nil {
		return st, c.explain(err)
	}
	return st, nil
}

// explain turns an error of the door into one for the user, in the
// language of the terminal.
func (c *cli) explain(err error) error {
	if errors.Is(err, control.ErrNotRunning) {
		me, _ := user.Current()
		switch {
		case c.owner != "" && me != nil && me.Username != c.owner && os.Geteuid() != 0:
			return userError(err, c.t("The program runs as the user "+c.owner+".", "Das Programm läuft als Benutzer "+c.owner+"."),
				c.t("Run this as "+c.owner+", or with sudo.", "Starte das als "+c.owner+" oder mit sudo."))
		case c.owner != "":
			return userError(err, c.t("The service of CryptBridge-v2 does not answer.", "Der Dienst von CryptBridge-v2 antwortet nicht."),
				c.t("See: systemctl status cryptbridge-v2 (start it with: sudo systemctl start cryptbridge-v2)",
					"Siehe: systemctl status cryptbridge-v2 (starten mit: sudo systemctl start cryptbridge-v2)"))
		}
		return userError(err, c.t("CryptBridge-v2 does not run.", "CryptBridge-v2 läuft nicht."),
			c.t("Start it first (or on a server: sudo systemctl start cryptbridge-v2).",
				"Starte es zuerst (auf einem Server: sudo systemctl start cryptbridge-v2)."))
	}
	if ue, ok := userr.As(err); ok {
		return userError(err, c.say(ue.Msg, ue.Args), c.say(ue.Hint, ue.Args))
	}
	return err
}

// say gives a text of the program (userr) in the language of the
// terminal, with its arguments filled in.
func (c *cli) say(text string, args map[string]string) string {
	if c.de {
		if table, err := web.German(); err == nil && table[text] != "" {
			text = table[text]
		}
	}
	for k, v := range args {
		text = strings.ReplaceAll(text, "{"+k+"}", v)
	}
	return text
}

// findVault finds a vault by its name (any case) or its ID.
func (c *cli) findVault(st control.Status, name string) (control.Vault, error) {
	for _, v := range st.Vaults {
		if v.ID == name || strings.EqualFold(v.Name, name) {
			return v, nil
		}
	}
	names := make([]string, 0, len(st.Vaults))
	for _, v := range st.Vaults {
		names = append(names, `"`+v.Name+`"`)
	}
	if len(names) == 0 {
		return control.Vault{}, userError(nil, c.t("There is no vault yet.", "Es gibt noch keinen Tresor."),
			c.t("Add one on the page.", "Füge einen auf der Seite hinzu."))
	}
	return control.Vault{}, userError(nil, c.t("No vault is called \""+name+"\".", "Kein Tresor heißt \""+name+"\"."),
		c.t("The vaults: ", "Die Tresore: ")+strings.Join(names, ", "))
}

// needUnlocked: switching needs an open keyring.
func (c *cli) needUnlocked(st control.Status) error {
	if st.Unlocked {
		return nil
	}
	return userError(nil, c.t("The program is locked.", "Das Programm ist gesperrt."),
		c.t("Unlock it on the page with the master password; for a service after a reboot: sudo cryptbridge-v2-setup master",
			"Entsperre es auf der Seite mit dem Masterpasswort; für den Dienst nach einem Neustart: sudo cryptbridge-v2-setup master"))
}

func (c *cli) switchVault(v control.Vault, on bool) error {
	if on {
		c.out.Info(c.t("Connecting "+v.Name+" …", "Verbinde "+v.Name+" …"))
	}
	if err := c.client.SetVault(c.ctx, v.ID, on); err != nil {
		return c.explain(err)
	}
	if on {
		c.out.OK(c.t(v.Name+" is on: "+c.home(v.Mount)+" (also after a restart)", v.Name+" ist an: "+c.home(v.Mount)+" (auch nach einem Neustart)"))
	} else {
		c.out.OK(c.t(v.Name+" is off (also after a restart). Files still on their way go on uploading.",
			v.Name+" ist aus (auch nach einem Neustart). Dateien, die noch unterwegs sind, werden weiter hochgeladen."))
	}
	return nil
}

// remove asks first, and again when files wait for their upload.
func (c *cli) remove(v control.Vault) error {
	fmt.Fprintln(c.stdout, c.t("Removes "+v.Name+" from this computer: its key, its folder, its ticks in the accounts.",
		"Entfernt "+v.Name+" von diesem Computer: seinen Schlüssel, seinen Ordner, seine Haken in den Konten."))
	fmt.Fprintln(c.stdout, c.t("The vault itself and its files ("+v.Where+") stay untouched. Adding it again needs its keys.",
		"Der Tresor selbst und seine Dateien ("+v.Where+") bleiben unberührt. Wieder hinzufügen geht nur mit seinen Schlüsseln."))
	if !c.confirm(c.t("Remove "+v.Name+"?", v.Name+" entfernen?"), false) {
		return nil
	}
	err := c.client.Remove(c.ctx, v.ID, false)
	if ue, ok := userr.As(err); ok && ue.Args["files"] != "" {
		c.out.Warn(c.say(ue.Msg, ue.Args))
		c.out.Hint(c.say(ue.Hint, ue.Args))
		if !c.confirm(c.t("Remove it anyway?", "Trotzdem entfernen?"), false) {
			return nil
		}
		err = c.client.Remove(c.ctx, v.ID, true)
	}
	if err != nil {
		return c.explain(err)
	}
	c.out.OK(c.t(v.Name+" removed from this computer.", v.Name+" von diesem Computer entfernt."))
	return nil
}

func (c *cli) setStreaming(on bool) error {
	if err := c.client.SetRemote(c.ctx, on); err != nil {
		return c.explain(err)
	}
	if on {
		c.out.OK(c.t("Streaming is on: the page for accounts and WebDAV answer again.", "Streaming ist an: die Seite für Konten und WebDAV antworten wieder."))
	} else {
		c.out.OK(c.t("Streaming is off, also after a restart: other devices and video players cannot get in. The vault folders keep working.",
			"Streaming ist aus, auch nach einem Neustart: andere Geräte und Videoplayer kommen nicht rein. Die Tresorordner laufen weiter."))
	}
	return nil
}

// second shows who has a second step at the sign-in from other devices, or
// switches one off ("master" is the owner).
func (c *cli) second(args []string) error {
	if len(args) >= 2 && args[0] == "off" {
		name := strings.Join(args[1:], " ")
		if err := c.client.SecondOff(c.ctx, strings.EqualFold(name, "master"), name); err != nil {
			return c.explain(err)
		}
		c.out.OK(c.t("The second step of "+name+" is off. The password alone is enough again; it can be set up anew on the page.",
			"Der zweite Schritt von "+name+" ist aus. Das Passwort allein reicht wieder, auf der Seite lässt er sich neu einrichten."))
		return nil
	}
	if len(args) != 0 {
		return usageError("use: " + appID + " 2fa, or: " + appID + " 2fa off master|NAME")
	}
	s, err := c.client.Second(c.ctx)
	if err != nil {
		return c.explain(err)
	}
	line := func(name string, on, must bool) {
		state := c.t("off", "aus")
		if on {
			state = c.t("on", "an")
		} else if must {
			state = c.t("off, will be asked to set it up", "aus, muss ihn noch einrichten")
		}
		fmt.Fprintf(c.stdout, "    %-24s %s\n", name, state)
	}
	line("master", s.Owner, false)
	for _, a := range s.Accounts {
		line(a.Name, a.On, a.Must)
	}
	return nil
}

// openPage opens the page of the running program in the browser: the lock
// screen, or the door of a new browser, asks for the master password.
func (c *cli) openPage() error {
	st, err := c.statusOrErr()
	if err != nil {
		return err
	}
	if err := browsers.Open(st.URL, ""); err != nil {
		return userError(err, c.t("No browser could be opened.", "Es ließ sich kein Browser öffnen."),
			c.t("Open this address yourself: ", "Öffne diese Adresse selbst: ")+strings.SplitN(st.URL, "?", 2)[0])
	}
	return nil
}

// confirm asks a yes/no question; def is the answer of a plain Enter.
func (c *cli) confirm(question string, def bool) bool {
	hint := c.t(" [y/N] ", " [j/N] ")
	if def {
		hint = c.t(" [Y/n] ", " [J/n] ")
	}
	fmt.Fprint(c.stdout, "    "+question+hint)
	answer, err := c.readLine()
	if err != nil {
		return false
	}
	if answer == "" {
		return def
	}
	return strings.ContainsAny(answer[:1], "yYjJ")
}

// readLine reads one answer; io.EOF when the input has ended.
func (c *cli) readLine() (string, error) {
	line, err := c.in.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// home writes a path below the home folder with ~.
func (c *cli) home(path string) string {
	if h, err := os.UserHomeDir(); err == nil && h != "" && os.Geteuid() != 0 {
		if rest, ok := strings.CutPrefix(path, h+string(filepath.Separator)); ok {
			return "~/" + rest
		}
	}
	return path
}
