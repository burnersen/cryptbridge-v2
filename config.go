// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// config holds the settings the user may change in the INI file. What the
// page changes (lock time) is in settings.json of the data folder.
type config struct {
	Port          int
	OpenBrowser   bool
	CacheMaxGB    int
	RemoteAddress string   // "" no access from other devices
	RemoteHosts   []string // host names the access answers to
	TrustProxy    bool
	OwnerRemote   bool // the owner signs in from other devices too (over HTTPS only)
}

// setting is one key of the INI file. This table is the only place a key is
// described: defaults, the comments in a new file and the checks all come
// from here, so they cannot drift apart.
type setting struct {
	key     string
	def     string
	comment string // shown above the key in the file; one line per entry
	apply   func(c *config, value string) error
}

var settings = []setting{
	{
		key: "port",
		def: "47823",
		comment: "Port of the page on this computer (1024 to 65535). The page as an installed app is bound to it: " +
			"after a change, install the app again.",
		apply: func(c *config, v string) (err error) {
			c.Port, err = parseIntRange(v, 1024, 65535)
			return err
		},
	},
	{
		key:     "openBrowser",
		def:     "true",
		comment: "Open the page in the browser when the program starts (true or false).",
		apply: func(c *config, v string) (err error) {
			c.OpenBrowser, err = parseBool(v)
			return err
		},
	},
	{
		key:     "cacheMaxGB",
		def:     "10",
		comment: "Largest size of the cache for vaults in a cloud connection, in GB (1 to 1000).",
		apply: func(c *config, v string) (err error) {
			c.CacheMaxGB, err = parseIntRange(v, 1, 1000)
			return err
		},
	},
	{
		key: "remoteAddress",
		def: "",
		comment: "Access from other devices (browsers, video players over WebDAV) with the accounts made in the program. " +
			"Empty: switched on the page (Menu > Accounts for other devices). Set here it wins over the page, for example " +
			"behind a reverse proxy such as Caddy on this computer: 127.0.0.1:47824 (and trustProxy=true).",
		apply: func(c *config, v string) (err error) {
			c.RemoteAddress, err = parseListenAddress(v)
			return err
		},
	},
	{
		key: "remoteHosts",
		def: "",
		comment: "Host names the access from other devices answers to, separated by commas, for example " +
			"vault.example.org. IP addresses always work.",
		apply: func(c *config, v string) (err error) {
			c.RemoteHosts, err = parseHostList(v)
			return err
		},
	},
	{
		key:     "trustProxy",
		def:     "false",
		comment: "true: a reverse proxy on this computer (Caddy) passes the requests on and tells whether they came over HTTPS.",
		apply: func(c *config, v string) (err error) {
			c.TrustProxy, err = parseBool(v)
			return err
		},
	},
	{
		key: "ownerFromOtherDevices",
		def: "false",
		comment: "true: the owner signs in with the master password from other devices too, to manage vaults, clouds and accounts " +
			"of a server without a screen. Only over HTTPS (trustProxy=true behind Caddy).",
		apply: func(c *config, v string) (err error) {
			c.OwnerRemote, err = parseBool(v)
			return err
		},
	},
}

// parseListenAddress checks host:port of the access from other devices.
func parseListenAddress(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	host, port, err := net.SplitHostPort(v)
	if err != nil {
		return "", errors.New("not an address like 0.0.0.0:47824")
	}
	if host != "" {
		if _, err := netip.ParseAddr(host); err != nil {
			return "", errors.New("the address must be an IP address, such as 0.0.0.0 or 127.0.0.1")
		}
	}
	if _, err := parseIntRange(port, 1024, 65535); err != nil {
		return "", errors.New("the port must be between 1024 and 65535")
	}
	return v, nil
}

