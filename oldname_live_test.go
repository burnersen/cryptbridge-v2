// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/autostart"
	"github.com/burnersen/CryptCentral/internal/oldname"
)

// The real thing: the last version under the old name (the file in
// CRYPTCENTRAL_TEST_OLD) gets a vault and all it keeps beside it, then this
// one is put into its place as the update does it. CI runs it on Linux and
// Windows. It writes into the registry of the user on Windows (the start
// with the computer), so never run it on a computer that uses the program.
func TestLiveTakeOver(t *testing.T) {
	oldExe := os.Getenv("CRYPTCENTRAL_TEST_OLD")
	if oldExe == "" {
		t.Skip("CRYPTCENTRAL_TEST_OLD is not set")
	}
	// Built first: below the home folder of the test Go has no cache.
	windows := runtime.GOOS == "windows"
	built := filepath.Join(t.TempDir(), "new.exe")
	args := []string{"build", "-o", built}
	if windows {
		args = append(args, "-tags", "cmount")
	}
	if out, err := exec.Command("go", append(args, ".")...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	home := t.TempDir()
	env := []string{"HOME=" + home, "APPDATA=" + filepath.Join(home, "Roaming"), "LOCALAPPDATA=" + filepath.Join(home, "Local"), "USERPROFILE=" + home}
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		t.Setenv(k, v)
	}
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_RUNTIME_DIR", homeEnv, oldname.Env} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	old, err := pathsNamed(oldname.Name, oldname.ID)
	if err != nil {
		t.Fatal(err)
	}
	now, err := defaultPaths()
	if err != nil {
		t.Fatal(err)
	}
	bin, ext := filepath.Join(home, ".local", "bin"), ""
	if windows {
		bin, ext = filepath.Join(home, "Programs"), ".exe"
	}
	exe := filepath.Join(bin, oldname.ID+ext)
	must(t, os.MkdirAll(bin, 0o755))
	must(t, copyFile(oldExe, exe))
	port := freePort(t)
	must(t, os.MkdirAll(filepath.Dir(old.ConfigFile), 0o755))
	must(t, os.WriteFile(old.ConfigFile, []byte(fmt.Sprintf("port=%d\n", port)), 0o600))
	t.Cleanup(func() {
		for _, name := range []string{oldname.Name, appName} {
			_ = autostart.Entry{Name: name}.Set(false) // ignore: of this test only
		}
	})

	t.Cleanup(func() {
		if t.Failed() {
			log, _ := os.ReadFile(now.LogFile)
			t.Logf("files:\n%s\nlog:\n%s", strings.Join(dataFiles(t, home), "\n"), log)
		}
	})

	// ---------- the version before ----------
	p := &livePage{t: t, port: port}
	first := p.start(exe, "-no-browser", "-no-tray")
	p.login(old, "/api/setup")
	dir := filepath.Join(home, "Cloud", "Vault")
	must(t, os.MkdirAll(filepath.Dir(dir), 0o755))
	var made struct {
		Vault struct {
			ID string `json:"id"`
		} `json:"vault"`
	}
	p.post("/api/vaults/create", map[string]any{"name": "Films", "location": map[string]string{"path": dir},
		"keys": map[string]string{"password": "vault password", "salt": "salt"}}, &made)
	id := made.Vault.ID
	film := bytes.Repeat([]byte("film "), 1000)
	p.upload(id, "Film.mp4", film)
	var pic bytes.Buffer
	must(t, png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 640, 360))))
	p.upload(id, "Photo.png", pic.Bytes())
	p.post("/api/position", map[string]any{"vault": id, "path": "Film.mp4", "position": 61.5, "duration": 200}, nil)
	p.post("/api/places", map[string]any{"do": "add", "vault": id, "path": "Film.mp4"}, nil)
	if code, body := p.get("/api/thumb?vault=" + id + "&path=Photo.png"); code != http.StatusOK || len(body) == 0 {
		t.Fatalf("a preview picture: %d", code)
	}
	p.post("/api/autostart", map[string]bool{"enabled": true}, nil)
	_, fuseErr := exec.LookPath("fusermount3")
	drives := !windows && fuseErr == nil
	if drives {
		p.post("/api/drives/connect", map[string]string{"id": id}, nil)
	}
	_, before := p.get("/api/vaults")
	p.post("/api/quit", map[string]string{"mode": "now"}, nil)
	_ = first.Wait() // ignore: how it ends is not what this test is about
	if len(dataFiles(t, old.DataDir)) == 0 {
		t.Fatal("the version before kept nothing")
	}

	shortcut := func(name, script string) string {
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			`$f = Join-Path ([Environment]::GetFolderPath('Desktop')) $env:CC_LINK; $l = (New-Object -ComObject WScript.Shell).CreateShortcut($f); `+script)
		cmd.Env = append(os.Environ(), "CC_LINK="+name, "CC_EXE="+exe)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if windows {
		must(t, os.MkdirAll(filepath.Join(home, "Desktop"), 0o755)) // Windows names it only when it is there
		shortcut(oldname.ID+".exe - Shortcut.lnk", `$l.TargetPath = $env:CC_EXE; $l.Arguments = '-no-tray'; $l.Save()`)
	}

	// ---------- the update: its file goes to NAME.bak, this one in its place ----------
	must(t, os.Rename(exe, exe+".bak"))
	must(t, copyFile(built, exe))
	p.start(exe, fmt.Sprintf("-after-update=%d", first.Process.Pid), "-no-browser", "-no-tray")
	newExe := filepath.Join(bin, appID+ext)
	t.Cleanup(func() {
		p.post("/api/quit", map[string]string{"mode": "now"}, nil)
		// Windows gives the folder away only once the program is gone, and that
		// takes as long as the computer needs: its log can be renamed then.
		for range 150 {
			aside := now.LogFile + ".free"
			if os.Rename(now.LogFile, aside) == nil {
				_ = os.Rename(aside, now.LogFile) // ignore: only shown when the test failed
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !windows {
			time.Sleep(time.Second) // an open file can be renamed there
		}
	})

	// The browser has the cookies of before: no door, no new sign-in there.
	if code, body := p.get("/"); code != http.StatusOK || !strings.Contains(string(body), "data-version") {
		t.Fatalf("the page with the old cookie: %d", code)
	}
	p.login(now, "/api/unlock")
	if _, after := p.get("/api/vaults"); !strings.Contains(string(after), id) || strings.Contains(string(after), oldname.Name) {
		t.Fatalf("vaults\nbefore %s\nafter  %s", before, after)
	}
	if _, body := p.get("/api/continue"); !strings.Contains(string(body), "61.5") {
		t.Fatalf("places in films: %s", body)
	}
	if _, body := p.get("/api/places"); !strings.Contains(string(body), "Film.mp4") {
		t.Fatalf("favorites: %s", body)
	}
	if code, body := p.get("/api/list?vault=" + id + "&path="); code != http.StatusOK || !strings.Contains(string(body), "Photo.png") || strings.Contains(string(body), "vault\"") {
		t.Fatalf("list %d: %s", code, body)
	}
	thumbs := len(dataFiles(t, filepath.Join(now.DataDir, "thumbs")))
	if code, _ := p.get("/api/thumb?vault=" + id + "&path=Photo.png"); code != http.StatusOK || len(dataFiles(t, filepath.Join(now.DataDir, "thumbs"))) != thumbs {
		t.Fatal("the preview picture was made anew instead of kept")
	}
	if drives {
		p.post("/api/drives/connect", map[string]string{"id": id}, nil)
		got, err := exec.Command("cat", filepath.Join(home, appName, "Films", "Film.mp4")).Output()
		if err != nil || !bytes.Equal(got, film) {
			t.Fatalf("the drive in its new folder: %d bytes, %v", len(got), err)
		}
		if to, err := os.Readlink(old.MountDir); err != nil || to != appName {
			t.Fatalf("no link at the old folder of the drives: %q %v", to, err)
		}
	}

	if windows {
		got := shortcut(appName+".exe - Shortcut.lnk", `"$($l.TargetPath)|$($l.Arguments)"; Remove-Item -LiteralPath $f`)
		// The folder is spelled in two ways there (RUNNER~1), so only its end.
		if !strings.HasSuffix(got, `\Programs\`+filepath.Base(newExe)+"|-no-tray") {
			t.Errorf("the shortcut on the desktop: %q", got)
		}
	}

	// ---------- nothing carries the old name any more ----------
	for _, gone := range []string{old.DataDir, filepath.Dir(old.ConfigFile), exe, exe + ".bak"} {
		if _, err := os.Lstat(gone); err == nil {
			t.Errorf("still there: %s", gone)
		}
	}
	for _, there := range []string{now.ConfigFile, now.LogFile, filepath.Join(now.DataDir, "keyring.json"), newExe,
		filepath.Join(now.DataDir, oldname.BackupDir, "keyring.json")} {
		if _, err := os.Stat(there); err != nil {
			t.Error(err)
		}
	}
	if on, _ := (autostart.Entry{Name: oldname.Name}).Enabled(); on {
		t.Error("the old start with the computer is still on")
	}
	if on, _ := (autostart.Entry{Name: appName}).Enabled(); !on {
		t.Error("the start with the computer is off")
	}
	log, _ := os.ReadFile(now.LogFile)
	if !strings.Contains(string(log), "settings and data moved") {
		t.Errorf("no note in the log:\n%s", log)
	}
	if strings.Contains(string(log), "level=ERROR") {
		t.Errorf("errors in the log:\n%s", log)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func dataFiles(t *testing.T, dir string) (list []string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error { // ignore: no folder, no files
		if err == nil && !d.IsDir() {
			list = append(list, p)
		}
		return nil
	})
	return list
}

// livePage is a browser with one program behind it.
type livePage struct {
	t    *testing.T
	port int
	http *http.Client
}

func (p *livePage) url(path string) string { return fmt.Sprintf("http://127.0.0.1:%d%s", p.port, path) }

func (p *livePage) start(exe string, args ...string) *exec.Cmd {
	p.t.Helper()
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	must(p.t, cmd.Start())
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if resp, err := http.Get(p.url("/favicon.ico")); err == nil {
			resp.Body.Close()
			return cmd
		}
		if time.Now().After(end) {
			p.t.Fatal("the program does not answer")
		}
	}
}

// login signs in; the first time it also gives the browser the key.
func (p *livePage) login(paths appPaths, path string) {
	p.t.Helper()
	if p.http == nil {
		jar, err := cookiejar.New(nil)
		must(p.t, err)
		p.http = &http.Client{Jar: jar, Timeout: 60 * time.Second}
		key, err := os.ReadFile(filepath.Join(paths.DataDir, "page.key"))
		must(p.t, err)
		p.get("/?t=" + url.QueryEscape(strings.TrimSpace(string(key))))
	}
	p.post(path, map[string]string{"password": "only for this test"}, nil)
}

func (p *livePage) get(path string) (int, []byte) {
	p.t.Helper()
	resp, err := p.http.Get(p.url(path))
	must(p.t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	must(p.t, err)
	return resp.StatusCode, body
}

func (p *livePage) post(path string, what, into any) {
	p.t.Helper()
	raw, err := json.Marshal(what)
	must(p.t, err)
	resp, err := p.http.Post(p.url(path), "application/json", bytes.NewReader(raw))
	must(p.t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		p.t.Fatalf("%s: %d %s", path, resp.StatusCode, body)
	}
	if into != nil {
		must(p.t, json.Unmarshal(body, into))
	}
}

func (p *livePage) upload(vault, name string, data []byte) {
	p.t.Helper()
	req, err := http.NewRequest(http.MethodPut, p.url("/api/upload?mode=keep&vault="+vault+"&path="+name), bytes.NewReader(data))
	must(p.t, err)
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := p.http.Do(req)
	must(p.t, err)
	defer resp.Body.Close()
	if body, _ := io.ReadAll(resp.Body); resp.StatusCode != http.StatusOK {
		p.t.Fatalf("upload %s: %d %s", name, resp.StatusCode, body)
	}
}
