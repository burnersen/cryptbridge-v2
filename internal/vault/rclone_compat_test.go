// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package vault

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/rclone/rclone/fs/config/obscure"
)

// rcloneEnv describes a crypt remote "v" for the rclone program through
// environment variables, so no rclone.conf is written.
func rcloneEnv(dir string, c Crypt, k Keys) []string {
	env := append(os.Environ(),
		"RCLONE_CONFIG=/nonexistent",
		"RCLONE_CONFIG_V_TYPE=crypt",
		"RCLONE_CONFIG_V_REMOTE="+dir,
		"RCLONE_CONFIG_V_PASSWORD="+obscure.MustObscure(k.Password),
		"RCLONE_CONFIG_V_FILENAME_ENCRYPTION="+c.FilenameEncryption,
		"RCLONE_CONFIG_V_DIRECTORY_NAME_ENCRYPTION="+fmt.Sprint(c.DirectoryNameEncryption),
		"RCLONE_CONFIG_V_FILENAME_ENCODING="+c.FilenameEncoding,
		"RCLONE_CONFIG_V_SUFFIX="+c.Suffix,
	)
	if k.Salt != "" {
		env = append(env, "RCLONE_CONFIG_V_PASSWORD2="+obscure.MustObscure(k.Salt))
	}
	return env
}

// Live test against the real rclone program (T5): vaults made by rclone
// open here, vaults made here open in rclone. Set CRYPTCENTRAL_TEST_RCLONE
// to the path of an rclone executable.
func TestCompatibleWithTheRcloneProgram(t *testing.T) {
	bin := os.Getenv("CRYPTCENTRAL_TEST_RCLONE")
	if bin == "" {
		t.Skip("CRYPTCENTRAL_TEST_RCLONE not set")
	}
	ctx := context.Background()
	for _, c := range []Crypt{
		DefaultCrypt(),
		{FilenameEncryption: EncryptionStandard, DirectoryNameEncryption: false, FilenameEncoding: EncodingBase32768, Suffix: DefaultSuffix},
		{FilenameEncryption: EncryptionObfuscate, DirectoryNameEncryption: true, FilenameEncoding: EncodingBase32, Suffix: DefaultSuffix},
	} {
		k := Keys{Password: `pä"ss $HOME %PATH%`, Salt: "sälz 塩"}
		t.Run(c.FilenameEncryption+"-"+c.FilenameEncoding, func(t *testing.T) {
			// rclone writes, this program reads.
			dir := filepath.Join(t.TempDir(), "made-by-rclone")
			src := filepath.Join(t.TempDir(), "Film 1.mp4")
			content := bytes.Repeat([]byte("frame "), 50000)
			os.WriteFile(src, content, 0o600)
			cmd := exec.Command(bin, "copyto", src, "v:Film 1.mp4")
			cmd.Env = rcloneEnv(dir, c, k)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("rclone copyto: %v\n%s", err, out)
			}
			v, err := Verify(ctx, local(dir), c, k)
			if err != nil || v.Verdict != VerdictMatch {
				t.Fatalf("Verify of a vault made by rclone: %+v %v", v, err)
			}
			f, _ := Open(ctx, "compat", local(dir), c, k)
			obj, err := f.NewObject(ctx, "Film 1.mp4")
			if err != nil {
				t.Fatal(err)
			}
			in, _ := obj.Open(ctx)
			got, _ := io.ReadAll(in)
			in.Close()
			if !bytes.Equal(got, content) {
				t.Fatal("content read here differs from what rclone wrote")
			}

			// This program creates, rclone reads.
			dir2 := filepath.Join(t.TempDir(), "made-here")
			if err := Create(ctx, local(dir2), c, k); err != nil {
				t.Fatal(err)
			}
			cmd = exec.Command(bin, "cat", "v:"+CheckFileName)
			cmd.Env = rcloneEnv(dir2, c, k)
			out, err := cmd.Output()
			if err != nil || string(out) != checkFileContent {
				t.Fatalf("rclone cat of the check file: %q %v", out, err)
			}
		})
	}
}
