// CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
// Copyright (C) 2026 burnersen
// SPDX-License-Identifier: GPL-3.0-only

// Package tuning holds the rclone values that decide how a vault reads,
// caches and later uploads: one set per kind of use (profile), and the
// checks for values the user types in. The profiles and their values are
// CryptBridge's (internal/tuning there), so a vault behaves the same in
// both programs; TestProfilesMatchCryptBridge keeps them equal.
package tuning

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/vfs/vfscommon"

	"github.com/burnersen/cryptbridge-v2/internal/userr"
)

// The profiles a vault can use. A vault without a profile uses Films.
const (
	Films     = "films"
	Mixed     = "mixed"
	Documents = "documents"
	Custom    = "custom" // the user's own values
)

// Values are the rclone options of one vault that depend on its use.
// Sizes are written like "64M", times like "30s" or "7d".
type Values struct {
	ChunkSize      string `json:"chunkSize"`      // --vfs-read-chunk-size: size of the first read request
	ChunkSizeLimit string `json:"chunkSizeLimit"` // --vfs-read-chunk-size-limit: read requests grow up to this size
	ReadAhead      string `json:"readAhead"`      // --vfs-read-ahead: read this far ahead into the cache
	ChunkStreams   int    `json:"chunkStreams"`   // --vfs-read-chunk-streams: parallel downloads of one file; 0: off
	WriteBack      string `json:"writeBack"`      // --vfs-write-back: wait this long after the last use before uploading
	CacheMaxAge    string `json:"cacheMaxAge"`    // --vfs-cache-max-age: a file leaves the cache this long after its last use
}

// Profile is a named set of values for one kind of use. Name and Use are
// English source texts; the page translates them.
type Profile struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Use    string `json:"use"`
	Values Values `json:"values"`
}

var profiles = []Profile{
	{
		ID:   Films,
		Name: "Films and large files",
		Use: "For streaming films, also in 4K, and for large files that are read from start to end. " +
			"Reads far ahead, so playback does not stutter.",
		Values: Values{ChunkSize: "64M", ChunkSizeLimit: "1G", ReadAhead: "128M", ChunkStreams: 0, WriteBack: "5s", CacheMaxAge: "1h"},
	},
	{
		ID:   Mixed,
		Name: "Mixed",
		Use: "For a vault with a bit of everything: photos, music, documents and a film now and then. " +
			"Films still play well, and opening a file fetches less than with the film profile.",
		Values: Values{ChunkSize: "32M", ChunkSizeLimit: "512M", ReadAhead: "32M", ChunkStreams: 0, WriteBack: "15s", CacheMaxAge: "24h"},
	},
	{
		ID:   Documents,
		Name: "Documents and small files",
		Use: "For texts, spreadsheets, photos and other small files you open and save often. " +
			"Fetches little more than what is asked for, waits for the last save before uploading, " +
			"and keeps used files on this computer for a week so that they open at once.",
		Values: Values{ChunkSize: "8M", ChunkSizeLimit: "128M", ReadAhead: "8M", ChunkStreams: 0, WriteBack: "30s", CacheMaxAge: "7d"},
	},
}

// Profiles returns the fixed profiles in the order the page shows them.
func Profiles() []Profile {
	return append([]Profile(nil), profiles...)
}

// Of returns the values of a profile; custom are the user's own values,
// used with the profile Custom. An empty or unknown profile gives Films.
func Of(profile string, custom *Values) Values {
	if profile == Custom && custom != nil {
		return *custom
	}
	for _, p := range profiles {
		if p.ID == profile {
			return p.Values
		}
	}
	return profiles[0].Values
}

// Known reports whether profile is one a vault can be set to.
func Known(profile string) bool {
	if profile == Custom {
		return true
	}
	for _, p := range profiles {
		if p.ID == profile {
			return true
		}
	}
	return false
}

