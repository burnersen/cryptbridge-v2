// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

// The export and import of vaults in a terminal (0.30), for a server
// without a browser:
//
//	cryptcentral vault export FILE [NAME ...]   the vaults (all when no name) into FILE
//	cryptcentral vault import FILE              the vaults of FILE into this program
//
// The program does the work (app/export.go); the terminal only asks for
// the passwords, without showing them.

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/burnersen/CryptCentral/internal/atomicfile"
	"github.com/burnersen/CryptCentral/internal/control"
)

// readSecret reads a password without showing it; from a pipe (tests,
// scripts) as a plain line.
func (c *cli) readSecret(prompt string) (string, error) {
	fmt.Fprint(c.stdout, "    "+prompt+" ")
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(c.stdout)
		return string(b), err
	}
	return c.readLine()
}

func (c *cli) exportVaults(args []string) error {
	if len(args) < 1 {
		return usageError("use: " + appID + " vault export FILE [NAME ...]")
	}
	file := args[0]
	if _, err := os.Stat(file); err == nil {
		return userError(nil, c.t("The file "+file+" exists already.", "Die Datei "+file+" gibt es schon."),
			c.t("Choose another name; nothing is written over.", "Wähle einen anderen Namen; nichts wird überschrieben."))
	}
	st, err := c.statusOrErr()
	if err != nil {
		return err
	}
	if err := c.needUnlocked(st); err != nil {
		return err
	}
	var ids, names []string
	if len(args) == 1 {
		for _, v := range st.Vaults {
			ids, names = append(ids, v.ID), append(names, v.Name)
		}
	}
	for _, name := range args[1:] {
		v, err := c.findVault(st, name)
		if err != nil {
			return err
		}
		ids, names = append(ids, v.ID), append(names, v.Name)
	}
	if len(ids) == 0 {
		return userError(nil, c.t("There is no vault yet.", "Es gibt noch keinen Tresor."), "")
	}
	fmt.Fprintln(c.stdout, c.t("Into the file: ", "In die Datei: ")+strings.Join(names, ", "))
	fmt.Fprintln(c.stdout, c.t("With their cloud connections and sign-ins. Accounts, portal logins and drives stay here.",
		"Mit ihren Cloud-Verbindungen und Anmeldungen. Konten, Portal-Logins und Laufwerke bleiben hier."))
	master, err := c.readSecret(c.t("Master password:", "Masterpasswort:"))
	if err != nil {
		return err
	}
	pass, err := c.readSecret(c.t("A password for the file (at least 8 characters):", "Ein Passwort für die Datei (mindestens 8 Zeichen):"))
	if err != nil {
		return err
	}
	again, err := c.readSecret(c.t("The same once more:", "Dasselbe noch einmal:"))
	if err != nil {
		return err
	}
	if pass != again {
		return userError(nil, c.t("The two passwords are not the same.", "Die beiden Passwörter sind nicht gleich."), c.t("Start again.", "Fang noch einmal an."))
	}
	f, err := c.client.Export(c.ctx, control.ExportRequest{IDs: ids, Master: master, Password: pass})
	if err != nil {
		return c.explain(err)
	}
	if err := atomicfile.Write(file, []byte(f.Content), 0o600); err != nil {
		return userError(err, c.t("The file could not be written.", "Die Datei konnte nicht geschrieben werden."), err.Error())
	}
	c.out.OK(c.t("Written: "+file, "Geschrieben: "+file))
	c.out.Hint(c.t("On the other computer: "+appID+" vault import FILE, or on the page: Settings > Import vaults. Keep the password apart from the file.",
		"Auf dem anderen Computer: "+appID+" vault import DATEI, oder auf der Seite: Einstellungen > Tresore importieren. Heb das Passwort getrennt von der Datei auf."))
	return nil
}

func (c *cli) importVaults(args []string) error {
	if len(args) != 1 {
		return usageError("use: " + appID + " vault import FILE")
	}
	raw, err := os.ReadFile(args[0])
	if err != nil {
		return userError(err, c.t("The file cannot be read.", "Die Datei kann nicht gelesen werden."), err.Error())
	}
	st, err := c.statusOrErr()
	if err != nil {
		return err
	}
	if err := c.needUnlocked(st); err != nil {
		return err
	}
	pass, err := c.readSecret(c.t("Password of the file:", "Passwort der Datei:"))
	if err != nil {
		return err
	}
	p, err := c.client.PeekFile(c.ctx, string(raw), pass)
	if err != nil {
		return c.explain(err)
	}
	var ids []string
	for _, v := range p.Vaults {
		mark := ""
		if v.Known {
			mark = c.t("  (here already)", "  (schon hier)")
		} else {
			ids = append(ids, v.ID)
		}
		fmt.Fprintf(c.stdout, "    %s  %s%s\n", v.Name, v.Where, mark)
	}
	if len(ids) == 0 {
		c.out.OK(c.t("Every vault of the file is here already.", "Jeder Tresor der Datei ist schon hier."))
		return nil
	}
	if !c.confirm(c.t(fmt.Sprintf("Add %d vaults?", len(ids)), fmt.Sprintf("%d Tresore hinzufügen?", len(ids))), true) {
		return nil
	}
	c.out.Info(c.t("Checking the keys of every vault …", "Prüfe die Schlüssel jedes Tresors …"))
	res, err := c.client.ImportFile(c.ctx, string(raw), pass, ids)
	if err != nil {
		return c.explain(err)
	}
	for _, v := range res.Vaults {
		c.out.OK(c.t("Added: ", "Hinzugefügt: ") + v.Name)
	}
	for _, s := range res.Skipped {
		c.out.Warn(s.Name + ": " + c.say(s.Reason, nil))
	}
	return nil
}
