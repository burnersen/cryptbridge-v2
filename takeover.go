// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/burnersen/CryptCentral/internal/rcloneconf"
)

// The commands the server setup uses to take over a server of the first
// CryptBridge and to move to a new server (linux/setup.sh):
//
//	cryptcentral import FILE [NAME]   the clouds and vaults of an rclone configuration
//	cryptcentral uploads             waits until every file is in its vault

// The names the first CryptBridge gives the two remotes of a vault in its
// configuration (/etc/cryptbridge/rclone/N.conf).
const (
	firstCloudRemote = "cbcloud"
	firstVaultRemote = "cbvault"
)

// uploadsEvery: how often "uploads" asks again.
const uploadsEvery = 2 * time.Second

// maxImportFile: an rclone configuration is small; more is no configuration.
const maxImportFile = 1 << 20

// importCommand imports an rclone configuration (FILE, or "-" for the
// input) into the running program, which checks the keys of every vault.
// NAME names the vault of a configuration of the first CryptBridge, which
// must hold files (an empty folder means the vault moved).
func (c *cli) importCommand(args []string) error {
	rest := args
	if len(rest) < 1 || len(rest) > 2 {
		return usageError("use: " + appID + " import FILE [NAME]   (FILE: an rclone configuration, - for the input)")
	}
	text, err := c.readConf(rest[0])
	if err != nil {
		return err
	}
	if len(rest) == 2 {
		if text, err = firstCryptBridgeNames(text, rest[1]); err != nil {
			return userError(err, c.t("This is no configuration of a vault of the first CryptBridge.",
				"Das ist keine Konfiguration eines Tresors der ersten CryptBridge."),
				c.t("Without a name, any rclone configuration is taken as it is.", "Ohne Namen wird jede rclone-Konfiguration so übernommen, wie sie ist."))
		}
	}
	st, err := c.statusOrErr()
	if err != nil {
		return err
	}
	if err := c.needUnlocked(st); err != nil {
		return err
	}
	c.out.Info(c.t("Checking the keys in the cloud …", "Prüfe die Schlüssel in der Cloud …"))
	res, err := c.client.Import(c.ctx, text, len(rest) == 2)
	if err != nil {
		return c.explain(err)
	}
	for _, name := range res.Clouds {
		c.out.OK(c.t("Cloud connection added: "+name, "Cloud-Verbindung hinzugefügt: "+name))
	}
	for _, v := range res.Vaults {
		c.out.OK(c.t("Vault added: "+v.Name, "Tresor hinzugefügt: "+v.Name))
	}
	for _, s := range res.Skipped {
		c.out.Warn(c.t(s.Name+" was not taken: ", s.Name+" wurde nicht übernommen: ") + c.say(s.Reason, nil))
	}
	if len(res.Skipped) > 0 {
		return userError(nil, c.t("Not everything was taken.", "Nicht alles wurde übernommen."),
			c.t("The reasons are above.", "Die Gründe stehen oben."))
	}
	if len(res.Clouds) == 0 && len(res.Vaults) == 0 {
		c.out.Info(c.t("Nothing new in it: everything is there already.", "Nichts Neues darin: alles ist schon da."))
	}
	return nil
}

// readConf reads the configuration from a file or, for "-", the input.
func (c *cli) readConf(name string) (string, error) {
	var r io.Reader = c.in
	if name != "-" {
		f, err := os.Open(name)
		if err != nil {
			return "", userError(err, c.t("The file "+name+" cannot be read.", "Die Datei "+name+" lässt sich nicht lesen."),
				c.t("Check the name and that you may read it (sudo).", "Prüfe den Namen und ob du sie lesen darfst (sudo)."))
		}
		defer f.Close()
		r = f
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxImportFile+1))
	if err == nil && len(raw) > maxImportFile {
		err = errors.New("larger than an rclone configuration")
	}
	if err != nil {
		return "", userError(err, c.t("The configuration cannot be read.", "Die Konfiguration lässt sich nicht lesen."), "")
	}
	return string(raw), nil
}

// firstCryptBridgeNames gives the two remotes of a vault of the first
// CryptBridge ([cbcloud] and [cbvault]) the names they get here: the cloud
// connection its service ("pcloud", "drive"), the vault NAME.
func firstCryptBridgeNames(text, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "[]\r\n") {
		return "", errors.New("the name of a vault cannot be empty or hold [ ]")
	}
	sections, err := rcloneconf.Parse(text)
	if err != nil {
		return "", err
	}
	vault, cloud := sections[firstVaultRemote], sections[firstCloudRemote]
	if vault == nil || vault["type"] != "crypt" || cloud == nil {
		return "", errors.New("no [cbvault] on top of a [cbcloud]")
	}
	cloudName := cloud["type"]
	if cloudName == name || cloudName == "crypt" {
		cloudName += "-cloud"
	}
	remote, path := rcloneconf.SplitRemotePath(vault["remote"])
	if remote != firstCloudRemote {
		return "", errors.New("the vault does not lie in [cbcloud]")
	}
	vault["remote"] = cloudName + ":" + path
	delete(sections, firstVaultRemote)
	delete(sections, firstCloudRemote)
	if sections[cloudName] != nil || sections[name] != nil {
		return "", errors.New("the configuration holds the new names already")
	}
	sections[cloudName], sections[name] = cloud, vault
	return rcloneconf.Format(sections), nil
}

// uploads waits until no file of any vault waits for its upload: before a
// server is moved, or a vault removed. Ctrl+C stops waiting.
func (c *cli) uploads() error {
	last := -1
	for {
		st, err := c.statusOrErr()
		if err != nil {
			return err
		}
		if err := c.needUnlocked(st); err != nil {
			return err
		}
		_, moving, waiting := st.Up()
		failed := 0
		for _, v := range st.Vaults {
			failed += v.Uploads.Failed
		}
		n := moving + waiting
		if n == 0 {
			c.out.OK(c.t("Every file is in its vault.", "Alle Dateien sind in ihrem Tresor."))
			return nil
		}
		if n != last {
			line := c.trafficLine(st)
			if failed > 0 {
				line += c.t(" ("+strconv.Itoa(failed)+" failed, rclone tries again)", " ("+strconv.Itoa(failed)+" fehlgeschlagen, rclone versucht es wieder)")
			}
			fmt.Fprintln(c.stdout, "    "+line)
			last = n
		}
		select {
		case <-c.ctx.Done():
			return userError(c.ctx.Err(), c.t("Stopped waiting: "+strconv.Itoa(n)+" files still wait for their upload.",
				"Warten abgebrochen: "+strconv.Itoa(n)+" Dateien warten noch auf das Hochladen."),
				c.t("They are uploaded while the program runs.", "Sie werden hochgeladen, solange das Programm läuft."))
		case <-time.After(uploadsEvery):
		}
	}
}