// Limits of the values (CryptBridge's). They keep typing mistakes from
// making a vault unusable or from eating the computer's memory.
const (
	minChunkSize    = 1 << 20   // 1M: smaller requests only add round trips to the cloud
	maxChunkSize    = 1 << 30   // 1G
	maxChunkLimit   = 16 << 30  // 16G
	maxReadAhead    = 4 << 30   // 4G
	maxChunkStreams = 16        // rclone's own suggestion for the fastest stores
	maxStreamMemory = 512 << 20 // 512M: parallel downloads hold their chunks in memory
	minWriteBack    = time.Second
	maxWriteBack    = time.Hour // a file that waits longer is too easily forgotten in the cache
	minCacheMaxAge  = time.Minute
	maxCacheMaxAge  = 365 * 24 * time.Hour
)

var (
	sizePattern     = regexp.MustCompile(`^([1-9][0-9]{0,5})([KMG])$`)
	durationPattern = regexp.MustCompile(`^([1-9][0-9]{0,5})([smhd])$`)
)

// parseSize reads a size such as "64M" in bytes. Like rclone, K, M and G
// count in steps of 1024. With zeroOK, "0" is a size too.
func parseSize(text string, zeroOK bool) (int64, bool) {
	if zeroOK && text == "0" {
		return 0, true
	}
	m := sizePattern.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	n, _ := strconv.ParseInt(m[1], 10, 64) // the pattern allows only digits
	switch m[2] {
	case "K":
		return n << 10, true
	case "M":
		return n << 20, true
	default:
		return n << 30, true
	}
}

// Tidy writes the values as rclone reads them, so "1GB", "1 GiB" or "512mb"
// become "1G" and "512M", and "30S" becomes "30s".
func (v *Values) Tidy() {
	v.ChunkSize, v.ChunkSizeLimit, v.ReadAhead = tidySize(v.ChunkSize), tidySize(v.ChunkSizeLimit), tidySize(v.ReadAhead)
	v.WriteBack, v.CacheMaxAge = tidyDuration(v.WriteBack), tidyDuration(v.CacheMaxAge)
}

var (
	looseSize     = regexp.MustCompile(`^([0-9]+)\s*([kKmMgG])(?:i?[bB])?$`)
	looseDuration = regexp.MustCompile(`^([0-9]+)\s*([sSmMhHdD])$`)
)

func tidySize(text string) string {
	text = strings.TrimSpace(text)
	if m := looseSize.FindStringSubmatch(text); m != nil {
		return m[1] + strings.ToUpper(m[2])
	}
	return text
}

func tidyDuration(text string) string {
	text = strings.TrimSpace(text)
	if m := looseDuration.FindStringSubmatch(text); m != nil {
		unit := strings.ToLower(m[2])
		if m[2] == "M" {
			unit = "m" // minutes: rclone's times have no months
		}
		return m[1] + unit
	}
	return text
}

// parseDuration reads a time such as "30s", "5m", "24h" or "7d".
func parseDuration(text string) (time.Duration, bool) {
	m := durationPattern.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	n, _ := strconv.ParseInt(m[1], 10, 64) // the pattern allows only digits
	unit := map[string]time.Duration{"s": time.Second, "m": time.Minute, "h": time.Hour, "d": 24 * time.Hour}[m[2]]
	return time.Duration(n) * unit, true
}

