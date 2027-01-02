// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package control is the local door of a running program for its helpers
// on the same computer: the menu in the terminal (cryptcentral menu) and
// the tray icon of a server's desktop, both run by another process than
// the service.
//
// The door is a Unix socket in the data folder of the program's user,
// readable and writable by that user only (and root). It needs no password
// and opens no network port, as the traffic socket of the first
// CryptBridge. What goes through it is little: the status of the vaults,
// switching a drive or the access from other devices on or off, removing a
// vault from this computer. Never a key, never the content of a file.
package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"time"

	"github.com/burnersen/CryptCentral/internal/app"
	"github.com/burnersen/CryptCentral/internal/userr"
)

// SocketName is the file of the door in the data folder.
const SocketName = "control.sock"

// maxSocketPath: a Unix socket address holds at most 108 bytes on Linux
// (sun_path), the last one for the end of the string.
const maxSocketPath = 107

// Supported reports whether this system has the door. Windows does not
// need it: the tray runs inside the program there.
func Supported() bool { return runtime.GOOS != "windows" }

// SocketPath is where the door of the program with this data folder is.
func SocketPath(dataDir string) string { return filepath.Join(dataDir, SocketName) }

// ErrPathTooLong: the data folder is too deep for a Unix socket.
var ErrPathTooLong = errors.New("the path of the control socket is too long")

// CheckPath reports whether a socket can live at path.
func CheckPath(path string) error {
	if len(path) > maxSocketPath {
		return ErrPathTooLong
	}
	return nil
}

// Status is what the helpers show.
type Status struct {
	Version  string `json:"version"`
	Setup    bool   `json:"setup"`    // no keyring yet: the page asks for a master password first
	Unlocked bool   `json:"unlocked"` // the keyring is open (the vaults can be used)
	Service  bool   `json:"service"`  // runs as a service with the master password of systemd
	// URL is the page on this computer with its key. Only the program's
	// user and root reach the door, and both can read the key file anyway.
	URL      string      `json:"url"`
	MountDir string      `json:"mountDir"` // the folder of the drives
	State    app.State   `json:"state"`
	Uploads  app.Uploads `json:"uploads"`
	Drives   int         `json:"drives"`
	Vaults   []Vault     `json:"vaults"`
	Remote   Remote      `json:"remote"`
}

// Vault is one vault with its drive and what it moves.
type Vault struct {
	app.VaultStatus
	Name         string       `json:"name"`
	Where        string       `json:"where"`
	Drive        string       `json:"drive"` // where it is connected now, "" if not
	Mount        string       `json:"mount"` // where it was last or would go
	AutoConnect  bool         `json:"autoConnect"`
	DriveState   string       `json:"driveState"` // connected, reconnecting, waiting, problem or ""
	DriveProblem *app.Problem `json:"driveProblem,omitempty"`
}

// Remote is the access from other devices: the page for accounts, WebDAV
// for video players ("streaming" in the menu).
type Remote struct {
	On      bool     `json:"on"`      // listening now
	Paused  bool     `json:"paused"`  // switched off in the menu; stays off after a restart
	Set     bool     `json:"set"`     // there is an address for it at all
	Address string   `json:"address"` // where it listens
	Hosts   []string `json:"hosts"`   // the host names it answers to (a server behind Caddy)
}

// Up is what goes into the vaults right now, all together.
func (s Status) Up() (speed float64, moving, waiting int) {
	for _, v := range s.Vaults {
		for _, t := range v.Transfers {
			speed += t.Speed
		}
		moving += v.Uploads.Writing
		waiting += v.Uploads.Waiting
	}
	return speed, moving, waiting
}

// Down is what comes out of the vaults right now, all together.
func (s Status) Down() (speed float64, files int) {
	for _, v := range s.Vaults {
		for _, t := range v.Downloads {
			speed += t.Speed
		}
		files += len(v.Downloads)
	}
	return speed, files
}

// VaultRequest switches the drive of a vault (on: connect it and connect
// it again after every start) or removes the vault from this computer.
type VaultRequest struct {
	ID    string `json:"id"`
	On    bool   `json:"on"`
	Force bool   `json:"force"` // remove although files still wait for their upload
}

// RemoteRequest switches the access from other devices.
type RemoteRequest struct {
	On bool `json:"on"`
}

// The paths of the door.
const (
	PathStatus = "/status"
	PathVault  = "/vault"
	PathRemove = "/vault/remove"
	PathRemote = "/remote"
	PathSecond = "/second"
	PathImport = "/import"
	PathReport = "/report"
	// The export and import of vaults (0.30): the bodies of the page's
	// /api/vaults/export, /api/vaults/import/peek and /api/vaults/import.
	PathExport     = "/vaults/export"
	PathImportPeek = "/vaults/import/peek"
	PathImportFile = "/vaults/import"
)

// Second says who has a second step at the sign-in from other devices.
type Second struct {
	Owner    bool            `json:"owner"`
	Accounts []SecondAccount `json:"accounts"`
}

// SecondAccount is one account in it.
type SecondAccount struct {
	Name string `json:"name"`
	On   bool   `json:"on"`
	Must bool   `json:"must"`
}

// SecondOffRequest switches the second step of the owner or an account off.
type SecondOffRequest struct {
	Owner bool   `json:"owner"`
	Name  string `json:"name"`
}

// ExportRequest asks for an export file of the vaults with these ids.
type ExportRequest struct {
	IDs      []string `json:"ids"`
	Master   string   `json:"master"`
	Password string   `json:"password"`
}

