// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// step waits until the job has reached a step and returns it.
func (p *page) step(id, step string) map[string]any {
	p.t.Helper()
	var last map[string]any
	for range 750 {
		_, body := p.get("/api/jobs")
		var res struct{ Jobs []map[string]any }
		json.Unmarshal(body, &res)
		for _, j := range res.Jobs {
			if id == "" || j["id"] == id {
				if last = j; j["step"] == step {
					return j
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	p.t.Fatalf("never reached %q: %v", step, last)
	return nil
}

// nothingLeft: no download leaves anything behind.
func (p *page) nothingLeft() {
	p.t.Helper()
	for _, dir := range []string{p.srv.workDir(), p.srv.downloadsDir()} {
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			p.t.Errorf("left in %s: %v", filepath.Base(dir), left)
		}
	}
}

// goesOnScript loads the first half and stands still; the next run finds that
// half and finishes. Every run writes a line into runs.
func goesOnScript(runs string) string {
	return `echo run >> "` + runs + `"
echo 'CBI NA A long film'; echo 'CBN "dl/0-1.mp4" A long film'; echo "CBP 1 2 NA"
[ -f dl/0-1.mp4.part ] || { head -c 3000000 /dev/zero > dl/0-1.mp4.part; sleep 60; }
head -c 6000000 /dev/zero >> dl/0-1.mp4.part; mv dl/0-1.mp4.part dl/0-1.mp4
`
}

func lines(file string) int {
	b, _ := os.ReadFile(file)
	return strings.Count(string(b), "\n")
}

// A break: the download stops, keeps what it has and goes on with it.
func TestDownloadTakesABreak(t *testing.T) {
	p, id := vaultPage(t)
	site, runs := videoSite(t), filepath.Join(t.TempDir(), "runs")
	fakeFFmpeg(t, p, "exit 0\n")
	fakeYtDlp(t, p, goesOnScript(runs))
	job := p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/watch"})["job"].(string)
	p.step(job, "load")
	for i := 0; lines(runs) == 0 && i < 200; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond) // the half is written
	if out := p.mustPost("/api/jobs/pause", map[string]any{"id": job, "on": true}); out["ok"] != true {
		t.Fatal(out)
	}
	if j := p.step(job, "paused"); j["paused"] != true || j["state"] != "running" {
		t.Fatalf("job %v", j)
	}
	if len(p.srv.jobs.Busy()) > 0 {
		t.Error("a paused download puts an update off")
	}
	p.mustPost("/api/jobs/pause", map[string]any{"id": job, "on": false})
	if j := p.waitJob(job); j["state"] != "done" || lines(runs) != 2 {
		t.Fatalf("%d runs, job %v", lines(runs), j)
	}
	if got := p.list(id, ""); got != "A long film.mp4" {
		t.Errorf("vault: %s", got)
	}
	p.nothingLeft()
}

// The program ends in the middle of a download and starts again: once the
// keyring is open, the download goes on. One that is stopped does not.
func TestDownloadSurvivesARestart(t *testing.T) {
	p, id := vaultPage(t)
	site, runs := videoSite(t), filepath.Join(t.TempDir(), "runs")
	fakeFFmpeg(t, p, "exit 0\n")
	fakeYtDlp(t, p, goesOnScript(runs))
	body := map[string]any{"vault": id, "path": "", "quality": "720", "videos": []any{
		map[string]any{"url": site + "/watch", "title": "One"}, map[string]any{"url": site + "/Film.mp4", "title": "Two", "name": "Second"}}}
	job := p.mustPost("/api/files/fetch", body)["job"].(string)
	p.step(job, "load")
	for i := 0; lines(runs) == 0 && i < 200; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	p.srv.Close()
	left, _ := os.ReadDir(p.srv.downloadsDir())
	if len(left) != 1 {
		t.Fatalf("kept: %v", left)
	}
	// What is on the disk does not say what is loaded.
	note, err := os.ReadFile(filepath.Join(p.srv.downloadsDir(), left[0].Name(), downloadNote))
	if err != nil || strings.Contains(string(note), "watch") || strings.Contains(string(note), id) {
		t.Errorf("the note: %q %v", note, err)
	}
	os.MkdirAll(filepath.Join(p.srv.downloadsDir(), "broken", "1"), 0o700) // of a crash

	again := startIn(t, p.dir, nil)
	again.srv.ffmpeg, again.srv.ytdlp = p.srv.ffmpeg, p.srv.ytdlp
	p.app.Close()
	again.enter()
	again.mustPost("/api/unlock", map[string]string{"password": master})
	var j map[string]any
	for range 100 {
		if list := again.srv.jobs.List(); len(list) == 1 {
			j = again.waitJob(list[0].ID)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if j["state"] != "done" || lines(runs) != 2 || j["count"] != 2.0 || j["dir"] != nil {
		t.Fatalf("%d runs, job %v", lines(runs), j)
	}
	if got := again.list(id, ""); got != "A long film.mp4 Second.mp4" {
		t.Errorf("vault: %s", got)
	}
	again.nothingLeft()

	os.Remove(runs)
	job = again.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/watch", "name": "Other"})["job"].(string)
	again.step(job, "load")
	again.mustPost("/api/jobs/cancel", map[string]any{"id": job})
	again.srv.jobs.Wait()
	again.nothingLeft()
}

// The vault cannot be reached when the video is loaded: the last step is
// tried again, nothing is loaded a second time.
func TestDownloadSavesAgain(t *testing.T) {
	p, id := vaultPage(t)
	site, runs := videoSite(t), filepath.Join(t.TempDir(), "runs")
	waits, tries := saveWaits, saveTries
	saveWaits = []time.Duration{50 * time.Millisecond, time.Hour}
	t.Cleanup(func() { saveWaits, saveTries = waits, tries })
	fakeFFmpeg(t, p, "exit 0\n")
	fakeYtDlp(t, p, `echo run >> "`+runs+`"; head -c 6000000 /dev/zero > dl/Film.mp4`)
	away := true
	p.srv.saving = func() error {
		if away {
			return os.ErrDeadlineExceeded
		}
		return nil
	}
	job := p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/watch"})["job"].(string)
	var wait map[string]any
	for range 500 { // the second pause is a long one
		j := p.step(job, "saveagain")
		wait, _ = j["live"].(map[string]any)["wait"].(map[string]any)
		if wait != nil && wait["until"].(float64) > float64(time.Now().Add(time.Minute).Unix()) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if wait == nil || wait["msg"] == "" {
		t.Fatalf("wait: %v", wait)
	}
	away = false
	p.mustPost("/api/jobs/pause", map[string]any{"id": job, "on": false}) // "try now"
	if j := p.waitJob(job); j["state"] != "done" || lines(runs) != 1 {
		t.Fatalf("%d runs, job %v", lines(runs), j)
	}
	if got := p.list(id, ""); got != "Film.mp4" {
		t.Errorf("vault: %s", got)
	}
	p.nothingLeft()

	// At some time it is enough, and that is said.
	away, saveTries = true, 1
	job = p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/watch", "name": "B"})["job"].(string)
	if j := p.waitJob(job); j["state"] != "failed" {
		t.Fatalf("job %v", j)
	}
	p.nothingLeft()
}

// Clean names, subtitles, only the sound, and what is said when there is no
// room or a login is wanted.
func TestDownloadHow(t *testing.T) {
	p, id := vaultPage(t)
	site := videoSite(t)
	fakeFFmpeg(t, p, "exit 0\n")
	fakeYtDlp(t, p, `case "$*" in
*--write-subs*playlist-items\ 1*) echo one > dl/0-1.de.srt; echo two > dl/0-1.en-US.srt; exit 0 ;;
*--write-subs*) exit 0 ;;
*--audio-format\ mp3*) echo 'CBN "dl/0-1.mp3" A song'; head -c 200000 /dev/zero > dl/0-1.mp3; exit 0 ;;
esac
echo 'CBN "dl/0-1.mp4" My_Film (2020) 1080p WEB'; echo 'CBI NA My_Film (2020) 1080p WEB'
head -c 1200000 /dev/zero > dl/0-1.mp4
`)
	out := p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "clean": true, "subs": "de,en", "videos": []any{
		map[string]any{"url": site + "/watch"}, map[string]any{"url": site + "/watch", "item": 2, "name": "No subs"}}})
	j := p.waitJob(out["job"].(string))
	live := j["live"].(map[string]any)
	if none, _ := live["noSubs"].([]any); j["state"] != "done" || len(none) != 1 {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, ""); got != "My.Film.2020.1080p.de.srt My.Film.2020.1080p.en-US.srt My.Film.2020.1080p.mp4 No subs.mp4" {
		t.Errorf("vault: %s", got)
	}
	j = p.waitJob(p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "quality": "mp3", "url": site + "/watch"})["job"].(string))
	if got := p.list(id, ""); j["state"] != "done" || !strings.Contains(got, "A song.mp3") {
		t.Errorf("sound: %s, job %v", got, j)
	}
	fakeYtDlp(t, p, `echo 'CBF 60 1080 99000000000000000'; echo 'CBI NA Huge'; sleep 20`)
	j = p.waitJob(p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/watch"})["job"].(string))
	if e, _ := j["error"].(map[string]any); e["msg"] != "The disk of this computer has too little room for this video." {
		t.Errorf("no room: %v", j)
	}
	fakeYtDlp(t, p, `echo 'ERROR: [x] 1: Login required' >&2; exit 1`)
	j = p.waitJob(p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/watch"})["job"].(string))
	if live := j["live"].(map[string]any); live["login"] == nil {
		t.Errorf("login: %v", j)
	}
	p.nothingLeft()
	if code, _ := p.post("/api/files/fetch", map[string]any{"vault": id, "path": "", "subs": "x", "url": site + "/watch"}); code != http.StatusBadRequest {
		t.Errorf("subs x: %d", code)
	}
}

// Firefox's logins are used only when the owner allowed it: first where no
// cookies are kept for the site, after them where there are.
func TestFirefoxLogins(t *testing.T) {
	p, id := vaultPage(t)
	site := videoSite(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	profile := filepath.Join(home, ".mozilla", "firefox", "x.default")
	os.MkdirAll(profile, 0o700)
	os.WriteFile(filepath.Join(profile, "cookies.sqlite"), []byte("SQLite format 3\x00"+strings.Repeat("\x02", 496)), 0o600)
	args := filepath.Join(t.TempDir(), "args")
	fakeFFmpeg(t, p, "exit 0\n")
	fakeYtDlp(t, p, `echo "$*" >> "`+args+`"; echo 'ERROR: [x] 1: Login required' >&2; exit 1`)
	load := func() string {
		os.Remove(args)
		p.waitJob(p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "url": site + "/watch"})["job"].(string))
		b, _ := os.ReadFile(args)
		s := ""
		for l := range strings.Lines(string(b)) {
			switch {
			case strings.Contains(l, "--cookies-from-browser firefox:"):
				s += "f"
			case strings.Contains(l, "--cookies "):
				s += "k"
			default:
				s += "-"
			}
		}
		return s
	}
	if got := load(); got != "-" {
		t.Errorf("not allowed: %s", got)
	}
	_, body := p.get("/api/logins")
	if !strings.Contains(string(body), `"firefox":{"found":true,"may":true,"on":false}`) {
		t.Errorf("%s", body)
	}
	p.mustPost("/api/logins/firefox", map[string]any{"on": true})
	if got := load(); got != "f" {
		t.Errorf("allowed: %s", got)
	}
	if out := p.mustPost("/api/logins", map[string]any{"text": "a=1; b=2"}); out["needSite"] != true {
		t.Errorf("no site: %v", out)
	}
	p.mustPost("/api/logins", map[string]any{"text": "a=1; b=2", "site": "https://example.org/x"})
	if got := load(); got != "fk" {
		t.Errorf("cookies of another site: %s", got)
	}
	p.mustPost("/api/logins", map[string]any{"text": `[{"domain":"127.0.0.1","name":"sid","value":"1","path":"/"}]`})
	if got := load(); got != "kf" {
		t.Errorf("cookies of the site: %s", got)
	}
	p.nothingLeft()
}
