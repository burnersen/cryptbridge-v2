// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ytdlp

import (
	"sync"

	"github.com/burnersen/VideoCatcher/plugin"
)

// Plugin is VideoCatcher's part of yt-dlp, which reads pages of sites
// yt-dlp has no reader of its own for more closely: scripts, packed
// scripts, embedded players. Its rules are kept in VideoCatcher only and
// come from there by version; it is built into this program and written
// into a folder of its own. It never follows a page on the internet into
// the own network.
type Plugin struct {
	dir string

	mu    sync.Mutex
	ready bool
}

// NewPlugin is the plugin kept in dir.
func NewPlugin(dir string) *Plugin { return &Plugin{dir: dir} }

// Ready gives the folder for --plugin-dirs; it writes the plugin once per
// start of the program.
func (p *Plugin) Ready() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.ready {
		if err := plugin.Install(p.dir); err != nil {
			return "", err
		}
		p.ready = true
	}
	return p.dir, nil
}
