// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/burnersen/cryptbridge-v2/internal/atomicfile"
	"github.com/burnersen/cryptbridge-v2/internal/autostart"
	"github.com/burnersen/cryptbridge-v2/internal/web"
)

// The installation on a Linux desktop, for the user alone (no sudo):
//
//	./cryptbridge-v2 install     the file goes to ~/.local/bin, the program into the
//	                             start menu with its icon, then it starts
//	cryptbridge-v2 uninstall     takes it out again (keyring, settings and vaults stay)
//
// A server is set up by "cryptbridge-v2 setup" instead (setupscript.go).
// The program's own update replaces the file in ~/.local/bin, which the
// user may write, and the start with the computer follows the file there
// by itself (autostart.Entry.Refresh).

// installMark is in the start menu entry the program wrote itself.
const installMark = "X-CryptBridge-v2-Installed=true"

// desktopPlaces are the files of an installation on a desktop.
type desktopPlaces struct {
	Bin   string // the program
	Entry string // the entry of the start menu
	Icon  string // its picture
}

func desktopInstallPlaces() (desktopPlaces, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return desktopPlaces{}, errors.New("no home folder")
	}
	data := filepath.Join(home, ".local", "share")
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		data = d
	}
	return desktopPlaces{
		Bin:   filepath.Join(home, ".local", "bin", appID),
		Entry: filepath.Join(data, "applications", appID+".desktop"),
		Icon:  filepath.Join(data, "icons", "hicolor", "512x512", "apps", appID+".png"),
	}, nil
}

