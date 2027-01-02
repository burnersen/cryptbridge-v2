// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package keyring

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/oldname"
)

// What a version before 1.0.0 sealed opens, what is sealed now does not use
// the old name any more, and the names of both differ.
func TestSealedBeforeTheRename(t *testing.T) {
	k, err := Create(filepath.Join(t.TempDir(), "keyring.json"), pw)
	if err != nil {
		t.Fatal(err)
	}
	nonce, sealed, err := seal(k.subKey("cryptbridge-v2/", "library"), []byte("positions"), []byte("library"))
	if err != nil {
		t.Fatal(err)
	}
	old := append(nonce, sealed...)
	if got, err := k.Unseal("library", old); err != nil || string(got) != "positions" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := k.Unseal("places", old); err == nil {
		t.Fatal("opened as another file")
	}
	old[len(old)-1] ^= 1
	if _, err := k.Unseal("library", old); err == nil {
		t.Fatal("a damaged file opened")
	}
	now, err := k.Seal("library", []byte("positions"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := open(k.subKey(oldname.Key, "library"), now[:12], now[12:], []byte("library")); err == nil {
		t.Fatal("sealed under the old name")
	}
	if k.Mac("thumbs", "a") == k.OldMac("thumbs", "a") {
		t.Fatal("the same names")
	}
}

func TestExportOfBeforeTheRename(t *testing.T) {
	raw, err := SealExport(Export{Made: time.Unix(1, 0), Vaults: []Vault{{ID: "a", Name: "Films"}}}, pw)
	if err != nil {
		t.Fatal(err)
	}
	// The same file as 0.73 wrote it.
	var f exportFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	key := derive(pw, f.Salt, f.Time, f.Memory, f.Threads)
	plain, err := open(key, f.Nonce, f.Data, []byte(ExportFormat))
	if err != nil {
		t.Fatal(err)
	}
	f.Format = "cryptbridge-v2-export"
	if f.Nonce, f.Data, err = seal(key, plain, []byte(f.Format)); err != nil {
		t.Fatal(err)
	}
	old, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	e, err := OpenExport(old, pw)
	if err != nil || len(e.Vaults) != 1 || e.Vaults[0].Name != "Films" {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := OpenExport(bytes.Replace(old, []byte("cryptbridge-v2-export"), []byte("something-else"), 1), pw); !errors.Is(err, ErrNotExport) {
		t.Fatalf("another format: %v", err)
	}
}
