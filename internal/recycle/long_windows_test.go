// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package recycle

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// restore lets Windows itself bring back what begins with name, as a click
// on "Restore" in the recycle bin does. It says from where it was deleted.
func restore(t *testing.T, name string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second) // a question of the Explorer would wait for ever
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", `[Console]::OutputEncoding=[Text.Encoding]::UTF8
foreach($i in @((New-Object -ComObject Shell.Application).Namespace(10).Items())){
  if($i.Name.StartsWith($env:CC_NAME)){
    Write-Output ($i.ExtendedProperty('System.Recycle.DeletedFrom') + '|' + $i.ExtendedProperty('System.Size'))
    $i.InvokeVerb('undelete'); Start-Sleep 2 } }`)
	cmd.WaitDelay = time.Second
	cmd.Env = append(os.Environ(), "CC_NAME="+name)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("powershell: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// A path longer than the shell can take (1.0.2, a film of the user): the
// file, and a folder that is short itself but holds such a file, go into the
// real recycle bin, and Windows brings them back.
func TestMoveLong(t *testing.T) {
	base := t.TempDir()
	if !Has(base) {
		t.Skip("no trash for the temporary folder here")
	}
	name := "CC test " + time.Now().Format("150405.000") + strings.Repeat(" long name ä", 9)
	folder := filepath.Join(base, name)
	file := filepath.Join(folder, "originals", name+" 1080p.mkv")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("film"), 0o600); err != nil {
		t.Fatal(err)
	}
	if utf16Len(file) <= maxPath || utf16Len(folder) >= maxPath {
		t.Fatalf("no test: %d and %d characters", utf16Len(file), utf16Len(folder))
	}
	for _, p := range []string{file, folder} {
		if err := Move(p); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("still there: %v", err)
		}
		if got, want := restore(t, name), filepath.Dir(p)+"|4"; got != want {
			t.Errorf("in the recycle bin: %q, want %q", got, want)
		}
		if raw, err := os.ReadFile(file); err != nil || string(raw) != "film" {
			t.Fatalf("brought back: %q %v", raw, err)
		}
	}
}