// ExportFile is the export file, with the name the page would give it.
type ExportFile struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// ImportFileRequest hands the program an export file.
type ImportFileRequest struct {
	File     string   `json:"file"`
	Password string   `json:"password"`
	IDs      []string `json:"ids,omitempty"`
}

// ImportRequest hands the program an rclone configuration: its clouds are
// added, its crypt remotes become vaults once their keys fit (the page's
// import, for the takeover of a server of the first CryptBridge).
type ImportRequest struct {
	Text         string `json:"text"`
	OnlyExisting bool   `json:"onlyExisting"` // refuse a vault whose folder is empty or missing
}

// Client talks to the door.
type Client struct {
	socket string
	hc     *http.Client
}

// Dial makes a client for the door at socket; it connects on each call.
func Dial(socket string) *Client {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
	}
	return &Client{socket: socket, hc: &http.Client{Transport: tr, Timeout: 2 * time.Minute}}
}

// ErrNotRunning: nobody answers at the door (the program does not run, or
// runs as another user).
var ErrNotRunning = errors.New("the program does not answer")

// Status asks for the status.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var st Status
	err := c.do(ctx, http.MethodGet, PathStatus, nil, &st)
	return st, err
}

// SetVault connects (on) or disconnects the drive of a vault.
func (c *Client) SetVault(ctx context.Context, id string, on bool) error {
	return c.do(ctx, http.MethodPost, PathVault, VaultRequest{ID: id, On: on}, nil)
}

// Remove removes a vault from this computer. Without force it is refused
// while files of the vault wait for their upload (the error has the
// argument "files").
func (c *Client) Remove(ctx context.Context, id string, force bool) error {
	return c.do(ctx, http.MethodPost, PathRemove, VaultRequest{ID: id, Force: force}, nil)
}

// SetRemote switches the access from other devices.
func (c *Client) SetRemote(ctx context.Context, on bool) error {
	return c.do(ctx, http.MethodPost, PathRemote, RemoteRequest{On: on}, nil)
}

// Second asks who has a second step.
func (c *Client) Second(ctx context.Context) (Second, error) {
	var s Second
	err := c.do(ctx, http.MethodGet, PathSecond, nil, &s)
	return s, err
}

// SecondOff switches a second step off.
func (c *Client) SecondOff(ctx context.Context, owner bool, name string) error {
	return c.do(ctx, http.MethodPost, PathSecond, SecondOffRequest{Owner: owner, Name: name}, nil)
}

// Import imports an rclone configuration; Skipped says what was not taken
// and why (English source texts).
func (c *Client) Import(ctx context.Context, text string, onlyExisting bool) (app.ImportResult, error) {
	var res app.ImportResult
	err := c.do(ctx, http.MethodPost, PathImport, ImportRequest{Text: text, OnlyExisting: onlyExisting}, &res)
	return res, err
}

// Export makes an export file of vaults.
func (c *Client) Export(ctx context.Context, req ExportRequest) (ExportFile, error) {
	var f ExportFile
	err := c.do(ctx, http.MethodPost, PathExport, req, &f)
	return f, err
}

// PeekFile says what an export file holds.
func (c *Client) PeekFile(ctx context.Context, file, password string) (app.ExportPreview, error) {
	var p app.ExportPreview
	err := c.do(ctx, http.MethodPost, PathImportPeek, ImportFileRequest{File: file, Password: password}, &p)
	return p, err
}

// ImportFile adds the vaults of an export file (all when ids is empty).
func (c *Client) ImportFile(ctx context.Context, file, password string, ids []string) (app.ImportResult, error) {
	var res app.ImportResult
	err := c.do(ctx, http.MethodPost, PathImportFile, ImportFileRequest{File: file, Password: password, IDs: ids}, &res)
	return res, err
}

// Report returns the problem report of the running program (package
// report).
func (c *Client) Report(ctx context.Context) ([]byte, error) {
	var text []byte
	err := c.do(ctx, http.MethodGet, PathReport, nil, &text)
	return text, err
}

// Problem is the body of a refused request, as the page gets it.
type Problem struct {
	Error struct {
		Msg  string            `json:"msg"`
		Hint string            `json:"hint"`
		Args map[string]string `json:"args"`
	} `json:"error"`
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://control"+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return fmt.Errorf("%w: %v", ErrNotRunning, err)
		}
		var oe *net.OpError
		if errors.As(err, &oe) && oe.Op == "dial" {
			return fmt.Errorf("%w: %v", ErrNotRunning, err)
		}
		return err
	}
	defer resp.Body.Close() // read below
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		var p Problem
		if json.Unmarshal(raw, &p) == nil && p.Error.Msg != "" {
			return &userr.Error{Status: resp.StatusCode, Msg: p.Error.Msg, Hint: p.Error.Hint, Args: p.Error.Args}
		}
		return fmt.Errorf("control: %s answered %d", path, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if text, ok := out.(*[]byte); ok {
		*text = raw
		return nil
	}
	return json.Unmarshal(raw, out)
}

// Listen opens the door at socket for the user of this process only. A
// socket left over from a crash is removed first; the caller must be the
// only copy of the program (it holds the port of the page).
func Listen(socket string) (net.Listener, error) {
	if err := CheckPath(socket); err != nil {
		return nil, err
	}
	removeStale(socket)
	ln, err := net.Listen("unix", socket)
	if err != nil {
		return nil, err
	}
	// Connecting needs write rights on the socket: only this user (root
	// always can).
	if err := chmod(socket, 0o600); err != nil {
		_ = ln.Close() // ignore: the error below says enough
		return nil, err
	}
	return ln, nil
}
