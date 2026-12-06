// vault-player-go (https://github.com/burnersen/vault-player-go)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

package tuning

import (
	"testing"

	"github.com/rclone/rclone/vfs/vfscommon"
)

func TestProfilesAreValid(t *testing.T) {
	for _, p := range Profiles() {
		if err := p.Values.Check(); err != nil {
			t.Errorf("%s: %v", p.ID, err)
		}
	}
}

// The film values are CryptBridge's (internal/tuning/tuning.go there): a
// vault must stream the same in both programs.
func TestProfilesMatchCryptBridge(t *testing.T) {
	want := Values{ChunkSize: "64M", ChunkSizeLimit: "1G", ReadAhead: "128M", ChunkStreams: 0, WriteBack: "5s", CacheMaxAge: "1h"}
	if got := Of(Films, nil); got != want {
		t.Fatalf("films: %+v", got)
	}
	if Of("", nil) != want || Of("unknown", nil) != want {
		t.Fatal("unknown profiles must fall back to films")
	}
}

func TestCheckRefusesBadValues(t *testing.T) {
	good := Of(Films, nil)
	for _, change := range []func(*Values){
		func(v *Values) { v.ChunkSize = "64" },
		func(v *Values) { v.ChunkSize = "2G" },
		func(v *Values) { v.ChunkSizeLimit = "1M" },
		func(v *Values) { v.ReadAhead = "8G" },
		func(v *Values) { v.ChunkStreams = 17 },
		func(v *Values) { v.ChunkStreams = 16 },
		func(v *Values) { v.WriteBack = "2h" },
		func(v *Values) { v.CacheMaxAge = "10s" },
	} {
		v := good
		change(&v)
		if v.Check() == nil {
			t.Errorf("%+v must be refused", v)
		}
	}
}

func TestVFSOptions(t *testing.T) {
	local := Of(Films, nil).VFS(false, 0)
	if local.CacheMode != vfscommon.CacheModeOff || local.ChunkSize != 64<<20 {
		t.Fatalf("local: %+v", local)
	}
	remote := Of(Films, nil).VFS(true, 10<<30)
	if remote.CacheMode != vfscommon.CacheModeFull || remote.ReadAhead != 128<<20 || remote.CacheMaxSize != 10<<30 {
		t.Fatalf("remote: %+v", remote)
	}
}
