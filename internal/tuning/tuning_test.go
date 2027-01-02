// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package tuning

import (
	"testing"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/vfs/vfscommon"
)

func TestProfilesAreValid(t *testing.T) {
	for _, p := range Profiles() {
		if err := p.Values.Check(); err != nil {
			t.Errorf("%s: %v", p.ID, err)
		}
	}
}

// The film values are CryptBridge's (internal/tuning/tuning.go there), but
// for the parallel downloads: since 0.41 this program does them itself,
// one connection first (drive/reading.go), and they are on.
func TestProfilesMatchCryptBridge(t *testing.T) {
	want := Values{ChunkSize: "64M", ChunkSizeLimit: "1G", ReadAhead: "128M", ChunkStreams: 4, WriteBack: "5s", CacheMaxAge: "1h"}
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
	// The values of the old CryptBridge's drives.
	local := Of(Films, nil).VFS(false, false, 10<<30)
	if local.CacheMode != vfscommon.CacheModeWrites || local.ChunkSize != 64<<20 ||
		local.CacheMaxAge != fs.Duration(time.Minute) || local.DirCacheTime != fs.Duration(10*time.Second) {
		t.Fatalf("local: %+v", local)
	}
	if local.ChunkStreams != 0 {
		t.Fatal("parallel downloads of a folder of this computer")
	}
	remote := Of(Films, nil).VFS(true, true, 10<<30)
	if remote.CacheMode != vfscommon.CacheModeFull || remote.ReadAhead != 128<<20 || remote.CacheMaxSize != 10<<30 ||
		remote.CacheMaxAge != fs.Duration(time.Hour) || remote.DirCacheTime != fs.Duration(5*time.Minute) {
		t.Fatalf("remote: %+v", remote)
	}
	if remote.ChunkStreams != 4 {
		t.Fatalf("parallel downloads of a cloud: %d, want 4", remote.ChunkStreams)
	}
	quiet := Of(Films, nil).VFS(true, false, 10<<30)
	if quiet.DirCacheTime != fs.Duration(time.Minute) {
		t.Fatalf("remote without change reports: %+v", quiet)
	}
}

func TestTidy(t *testing.T) {
	v := Values{ChunkSize: " 64mb", ChunkSizeLimit: "1GB", ReadAhead: "256 MiB", WriteBack: "2S", CacheMaxAge: "24H"}
	v.Tidy()
	want := Values{ChunkSize: "64M", ChunkSizeLimit: "1G", ReadAhead: "256M", WriteBack: "2s", CacheMaxAge: "24h"}
	if v != want {
		t.Fatalf("got %+v, want %+v", v, want)
	}
	if err := v.Check(); err != nil {
		t.Fatal(err)
	}
}
