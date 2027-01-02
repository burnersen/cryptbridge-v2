// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/burnersen/CryptCentral/linux"
)

// The setup of a Linux server is a shell script (linux/setup.sh) that the
// program carries inside (package linux), so one downloaded file sets up a
// server:
//
//	./cryptcentral setup               a downloaded file: its own script, it installs itself
//	cryptcentral setup [COMMAND]       the installed program: the installed setup, as before
//	cryptcentral setup-script          prints the script (to read it, or bash -x for a look)
//
// The script gets the file of this program through CC_BINARY and installs
// it instead of downloading one, and installs itself as cryptcentral-setup
// (the update helper of the page and "sudo cryptcentral-setup" use it).

// binInstalled is where the setup puts the program (BIN_PATH of setup.sh).
const binInstalled = "/usr/local/bin/cryptcentral"

// programFile is the real path of this program's file.
func programFile() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return exe, nil
}

// installedSetup is the setup a server has installed ("" when none).
func installedSetup() string {
	if path, err := exec.LookPath(setupCommand); err == nil {
		return path
	}
	if _, err := os.Stat(setupInstalled); err == nil {
		return setupInstalled
	}
	return ""
}

// useBuiltInSetup: a program file that is not the installed one (a new
// download) brings its own setup, which must install it; so does a program
// without an installed setup.
func useBuiltInSetup(exe, installed string) bool {
	return exe != binInstalled || installed == ""
}

// setupCommandLine is what runs the built-in script: through sudo when this
// is not root, with the program file and the SSH port (sudo drops both from
// the environment; setup.sh keeps the port open in the firewall).
func setupCommandLine(script, exe string, euid int, sshConnection string, args []string) []string {
	env := []string{"CC_BINARY=" + exe}
	if f := strings.Fields(sshConnection); len(f) == 4 {
		env = append(env, "CC_SSH_PORT="+f[3])
	}
	line := append([]string{"env"}, env...)
	line = append(line, "bash", script)
	line = append(line, args...)
	if euid != 0 {
		line = append([]string{"sudo"}, line...)
	}
	return line
}

// runSetup runs the server setup in this terminal: the installed one for
// the installed program, else the one built in.
func (c *cli) runSetup(args ...string) error {
	exe, err := programFile()
	if err != nil {
		return userError(err, c.t("The program cannot find its own file.", "Das Programm findet seine eigene Datei nicht."), "")
	}
	installed := installedSetup()
	if !useBuiltInSetup(exe, installed) {
		line := append([]string{installed}, args...)
		if os.Geteuid() != 0 {
			line = append([]string{"sudo"}, line...)
		}
		return c.runSetupLine(line)
	}
	dir, err := os.MkdirTemp("", appID+"-setup-")
	if err != nil {
		return userError(err, c.t("The setup could not be prepared.", "Das Setup ließ sich nicht vorbereiten."), "")
	}
	defer os.RemoveAll(dir) // only the copy of the script
	// The name the script has in a release: it installs itself from here.
	script := filepath.Join(dir, appID+"-setup.sh")
	if err := os.WriteFile(script, linux.Setup, 0o700); err != nil {
		return userError(err, c.t("The setup could not be prepared.", "Das Setup ließ sich nicht vorbereiten."), "")
	}
	if err := c.runSetupLine(setupCommandLine(script, exe, os.Geteuid(), os.Getenv("SSH_CONNECTION"), args)); err != nil {
		return err
	}
	c.dropDownload(exe, args)
	return nil
}

func (c *cli) runSetupLine(line []string) error {
	cmd := exec.CommandContext(c.ctx, line[0], line[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			// The setup has told what went wrong itself.
			return userError(err, c.t("The setup ended with an error (see above).", "Das Setup endete mit einem Fehler (siehe oben)."), "")
		}
		return userError(err, c.t("The setup could not be started.", "Das Setup konnte nicht gestartet werden."), strings.Join(line, " "))
	}
	return nil
}

// dropDownload removes the downloaded file once the setup has installed
// the very same program: nothing is left lying around. Only after the
// commands that install the program, and only an exact copy.
func (c *cli) dropDownload(exe string, args []string) {
	if exe == binInstalled || (len(args) > 0 && args[0] != "setup" && args[0] != "update" && args[0] != "move") {
		return
	}
	if !sameContent(exe, binInstalled) {
		return
	}
	if err := os.Remove(exe); err != nil {
		return // the download only stays; nothing depends on it
	}
	fmt.Fprintln(c.stdout, c.t("    The downloaded file is installed now and was removed: "+exe,
		"    Die heruntergeladene Datei ist jetzt installiert und wurde entfernt: "+exe))
}

// sameContent reports whether two files hold the same bytes.
func sameContent(a, b string) bool {
	x, err := os.ReadFile(a)
	if err != nil {
		return false
	}
	y, err := os.ReadFile(b)
	return err == nil && bytes.Equal(x, y)
}

// printSetupScript writes the built-in setup to the terminal (or a file).
func (c *cli) printSetupScript() error {
	_, err := c.stdout.Write(linux.Setup)
	return err
}
