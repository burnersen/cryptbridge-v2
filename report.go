// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/burnersen/CryptCentral/internal/control"
	"github.com/burnersen/CryptCentral/internal/report"
)

// report writes the problem report into the current folder (else the home
// folder): from the running program, with what each of its parts waits
// for; when it does not run, only the end of its log.
func (c *cli) report(paths appPaths) error {
	now := time.Now()
	text, err := c.client.Report(c.ctx)
	if errors.Is(err, control.ErrNotRunning) {
		c.out.Warn(c.t("The program does not run: the report holds only the end of its log.",
			"Das Programm läuft nicht: Der Bericht enthält nur das Ende seines Logs."))
		var b bytes.Buffer
		err = report.Write(&b, report.Info{Version: version, LogFile: paths.LogFile}, now)
		text = b.Bytes()
	}
	if err != nil {
		return c.explain(err)
	}
	name := report.FileName(now)
	file := name
	if werr := os.WriteFile(file, text, 0o600); werr != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return userError(werr, "The report could not be saved", "Run the command in a folder you may write to.")
		}
		file = filepath.Join(home, name)
		if werr := os.WriteFile(file, text, 0o600); werr != nil {
			return userError(werr, "The report could not be saved", "Run the command in a folder you may write to.")
		}
	}
	if abs, aerr := filepath.Abs(file); aerr == nil {
		file = abs
	}
	c.out.OK(c.t("Problem report saved: ", "Fehlerbericht gespeichert: ") + file)
	c.out.Info(c.t("Names of files, folders, clouds and accounts, addresses and paths are taken out. Read it, then attach it to an issue: https://github.com/burnersen/CryptCentral/issues",
		"Namen von Dateien, Ordnern, Clouds und Konten, Adressen und Pfade sind herausgenommen. Lies ihn durch und häng ihn dann an ein Issue: https://github.com/burnersen/CryptCentral/issues"))
	return nil
}