// Check reports the first value rclone could not use or that is out of its
// sensible range.
func (v Values) Check() error {
	const bad = http.StatusBadRequest
	chunk, ok := parseSize(v.ChunkSize, false)
	if !ok || chunk < minChunkSize || chunk > maxChunkSize {
		return userr.New(bad, "The first read size must be between 1M and 1G.", `Write it like "64M".`)
	}
	limit, ok := parseSize(v.ChunkSizeLimit, false)
	if !ok || limit < chunk || limit > maxChunkLimit {
		return userr.New(bad, "The largest read size must be at least the first read size and at most 16G.", `Write it like "1G".`)
	}
	if ahead, ok := parseSize(v.ReadAhead, true); !ok || ahead > maxReadAhead {
		return userr.New(bad, "Read ahead must be between 0 and 4G.", `Write it like "128M".`)
	}
	if v.ChunkStreams < 0 || v.ChunkStreams > maxChunkStreams {
		return userr.New(bad, "Parallel downloads per file must be between 0 and 16.", "0 switches them off.")
	}
	if int64(v.ChunkStreams)*chunk > maxStreamMemory {
		return userr.New(bad, "Parallel downloads keep their parts in memory: that is more than 512M per open file.",
			"Choose fewer downloads or a smaller first read size.")
	}
	if wait, ok := parseDuration(v.WriteBack); !ok || wait < minWriteBack || wait > maxWriteBack {
		return userr.New(bad, "The wait before uploading must be between 1s and 1h.", `Write it like "5s" or "2m".`)
	}
	if age, ok := parseDuration(v.CacheMaxAge); !ok || age < minCacheMaxAge || age > maxCacheMaxAge {
		return userr.New(bad, "The time files stay in the cache must be between 1m and 365d.", `Write it like "1h" or "7d".`)
	}
	return nil
}

// Values of the old CryptBridge's drives (windows/internal/drive), which
// the page and the drive of a vault share: one VFS serves both.
const (
	// A vault in a folder of this computer: reading from the disk is fast,
	// so only files being written pass through the cache (a drive needs
	// that: programs write at any place of a file), and they leave it a
	// minute after their last use, as the cache holds them decrypted.
	// Local disks report no changes: look again after 10 seconds.
	localCacheMaxAge  = time.Minute
	localDirCacheTime = 10 * time.Second
	// A vault in a remote whose cloud reports changes (pCloud, Drive,
	// Dropbox, OneDrive): rclone asks every 15 s (pCloud and Dropbox answer
	// at once anyway: a long poll), and every report makes
	// the drive forget its listings (drive/notify.go). A report can miss a
	// folder (pCloud reports a move only where the file went, and nothing
	// for a folder rclone has not looked up yet), so listings are kept five
	// minutes at most, no longer a day. A cloud that reports nothing (MEGA,
	// WebDAV, SFTP …) shows changes made elsewhere after a minute.
	notifiedDirCacheTime = 5 * time.Minute
	quietDirCacheTime    = time.Minute
	pollInterval         = 15 * time.Second
)

// VFS turns the values into rclone's options for one vault. A vault in a
// remote gets the full cache, limited to cacheMax bytes: there the cache is
// what makes streaming smooth. notifies tells whether the cloud reports
// changes made elsewhere.
func (v Values) VFS(remote, notifies bool, cacheMax int64) vfscommon.Options {
	opt := vfscommon.Opt // rclone's defaults
	chunk, _ := parseSize(v.ChunkSize, false)
	limit, _ := parseSize(v.ChunkSizeLimit, false)
	ahead, _ := parseSize(v.ReadAhead, true)
	wait, _ := parseDuration(v.WriteBack)
	age, _ := parseDuration(v.CacheMaxAge)
	opt.ChunkSize = fs.SizeSuffix(chunk)
	opt.ChunkSizeLimit = fs.SizeSuffix(limit)
	opt.ChunkStreams = v.ChunkStreams
	opt.WriteBack = fs.Duration(wait)
	opt.CacheMaxSize = fs.SizeSuffix(cacheMax)
	if !remote {
		opt.CacheMode = vfscommon.CacheModeWrites
		opt.CacheMaxAge = fs.Duration(localCacheMaxAge)
		opt.DirCacheTime = fs.Duration(localDirCacheTime)
		return opt
	}
	opt.CacheMode = vfscommon.CacheModeFull
	opt.CacheMaxAge = fs.Duration(age)
	opt.ReadAhead = fs.SizeSuffix(ahead)
	opt.DirCacheTime = fs.Duration(quietDirCacheTime)
	if notifies {
		opt.DirCacheTime = fs.Duration(notifiedDirCacheTime)
		opt.PollInterval = fs.Duration(pollInterval)
	}
	return opt
}
