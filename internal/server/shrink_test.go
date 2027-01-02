// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/shrink"
)

// The owner sets how videos are converted; whatever the page sends is put
// into its range, and the settings stay after a restart.
func TestShrinkSettings(t *testing.T) {
	p, _ := vaultPage(t)
	var got struct {
		Settings    shrink.Settings `json:"settings"`
		Defaults    shrink.Settings `json:"defaults"`
		PresetsHevc []string        `json:"presetsHevc"`
		Resolutions []int           `json:"resolutions"`
	}
	read := func() {
		t.Helper()
		code, body := p.get("/api/shrink/settings")
		if code != http.StatusOK || json.Unmarshal(body, &got) != nil {
			t.Fatalf("settings: %d %s", code, body)
		}
	}
	read()
	if got.Settings != shrink.Defaults() || got.Defaults != shrink.Defaults() || len(got.PresetsHevc) == 0 || len(got.Resolutions) == 0 {
		t.Fatalf("defaults: %+v", got)
	}
	out := p.mustPost("/api/shrink/settings", map[string]any{"settings": map[string]any{
		"codec": "av1", "vmaf": 96, "presetAv1": 0, "maxRes": 900, "language": "eng",
	}})
	if out["saved"] != true {
		t.Fatalf("save: %v", out)
	}
	read()
	want := shrink.Defaults()
	want.Codec, want.VMAF, want.PresetAV1, want.Language = shrink.CodecAV1, 96, 0, "eng" // 900 is no choice: it stays
	if got.Settings != want {
		t.Fatalf("saved %+v, want %+v", got.Settings, want)
	}
	if again := p.srv.loadPrefs(); again.Shrink == nil || *again.Shrink != want {
		t.Fatalf("after a restart: %+v", again.Shrink)
	}
	if code, _ := p.post("/api/shrink/settings", map[string]any{"settings": "nonsense"}); code != http.StatusBadRequest {
		t.Fatalf("nonsense: %d", code)
	}
}