// hostPattern: a DNS name of letters, digits, dots and dashes.
var hostPattern = regexp.MustCompile(`^(?i)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

func parseHostList(v string) ([]string, error) {
	var out []string
	for _, h := range strings.Split(v, ",") {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		if len(h) > 253 || !hostPattern.MatchString(h) {
			return nil, fmt.Errorf("%q is not a host name", h)
		}
		out = append(out, strings.ToLower(h))
	}
	return out, nil
}

// configLoad is what loadConfig found out. Created, Added and Warnings are
// reported to the user by the caller (main.go, reportConfig).
type configLoad struct {
	Config   config
	Created  bool     // the file did not exist and was written with defaults
	Added    []string // keys that were missing and were added at their place (old file kept as .bak)
	Warnings []string // unknown keys and invalid values; defaults were used instead
}

// loadConfig reads the INI file.
//
//   - Missing file: written with all defaults and comments.
//   - Invalid value: a warning names line, key and the default used instead.
//     The program runs on; the user's line stays as it is.
//   - Unknown key: a warning, nothing else.
//   - Missing keys (a newer version added some): written at their place
//     in the order of the table, with their comments, after a copy of the
//     old file was saved as .bak.
//
// The user's own lines are never changed or removed.
func loadConfig(path string) (configLoad, error) {
	var res configLoad
	res.Config = defaultConfig()

	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if err := writeFileAtomic(path, []byte(configTemplate(settings)), 0o644); err != nil {
			// Defaults still work; the user just cannot change them yet.
			res.Warnings = append(res.Warnings, fmt.Sprintf("Cannot create the settings file %s (%v). Using the defaults.", path, err))
			return res, nil
		}
		res.Created = true
		return res, nil
	}
	if err != nil {
		return res, fileError(err, "read the settings file", path)
	}

	text := strings.TrimPrefix(string(data), "\ufeff") // Windows editors like to add a BOM
	seen := map[string]bool{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		s, known := findSetting(key)
		switch {
		case !ok:
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s line %d: %q is not key=value, ignored.", path, i+1, line))
		case !known:
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s line %d: unknown setting %q, ignored.", path, i+1, key))
		default:
			seen[s.key] = true
			if err := s.apply(&res.Config, value); err != nil {
				_ = s.apply(&res.Config, s.def) // ignore: defaults are checked by TestDefaultsAreValid
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s line %d: %s=%s is invalid (%v). Using %s instead.", path, i+1, s.key, value, err, s.def))
			}
		}
	}

	var missing []setting
	for _, s := range settings {
		if !seen[s.key] {
			missing = append(missing, s)
		}
	}
	if len(missing) > 0 {
		if err := insertMissing(path, data, missing); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("Cannot add new settings to %s (%v). Their defaults are used.", path, err))
		} else {
			for _, s := range missing {
				res.Added = append(res.Added, s.key)
			}
		}
	}
	return res, nil
}

func defaultConfig() config {
	var c config
	for _, s := range settings {
		_ = s.apply(&c, s.def) // ignore: defaults are checked by TestDefaultsAreValid
	}
	return c
}

func findSetting(key string) (setting, bool) {
	for _, s := range settings {
		if strings.EqualFold(s.key, key) {
			return s, true
		}
	}
	return setting{}, false
}

// configTemplate is a complete new settings file.
func configTemplate(list []setting) string {
	return "# " + appName + " settings\n" +
		"# Lines starting with # are comments. Delete a line to get its default back.\n" +
		configEntries(list)
}

// configEntries is one block per key: a blank line, the comment, key=default.
func configEntries(list []setting) string {
	var b strings.Builder
	for _, s := range list {
		fmt.Fprintf(&b, "\n# %s\n%s=%s\n", s.comment, s.key, s.def)
	}
	return b.String()
}

// insertMissing keeps a copy of the old file, then writes every missing key
// at its place (withMissing).
func insertMissing(path string, old []byte, missing []setting) error {
	if err := writeFileAtomic(path+".bak", old, 0o644); err != nil {
		return fmt.Errorf("save backup: %w", err)
	}
	return writeFileAtomic(path, []byte(withMissing(string(old), settings, missing)), 0o644)
}

// withMissing puts every missing key with its comment where the table has
// it: right after the key that comes before it in the table, or, if none of
// those is in the file, above the comment of the key that follows it. So the
// file keeps the order of the table, and a window that builds its settings
// page from the file finds a new key in its group (K6, NVENCForge 1.22.0).
// Every line already there stays as it is, line endings included; a file
// without any known key gets the new keys at the end.
func withMissing(text string, table []setting, missing []setting) string {
	eol := ""
	if strings.Contains(text, "\r\n") {
		eol = "\r"
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += eol + "\n"
	}
	lines := strings.Split(text, "\n") // the last element is "" (after the final newline)

	// at holds the line of each known key that is in the file (its last
	// entry, the one that counts).
	at := map[string]int{}
	for i, line := range lines {
		key, _, ok := strings.Cut(iniLine(line), "=")
		if !ok || isIniComment(line) {
			continue
		}
		for _, s := range table {
			if strings.EqualFold(s.key, strings.TrimSpace(key)) {
				at[s.key] = i
			}
		}
	}
	wanted := map[string]bool{}
	for _, s := range missing {
		wanted[s.key] = true
	}

	for idx, s := range table {
		if !wanted[s.key] {
			continue
		}
		comment, entry := "# "+s.comment+eol, s.key+"="+s.def+eol
		pos, block, keyAt := -1, []string(nil), 0
		for j := idx - 1; j >= 0 && pos < 0; j-- {
			if i, ok := at[table[j].key]; ok {
				pos, block, keyAt = i+1, []string{eol, comment, entry}, 2
			}
		}
		for j := idx + 1; j < len(table) && pos < 0; j++ {
			if i, ok := at[table[j].key]; ok {
				for i > 0 && isIniComment(lines[i-1]) {
					i--
				}
				pos, block, keyAt = i, []string{comment, entry, eol}, 1
			}
		}
		if pos < 0 {
			pos, block, keyAt = len(lines)-1, []string{eol, comment, entry}, 2
		}
		lines = slices.Insert(lines, pos, block...)
		for k, i := range at {
			if i >= pos {
				at[k] = i + len(block)
			}
		}
		at[s.key] = pos + keyAt
	}
	return strings.Join(lines, "\n")
}

// iniLine is a line without spaces, line end and byte order mark.
func iniLine(line string) string {
	return strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
}

func isIniComment(line string) bool {
	l := iniLine(line)
	return strings.HasPrefix(l, "#") || strings.HasPrefix(l, ";")
}

func parseBool(v string) (bool, error) {
	switch strings.ToLower(v) {
	case "true", "yes", "on", "1":
		return true, nil
	case "false", "no", "off", "0":
		return false, nil
	}
	return false, errors.New("use true or false")
}

func parseIntRange(v string, minimum, maximum int) (int, error) {
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, errors.New("not a whole number")
	}
	if n < minimum || n > maximum {
		return 0, fmt.Errorf("must be between %d and %d", minimum, maximum)
	}
	return n, nil
}