// desktopQuote writes a path for the Exec key of a desktop file: in double
// quotes, with ", `, $ and \ escaped (Desktop Entry Specification).
func desktopQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`)
	return `"` + r.Replace(s) + `"`
}

// startMenuEntry is the desktop file of the start menu.
func startMenuEntry(p desktopPlaces) string {
	return "[Desktop Entry]\n" +
		"Version=1.0\n" +
		"Type=Application\n" +
		"Name=" + appName + "\n" +
		"GenericName=Encrypted vaults\n" +
		"GenericName[de]=Verschlüsselte Tresore\n" +
		"Comment=Your rclone crypt vaults in the browser: player, files, clouds, drives\n" +
		"Comment[de]=Deine rclone-crypt-Tresore im Browser: Player, Dateien, Clouds, Laufwerke\n" +
		"Exec=" + desktopQuote(p.Bin) + "\n" +
		"Icon=" + p.Icon + "\n" +
		"Terminal=false\n" +
		"Categories=Utility;\n" +
		"Keywords=rclone;crypt;vault;cloud;player;\n" +
		"StartupNotify=false\n" +
		installMark + "\n"
}

// hasDesktop reports whether this computer has a graphical desktop: a
// session to choose at sign-in, or one running now.
func hasDesktop(root string) bool {
	for _, d := range []string{"usr/share/xsessions", "usr/share/wayland-sessions"} {
		if m, _ := filepath.Glob(filepath.Join(root, d, "*.desktop")); len(m) > 0 {
			return true
		}
	}
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

// install puts the program into the start menu of this user.
func (c *cli) install() error {
	if os.Geteuid() == 0 {
		return userError(nil, c.t("Please install without sudo: the program is installed for your user.",
			"Bitte ohne sudo installieren: das Programm wird für deinen Benutzer installiert."),
			c.t("For a server: ./cryptbridge-v2 setup", "Für einen Server: ./cryptbridge-v2 setup"))
	}
	if c.owner != "" {
		return userError(nil, c.t("This computer is set up as a server: the setup installs and updates the program here.",
			"Dieser Rechner ist als Server eingerichtet: hier installiert und aktualisiert das Setup das Programm."),
			"sudo cryptbridge-v2-setup")
	}
	if !hasDesktop("/") {
		fmt.Fprintln(c.stdout, c.t("    No desktop was found on this computer.", "    Auf diesem Rechner wurde kein Desktop gefunden."))
		if c.confirm(c.t("Set it up as a server instead (service, HTTPS, opens after a reboot)?",
			"Stattdessen als Server einrichten (Dienst, HTTPS, öffnet nach einem Neustart)?"), true) {
			return c.runSetup()
		}
	}
	exe, err := programFile()
	if err != nil {
		return userError(err, c.t("The program cannot find its own file.", "Das Programm findet seine eigene Datei nicht."), "")
	}
	p, err := desktopInstallPlaces()
	if err != nil {
		return userError(err, c.t("Your home folder was not found.", "Dein Home-Ordner wurde nicht gefunden."), "")
	}
	moved, err := placeProgram(exe, p.Bin)
	if err != nil {
		return userError(err, c.t("The program could not be put into ", "Das Programm ließ sich nicht ablegen in ")+filepath.Dir(p.Bin), "")
	}
	if err := writeStartMenu(p); err != nil {
		return userError(err, c.t("The start menu entry could not be written.", "Der Eintrag im Startmenü ließ sich nicht schreiben."), p.Entry)
	}
	// The menus of most desktops see a new entry by themselves; this only
	// helps the ones that keep a cache. Its outcome changes nothing.
	if tool, err := exec.LookPath("update-desktop-database"); err == nil {
		_ = exec.CommandContext(c.ctx, tool, filepath.Dir(p.Entry)).Run() // ignore: see above
	}
	fmt.Fprintln(c.stdout, "  ✓ "+c.t("Installed: ", "Installiert: ")+c.home(p.Bin))
	fmt.Fprintln(c.stdout, "  ✓ "+c.t("In the start menu: ", "Im Startmenü: ")+appName)
	if moved != "" {
		fmt.Fprintln(c.stdout, "    "+c.t("The downloaded file was moved there: ", "Die heruntergeladene Datei wurde dorthin verschoben: ")+moved)
	}
	if !inPath(filepath.Dir(p.Bin)) {
		fmt.Fprintln(c.stdout, "    "+c.t("The command cryptbridge-v2 works in a terminal after the next sign-in.",
			"Der Befehl cryptbridge-v2 geht im Terminal nach der nächsten Anmeldung."))
	}
	fmt.Fprintln(c.stdout, "    "+c.t("To remove it again: cryptbridge-v2 uninstall", "Zum Entfernen: cryptbridge-v2 uninstall"))
	if c.programRuns() {
		if exe == p.Bin {
			fmt.Fprintln(c.stdout, "    "+c.t("The program runs already.", "Das Programm läuft schon."))
		} else {
			fmt.Fprintln(c.stdout, "    "+c.t("The program runs already. End it once (tray icon > End) and start it from the start menu, then the installed one runs.",
				"Das Programm läuft schon. Beende es einmal (Tray-Symbol > Beenden) und starte es aus dem Startmenü, dann läuft das installierte."))
		}
		return nil
	}
	if err := startOnItsOwn(p.Bin); err != nil {
		return userError(err, c.t("The program could not be started.", "Das Programm ließ sich nicht starten."),
			c.t("Start it from the start menu.", "Starte es aus dem Startmenü."))
	}
	fmt.Fprintln(c.stdout, "  ✓ "+c.t("Started: the page opens in the browser.", "Gestartet: die Seite öffnet sich im Browser."))
	return nil
}

// placeProgram puts the program file at bin. A download is moved there
// (nothing stays behind); a file that cannot be moved is copied. moved is
// the place the file came from when it was not there already.
func placeProgram(exe, bin string) (moved string, err error) {
	if exe == bin {
		return "", nil
	}
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		return "", err
	}
	// A program of before stays for "Bring back the version before".
	if _, err := os.Stat(bin); err == nil && !sameContent(exe, bin) {
		if err := copyFile(bin, bin+".bak"); err != nil {
			return "", err
		}
	}
	if err := os.Rename(exe, bin); err == nil {
		return exe, os.Chmod(bin, 0o755)
	}
	// Another file system (a stick, another partition): copy, then the
	// download goes if it may.
	if err := copyFile(exe, bin); err != nil {
		return "", err
	}
	if err := os.Remove(exe); err != nil {
		return "", nil //nolint:nilerr // the copy is installed; the download only stays where it was
	}
	return exe, nil
}

// copyFile writes a copy under a temporary name, then renames it.
func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close() // read only
	tmp := to + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()    // the copy failed already
		os.Remove(tmp) // a part of a copy is no use
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp) // a part of a copy is no use
		return err
	}
	return os.Rename(tmp, to)
}

func writeStartMenu(p desktopPlaces) error {
	icon, _, ok := web.Asset("icon-512.png")
	if !ok {
		return errors.New("icon missing")
	}
	if err := os.MkdirAll(filepath.Dir(p.Icon), 0o755); err != nil {
		return err
	}
	if err := atomicfile.Write(p.Icon, icon, 0o644); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.Entry), 0o755); err != nil {
		return err
	}
	return atomicfile.Write(p.Entry, []byte(startMenuEntry(p)), 0o644)
}

func inPath(dir string) bool {
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.Clean(d) == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

// programRuns asks the control door of this user's program.
func (c *cli) programRuns() bool {
	_, err := c.client.Status(c.ctx)
	return err == nil
}

// startOnItsOwn starts the program: it goes on when this
// terminal closes.
func startOnItsOwn(bin string) error {
	cmd := exec.Command(bin)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	// Not waited for: it runs on. Release frees what Go keeps of it.
	return cmd.Process.Release()
}

// uninstall takes out what was installed: the server setup's uninstall on
// a server, else the installation on this desktop.
func (c *cli) uninstall() error {
	if c.owner != "" || installedSetup() != "" {
		return c.runSetup("uninstall")
	}
	p, err := desktopInstallPlaces()
	if err != nil {
		return userError(err, c.t("Your home folder was not found.", "Dein Home-Ordner wurde nicht gefunden."), "")
	}
	raw, err := os.ReadFile(p.Entry)
	if err != nil || !strings.Contains(string(raw), installMark) {
		return userError(nil, c.t("CryptBridge-v2 is not installed for this user.", "CryptBridge-v2 ist für diesen Benutzer nicht installiert."),
			c.t("A program file that was only downloaded is removed by deleting it.", "Eine nur heruntergeladene Programmdatei entfernst du, indem du sie löschst."))
	}
	if c.programRuns() {
		return userError(nil, c.t("The program still runs.", "Das Programm läuft noch."),
			c.t("End it first (tray icon > End, or Menu > End the program on the page), then run this again.",
				"Beende es zuerst (Tray-Symbol > Beenden, oder Menü > Programm beenden auf der Seite), dann führe das noch einmal aus."))
	}
	fmt.Fprintln(c.stdout, "    "+c.t("Removes the program, its start menu entry and the start with the computer.",
		"Entfernt das Programm, seinen Eintrag im Startmenü und den Start mit dem Computer."))
	fmt.Fprintln(c.stdout, "    "+c.t("Stays: your vaults, and the keyring and settings (~/.config/cryptbridge-v2, ~/.local/state/cryptbridge-v2).",
		"Bleibt: deine Tresore, und Schlüsselbund und Einstellungen (~/.config/cryptbridge-v2, ~/.local/state/cryptbridge-v2)."))
	if !c.confirm(c.t("Uninstall CryptBridge-v2?", "CryptBridge-v2 deinstallieren?"), false) {
		return nil
	}
	var failed []string
	for _, f := range []string{p.Entry, p.Icon, p.Bin, p.Bin + ".bak"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, f)
		}
	}
	if err := (autostart.Entry{Name: appName}).Set(false); err != nil {
		failed = append(failed, c.t("the start with the computer", "der Start mit dem Computer"))
	}
	if len(failed) > 0 {
		return userError(nil, c.t("Not everything could be removed: ", "Nicht alles ließ sich entfernen: ")+strings.Join(failed, ", "), "")
	}
	fmt.Fprintln(c.stdout, "  ✓ "+c.t("CryptBridge-v2 removed", "CryptBridge-v2 entfernt"))
	return nil
}