// An account that only watches cannot convert, an administrator can, and
// only the owner changes the settings.
func TestShrinkOnlyForAdministrators(t *testing.T) {
	p, id := vaultPage(t)
	p.upload(id, "Films/Film.mkv", "film", "")
	anna, err := p.app.AddAccount("Anna", "four short easy words", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.app.Tick(anna.ID, id, "Films", true); err != nil {
		t.Fatal(err)
	}
	if _, err := p.app.AddAccount("Admin", "the admin password", true); err != nil {
		t.Fatal(err)
	}
	user := newDevice(t, p, RemoteOptions{})
	if code, _ := user.post("/api/account/signin", map[string]string{"name": "Anna", "password": "four short easy words"}); code != http.StatusOK {
		t.Fatal("user sign in")
	}
	videos := map[string]any{"vault": id, "paths": []string{"Films/Film.mkv"}}
	for _, route := range []string{"/api/shrink/look", "/api/shrink/start", "/api/mp4/look", "/api/mp4/start"} {
		if code, _ := user.post(route, videos); code != http.StatusForbidden {
			t.Errorf("%s as user: %d", route, code)
		}
	}
	if code, _ := user.get("/api/shrink/settings"); code != http.StatusForbidden {
		t.Errorf("settings as user: %d", code)
	}

	admin := newDevice(t, p, RemoteOptions{})
	if code, _ := admin.post("/api/account/signin", map[string]string{"name": "Admin", "password": "the admin password"}); code != http.StatusOK {
		t.Fatal("admin sign in")
	}
	if code, body := admin.get("/api/shrink/settings"); code != http.StatusOK || !strings.Contains(string(body), `"codec":"hevc"`) {
		t.Fatalf("settings as admin: %d %s", code, body)
	}
	if code, _ := user.post("/api/shrink/settings", map[string]any{"settings": map[string]any{"codec": "av1"}}); code != http.StatusForbidden {
		t.Fatalf("a user changed the settings: %d", code)
	}
	// Since 0.36.1 (the user's wish) administrators change them too.
	if code, body := admin.post("/api/shrink/settings", map[string]any{"settings": map[string]any{"codec": "av1", "presetNvenc": "p7"}}); code != http.StatusOK {
		t.Fatalf("an administrator could not change the settings: %d %s", code, body)
	}
	if set := p.srv.shrinkSettings(); set.Codec != shrink.CodecAV1 || set.PresetNVENC != "p7" {
		t.Fatalf("not saved: %+v", set)
	}
	// Without ffprobe the look asks for FFmpeg first.
	p.srv.ffmpeg = ffmpeg.Fixed(filepath.Join(t.TempDir(), "ffmpeg"))
	if code, body := admin.post("/api/shrink/look", videos); code != http.StatusConflict {
		t.Fatalf("look without ffprobe: %d %s", code, body)
	}
	if p.srv.shrinkSettings().Codec != shrink.CodecAV1 {
		t.Fatal("settings changed by the look")
	}
}

func TestShrinkRefusesBadRequests(t *testing.T) {
	p, id := vaultPage(t)
	many := make([]string, shrinkLookMax+1)
	for i := range many {
		many[i] = "Films/" + strconv.Itoa(i) + ".mkv"
	}
	for _, bad := range []map[string]any{
		{"vault": id, "paths": []string{}},
		{"vault": id, "paths": []string{"../x.mkv"}},
		{"vault": id, "paths": many},
	} {
		if code, _ := p.post("/api/shrink/look", bad); code != http.StatusBadRequest {
			t.Errorf("look %v: %d", bad["paths"], code)
		}
	}
	for _, bad := range [][]string{{}, {"../x.mkv"}, {""}} {
		if code, _ := p.post("/api/shrink/start", map[string]any{"vault": id, "paths": bad}); code == http.StatusOK {
			t.Errorf("start %q: %d", bad, code)
		}
	}
}

// A film or a song that streams, on the page or to Infuse, makes a
// conversion give way; a text does not.
func TestStreamingMakesAConversionGiveWay(t *testing.T) {
	p, id := vaultPage(t)
	for _, f := range []string{"Films/A.mp4", "Notes.txt"} {
		if code, out := p.upload(id, f, "content of "+f, ""); code != http.StatusOK {
			t.Fatalf("upload %s: %d %v", f, code, out)
		}
	}
	open := func(f string) {
		t.Helper()
		u := p.mustPost("/api/open", map[string]string{"vault": id, "path": f})["url"].(string)
		if code, _ := p.get(u); code != http.StatusOK {
			t.Fatalf("stream %s: %d", f, code)
		}
	}
	open("Notes.txt")
	if p.srv.yield.Streaming() {
		t.Fatal("a text counts as streaming")
	}
	open("Films/A.mp4")
	if !p.srv.yield.Streaming() {
		t.Fatal("the film did not count")
	}

	p2, id2 := vaultPage(t) // a fresh gate
	p2.upload(id2, "Films/A.mp4", "content", "")
	if _, err := p2.app.AddAccount("Admin", "the admin password", true); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(p2.srv.RemoteHandler(RemoteOptions{}))
	t.Cleanup(ts.Close)
	infuse := davClient{t: t, base: ts.URL, name: "Admin", pass: "the admin password"}
	if code, _ := infuse.do("PROPFIND", "/dav/Films/Films/", "", map[string]string{"Depth": "1"}); code != http.StatusMultiStatus {
		t.Fatalf("listing: %d", code)
	}
	if p2.srv.yield.Streaming() {
		t.Fatal("a listing counts as streaming")
	}
	if code, _ := infuse.do(http.MethodGet, "/dav/Films/Films/A.mp4", "", nil); code != http.StatusOK {
		t.Fatalf("play: %d", code)
	}
	if !p2.srv.yield.Streaming() {
		t.Fatal("Infuse did not count")
	}
}

// sharing tells the share at most every tick, and always at the end.
func TestSharingTellsNowAndThen(t *testing.T) {
	now := time.Date(2026, 12, 18, 1, 0, 0, 0, time.UTC)
	var told []float64
	s := newSharing(bytes.NewReader(make([]byte, 1000)), 1000, func(f float64) { told = append(told, f) })
	s.clock = func() time.Time { return now }
	buf := make([]byte, 100)
	for i := 0; i < 5; i++ {
		s.Read(buf)
	}
	now = now.Add(time.Second)
	s.Read(buf)
	if _, err := io.Copy(io.Discard, s); err != nil {
		t.Fatal(err)
	}
	if len(told) != 3 || told[0] != 0.1 || told[1] != 0.6 || told[2] != 1 {
		t.Fatalf("told %v", told)
	}
}

// realFFmpeg is the real FFmpeg of the tests, with ffprobe beside it
// (CRYPTCENTRAL_TEST_FFMPEG, as in package ffmpeg).
func realFFmpeg(t *testing.T) string {
	t.Helper()
	exe := os.Getenv("CRYPTCENTRAL_TEST_FFMPEG")
	if exe == "" || exe == "original" {
		t.Skip("CRYPTCENTRAL_TEST_FFMPEG not set to an FFmpeg with ffprobe beside it")
	}
	if _, ok := ffmpeg.Fixed(exe).ProbePath(); !ok {
		t.Skip("no ffprobe beside " + exe)
	}
	return exe
}

// testVideo makes a video of seconds in codec with FFmpeg's own pictures
// and German sound, and returns its bytes.
func testVideo(t *testing.T, exe, name, codec string, seconds int) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	cmd := exec.Command(exe, "-hide_banner", "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=25:duration="+strconv.Itoa(seconds),
		"-f", "lavfi", "-i", "sine=frequency=440:duration="+strconv.Itoa(seconds),
		"-c:v", codec, "-b:v", "8M", "-c:a", "aac", "-ac", "2", "-metadata:s:a:0", "language=ger", file)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The whole way with the real FFmpeg: the look says what converting
// would do, the job fetches, converts, checks and saves the result next to
// the original under its clean name, deletes the original as asked, and
// leaves the short H.264 as it is. Nothing stays in the work folder.
func TestShrinkWithRealFFmpeg(t *testing.T) {
	exe := realFFmpeg(t)
	p, id := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	if code, out := p.upload(id, "Films/Clip (2026).mkv", testVideo(t, exe, "a.mkv", "mpeg2video", 12), ""); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, out)
	}
	if code, out := p.upload(id, "Films/short.mp4", testVideo(t, exe, "b.mp4", "libx264", 10), ""); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, out)
	}
	videos := []string{"Films/Clip (2026).mkv", "Films/short.mp4"}
	code, body := p.get("/api/ffmpeg")
	if code != http.StatusOK || !strings.Contains(string(body), `"probe":true`) {
		t.Fatalf("ffmpeg: %d %s", code, body)
	}
	look := p.mustPost("/api/shrink/look", map[string]any{"vault": id, "paths": videos})
	looked := look["looked"].(map[string]any)
	clip, short := looked["Films/Clip (2026).mkv"].(map[string]any), looked["Films/short.mp4"].(map[string]any)
	if clip["convert"] != true || clip["always"] != true || clip["target"] != "Clip.2026.720p.h265.mp4" || clip["size"].(float64) <= 0 {
		t.Fatalf("clip: %v", clip)
	}
	if short["convert"] == true || short["reason"] != shrink.StaysShort {
		t.Fatalf("short: %v", short)
	}

	out := p.mustPost("/api/shrink/start", map[string]any{"vault": id, "paths": videos, "delete": true})
	j := p.waitLong(out["job"].(string), 3*time.Minute) // converting takes a while
	if j["state"] != "done" || j["kind"] != "shrink" {
		t.Fatalf("job %v", j)
	}
	live := j["live"].(map[string]any)
	done := live["done"].([]any)
	first, second := done[0].(map[string]any), done[1].(map[string]any)
	if first["converted"] != true || first["result"] != "Films/Clip.2026.720p.h265.mp4" || first["deleted"] != true ||
		first["after"].(float64) <= 0 || first["crf"].(float64) == 0 {
		t.Fatalf("clip: %v", first)
	}
	if second["converted"] == true || second["reason"] != shrink.StaysShort || second["deleted"] == true {
		t.Fatalf("short: %v", second)
	}
	if live["encoder"] == "" || live["files"].(float64) != 2 {
		t.Fatalf("live: %v", live)
	}
	if got := p.list(id, "Films"); got != "Clip.2026.720p.h265.mp4 short.mp4" {
		t.Fatalf("folder: %s", got)
	}
	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}

	// Once more: the result is in the target format, nothing is done.
	out = p.mustPost("/api/shrink/start", map[string]any{"vault": id, "paths": []string{"Films/Clip.2026.720p.h265.mp4"}})
	j = p.waitLong(out["job"].(string), time.Minute)
	again := j["live"].(map[string]any)["done"].([]any)[0].(map[string]any)
	if j["state"] != "done" || again["reason"] != shrink.StaysTarget {
		t.Fatalf("again: %v", j)
	}
	if got := p.list(id, "Films"); got != "Clip.2026.720p.h265.mp4 short.mp4" {
		t.Fatalf("folder after once more: %s", got)
	}
}

