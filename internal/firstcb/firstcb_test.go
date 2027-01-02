// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package firstcb

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rclone/rclone/fs/config/obscure"
	"golang.org/x/crypto/argon2"
)

// plainDPAPI stands in for Windows: the "protected" part is the JSON itself.
func plainDPAPI(t *testing.T) {
	t.Helper()
	old := Unprotect
	Unprotect = func(b []byte) ([]byte, error) { return append([]byte(nil), b...), nil }
	t.Cleanup(func() { Unprotect = old })
}

func write(t *testing.T, head string, v any) string {
	t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "settings.dat")
	if err := os.WriteFile(p, append([]byte(head), body...), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// The settings as the first CryptBridge writes them (settings.Settings).
func sample() map[string]any {
	return map[string]any{
		"accounts": []map[string]any{
			{"id": "a1", "service": "pcloud", "name": "My pCloud", "app": map[string]string{"clientId": "id1", "clientSecret": "sec1"},
				"remote": map[string]string{"type": "pcloud", "token": `{"access_token":"t"}`, "hostname": "eapi.pcloud.com"}},
			{"id": "a2", "service": "drive", "name": "My pCloud", "remote": map[string]string{"token": "x"}},
			{"id": "a3", "service": "dropbox", "name": "Signed out"},
		},
		"vaults": []map[string]any{
			{"id": "v1", "name": "Films: 2026", "kind": "cloud", "account": "a1", "config": map[string]any{
				"path": "/CryptBridge/", "filenameEncryption": "standard", "directoryNameEncryption": true, "filenameEncoding": "base32", "suffix": ".bin", "password": "key one", "password2": "salt"}},
			{"id": "v2", "name": "Stick", "kind": "local", "config": map[string]any{
				"path": `E:\Vault`, "filenameEncryption": "off", "directoryNameEncryption": false, "suffix": ".enc", "password": "key two"}},
			{"id": "v3", "name": "Gone", "kind": "cloud", "account": "a3", "config": map[string]any{"path": "x", "password": "p"}},
			{"id": "v4", "name": "No keys", "kind": "cloud", "account": "a1", "config": map[string]any{"path": "x"}},
		},
	}
}

func checkConf(t *testing.T, conf string) {
	t.Helper()
	for _, want := range []string{
		"[my-pcloud]\nclient_id = id1\nclient_secret = sec1\nhostname = eapi.pcloud.com\ntoken = {\"access_token\":\"t\"}\ntype = pcloud\n",
		"[my-pcloud-2]\ntoken = x\ntype = drive\n",
		"[Films_ 2026]\n", "remote = my-pcloud:CryptBridge\n", "filename_encoding = base32\n", "directory_name_encryption = true\n",
		"[Stick]\n", "remote = E:\\Vault\n", "filename_encryption = off\n", "suffix = .enc\n", "directory_name_encryption = false\n",
	} {
		if !strings.Contains(conf, want) {
			t.Errorf("missing %q in\n%s", want, conf)
		}
	}
	for _, not := range []string{"Signed out", "Gone", "No keys", "key one", "suffix = .bin"} {
		if strings.Contains(conf, not) {
			t.Errorf("%q must not be in the configuration", not)
		}
	}
	// The keys are written the way rclone keeps them.
	i := strings.Index(conf, "[Films_ 2026]")
	for _, line := range strings.Split(conf[i:], "\n") {
		if v, ok := strings.CutPrefix(line, "password = "); ok {
			if got, err := obscure.Reveal(v); err != nil || got != "key one" {
				t.Errorf("password: %q %v", got, err)
			}
			return
		}
	}
	t.Error("no password line")
}

func TestSettingsBecomeAnRcloneConfiguration(t *testing.T) {
	plainDPAPI(t)
	f, err := Read(write(t, string(header), sample()))
	if err != nil {
		t.Fatal(err)
	}
	if a, v := f.Count(); f.Locked() || a != 3 || v != 4 {
		t.Fatalf("locked %v, %d accounts, %d vaults", f.Locked(), a, v)
	}
	conf, err := f.Conf("")
	if err != nil {
		t.Fatal(err)
	}
	checkConf(t, conf)
}

// With the app password on, the file holds names only; the secrets are
// sealed (passlock of the first CryptBridge: Argon2id, AES-256-GCM).
func TestSealedSettingsNeedTheAppPassword(t *testing.T) {
	plainDPAPI(t)
	s := sample()
	sec := map[string]any{"accounts": map[string]any{}, "vaultKeys": map[string]any{}}
	for _, a := range s["accounts"].([]map[string]any) {
		sec["accounts"].(map[string]any)[a["id"].(string)] = map[string]any{"app": a["app"], "remote": a["remote"]}
		delete(a, "app")
		delete(a, "remote")
	}
	for _, v := range s["vaults"].([]map[string]any) {
		sec["vaultKeys"].(map[string]any)[v["id"].(string)] = v["config"]
		v["config"] = map[string]any{}
	}
	plain, err := json.Marshal(sec)
	if err != nil {
		t.Fatal(err)
	}
	salt, nonce := []byte("0123456789abcdef"), []byte("0123456789ab")
	block, _ := aes.NewCipher(argon2.IDKey([]byte("app password"), salt, 1, 8*1024, 1, 32)) // ignore: a key of 32 bytes
	gcm, _ := cipher.NewGCM(block)                                                          // ignore: same
	s["appLock"] = true
	s["sealed"] = map[string]any{"params": map[string]any{"time": 1, "memoryKiB": 8 * 1024, "threads": 1},
		"salt": salt, "nonce": nonce, "data": gcm.Seal(nil, nonce, plain, nil)}
	path := write(t, string(header), s)

	f, err := Read(path)
	if err != nil || !f.Locked() {
		t.Fatalf("locked %v, %v", f != nil && f.Locked(), err)
	}
	if _, err := f.Conf("wrong"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	conf, err := f.Conf("app password")
	if err != nil {
		t.Fatal(err)
	}
	checkConf(t, conf)
}

func TestFilesThatAreNotTakenOver(t *testing.T) {
	plainDPAPI(t)
	if _, err := Read(filepath.Join(t.TempDir(), "settings.dat")); !errors.Is(err, ErrNotThere) {
		t.Errorf("missing: %v", err)
	}
	if _, err := Read(""); !errors.Is(err, ErrNotThere) {
		t.Errorf("no place: %v", err)
	}
	if _, err := Read(write(t, "CryptBridge-Settings-2\n", sample())); !errors.Is(err, ErrOldFormat) {
		t.Errorf("version 2: %v", err)
	}
	if _, err := Read(write(t, "CryptBridge-Settings-9\n", sample())); !errors.Is(err, ErrUnknown) {
		t.Errorf("version 9: %v", err)
	}
	if _, err := Read(write(t, string(header)+"not json", nil)); !errors.Is(err, ErrUnknown) {
		t.Errorf("damaged: %v", err)
	}
	Unprotect = func([]byte) ([]byte, error) { return nil, errors.New("key not valid for use in specified state") }
	if _, err := Read(write(t, string(header), sample())); !errors.Is(err, ErrOtherUser) {
		t.Errorf("another account: %v", err)
	}
}