// waitLong is waitJob for a job that takes longer.
func (p *page) waitLong(id string, most time.Duration) map[string]any {
	p.t.Helper()
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		code, body := p.get("/api/jobs")
		var res struct{ Jobs []map[string]any }
		if code != http.StatusOK || json.Unmarshal(body, &res) != nil {
			p.t.Fatalf("jobs: %d %s", code, body)
		}
		for _, j := range res.Jobs {
			if j["id"] == id && j["state"] != "running" {
				return j
			}
		}
	}
	p.t.Fatalf("job %s did not end in %v", id, most)
	return nil
}

// A stop while FFmpeg converts leaves the original as it was, makes
// nothing new, and empties the work folder.
func TestShrinkStopLeavesTheOriginal(t *testing.T) {
	exe := realFFmpeg(t)
	p, id := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	p.upload(id, "Films/Clip.mkv", testVideo(t, exe, "a.mkv", "mpeg2video", 25), "")
	id2 := p.mustPost("/api/shrink/start", map[string]any{"vault": id, "paths": []string{"Films/Clip.mkv"}, "delete": true})["job"].(string)
	for end := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if j, _ := p.srv.jobs.Get(id2); j.Step == shrink.StepConvert {
			break
		}
		if time.Now().After(end) {
			t.Fatal("never converted")
		}
	}
	if out := p.mustPost("/api/jobs/cancel", map[string]string{"id": id2}); out["cancelled"] != true {
		t.Fatalf("cancel: %v", out)
	}
	for end := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if j, _ := p.srv.jobs.Get(id2); !j.Ended.IsZero() { // the state says cancelled at once, the end comes after
			if j.State != "cancelled" {
				t.Fatalf("job %+v", j)
			}
			break
		}
		if time.Now().After(end) {
			t.Fatal("the job did not end")
		}
	}
	if got := p.list(id, "Films"); got != "Clip.mkv" {
		t.Fatalf("folder: %s", got)
	}
	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}
	select {
	case p.srv.shrinkSlot <- struct{}{}: // the turn was given back
		<-p.srv.shrinkSlot
	default:
		t.Fatal("the turn was not given back")
	}
}

// A folder chosen for converting stands for its videos: with inside the
// list holds what lies right in it, with deep everything below.
func TestListInsideAFolder(t *testing.T) {
	p, id := vaultPage(t)
	for _, f := range []string{"Films/a.mkv", "Films/b.txt", "Films/Sub/c.mkv", "Films/.hidden.mkv"} {
		p.upload(id, f, "x", "")
	}
	paths := func(body map[string]any) string {
		var out []string
		for _, e := range body["entries"].([]any) {
			out = append(out, e.(map[string]any)["path"].(string))
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		ask  map[string]any
		want string
	}{
		{map[string]any{"vault": id, "paths": []string{"Films"}}, "Films"},
		{map[string]any{"vault": id, "paths": []string{"Films"}, "inside": true}, "Films Films/Sub Films/a.mkv Films/b.txt"},
		{map[string]any{"vault": id, "paths": []string{"Films"}, "inside": true, "deep": true}, "Films Films/Sub Films/a.mkv Films/b.txt Films/Sub/c.mkv"},
	} {
		if got := paths(p.mustPost("/api/files/names/list", c.ask)); got != c.want {
			t.Errorf("%v: %s, want %s", c.ask, got, c.want)
		}
	}
}

// noiseVideo makes a video of noise, which no codec makes much smaller:
// converting it never pays. It returns its bytes.
func noiseVideo(t *testing.T, exe string, seconds int) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "noise.mp4")
	cmd := exec.Command(exe, "-hide_banner", "-v", "error", "-y",
		"-f", "lavfi", "-i", "nullsrc=size=1280x720:rate=8:duration="+strconv.Itoa(seconds)+",geq=lum='random(1)*255':cb=128:cr=128",
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "30", "-pix_fmt", "yuv420p", "-an", file)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A video measured and not worth converting gets CloudForge's mark in its
// name, in the vault (0.35.1): nothing else is made, the place of the
// player follows, and the next look knows it without measuring.
func TestShrinkMarksWhatDoesNotPay(t *testing.T) {
	exe := realFFmpeg(t)
	p, id := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	p.mustPost("/api/shrink/settings", map[string]any{"settings": map[string]any{
		"minSaving": 80, "windows": 4, "windowSec": 5, "presetHevc": "ultrafast", "encoder": "cpu", "vmaf": 80, "vmafLow": 70,
	}})
	if code, out := p.upload(id, "Films/Noise 2026.mp4", noiseVideo(t, exe, 30), ""); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, out)
	}
	p.mustPost("/api/position", map[string]any{"vault": id, "path": "Films/Noise 2026.mp4", "position": 10, "duration": 30})
	out := p.mustPost("/api/shrink/start", map[string]any{"vault": id, "paths": []string{"Films/Noise 2026.mp4"}})
	j := p.waitLong(out["job"].(string), 5*time.Minute)
	done := j["live"].(map[string]any)["done"].([]any)[0].(map[string]any)
	if j["state"] != "done" || done["converted"] == true || done["reason"] != shrink.StaysPays || done["marked"] != "Films/Noise.2026.cf.720p.h264.mp4" {
		t.Fatalf("job %v", j)
	}
	if got := p.list(id, "Films"); got != "Noise.2026.cf.720p.h264.mp4" {
		t.Fatalf("folder: %s", got)
	}
	if out := p.mustPost("/api/open", map[string]string{"vault": id, "path": "Films/Noise.2026.cf.720p.h264.mp4"}); out["position"] != 10.0 {
		t.Fatalf("the position did not follow: %v", out)
	}
	look := p.mustPost("/api/shrink/look", map[string]any{"vault": id, "paths": []string{"Films/Noise.2026.cf.720p.h264.mp4"}})
	if v := look["looked"].(map[string]any)["Films/Noise.2026.cf.720p.h264.mp4"].(map[string]any); v["convert"] == true || v["reason"] != shrink.StaysChecked {
		t.Fatalf("look: %v", v)
	}
	if left, _ := os.ReadDir(p.srv.workDir()); len(left) != 0 {
		t.Errorf("left in the work folder: %v", left)
	}
}

// "Convert anyway": a video with CloudForge's mark stays unless the start
// names it in force; then it is looked at as any other (here: too short).
func TestShrinkForcePassesOverTheMark(t *testing.T) {
	exe := realFFmpeg(t)
	p, id := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	video := "Films/short.cf.h264.mp4"
	if code, out := p.upload(id, video, testVideo(t, exe, "b.mp4", "libx264", 10), ""); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, out)
	}
	reason := func(force []string) any {
		t.Helper()
		out := p.mustPost("/api/shrink/start", map[string]any{"vault": id, "paths": []string{video}, "force": force})
		j := p.waitLong(out["job"].(string), time.Minute)
		if j["state"] != "done" {
			t.Fatalf("job %v", j)
		}
		return j["live"].(map[string]any)["done"].([]any)[0].(map[string]any)["reason"]
	}
	if r := reason(nil); r != shrink.StaysChecked {
		t.Fatalf("without force: %v", r)
	}
	if r := reason([]string{"/" + video}); r != shrink.StaysShort {
		t.Fatalf("with force: %v", r)
	}
	if got := p.list(id, "Films"); got != "short.cf.h264.mp4" {
		t.Fatalf("folder: %s", got)
	}
}
