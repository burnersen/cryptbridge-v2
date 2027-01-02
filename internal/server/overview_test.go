// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/operations"
	"golang.org/x/image/webp"

	"github.com/burnersen/CryptCentral/internal/drive"
	"github.com/burnersen/CryptCentral/internal/ffmpeg"
	"github.com/burnersen/CryptCentral/internal/probe"
	"github.com/burnersen/CryptCentral/internal/sheet"
	"github.com/burnersen/CryptCentral/internal/tuning"
	"github.com/burnersen/CryptCentral/internal/vault"
)

// overviewFilm is a film that begins black and then shows moving pictures,
// with a key frame every second.
func overviewFilm(t *testing.T, exe, name string, args ...string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	all := append([]string{"-hide_banner", "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25:duration=20,fade=in:0:25"}, args...)
	out, err := exec.Command(exe, append(all, "-g", "25", file)...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func overviewCells(t *testing.T, out map[string]any) []sheet.Cell {
	t.Helper()
	var cells []sheet.Cell
	list, _ := out["cells"].([]any)
	for _, c := range list {
		m := c.(map[string]any)
		cells = append(cells, sheet.Cell{X: int(m["x"].(float64)), Y: int(m["y"].(float64)), W: int(m["w"].(float64)), H: int(m["h"].(float64)), At: m["at"].(float64)})
	}
	raw, err := base64.StdEncoding.DecodeString(out["image"].(string))
	if err != nil {
		t.Fatal(err)
	}
	img, err := webp.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if float64(img.Bounds().Dx()) != out["w"].(float64) || float64(img.Bounds().Dy()) != out["h"].(float64) {
		t.Fatalf("the picture is %v, said %v × %v", img.Bounds(), out["w"], out["h"])
	}
	for i, c := range cells {
		if y := color.GrayModel.Convert(img.At(c.X+c.W/4, c.Y+c.H/4)).(color.Gray).Y; y < 5 {
			t.Errorf("cell %d is black", i)
		}
	}
	return cells
}

// TestOverview: made once, kept sealed, shown again without making it, also
// after the film was moved; a job makes those that are missing, on request
// as files in the vault.
func TestOverview(t *testing.T) {
	exe := realFFmpeg(t)
	p, id := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	p.upload(id, "Films/a.mkv", overviewFilm(t, exe, "a.mkv"), "")
	p.upload(id, "Films/b.mp4", overviewFilm(t, exe, "b.mp4", "-pix_fmt", "yuv420p"), "")
	p.upload(id, "Films/c.avi", overviewFilm(t, exe, "c.avi", "-c:v", "mpeg4", "-q:v", "4"), "")
	p.upload(id, "Films/broken.mkv", "this is no film at all", "")
	p.upload(id, "Films/note.txt", "text", "")

	ask := func(path string, more map[string]any) (int, map[string]any) {
		body := map[string]any{"vault": id, "path": path}
		for k, v := range more {
			body[k] = v
		}
		return p.post("/api/overview", body)
	}
	if code, out := ask("Films/a.mkv", nil); code != http.StatusOK || out["none"] != true {
		t.Fatalf("before it is made: %d %v", code, out)
	}
	for _, name := range []string{"a.mkv", "b.mp4", "c.avi"} {
		code, out := ask("Films/"+name, map[string]any{"make": true, "lang": "de"})
		if code != http.StatusOK {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		cells := overviewCells(t, out)
		if len(cells) != 20 {
			t.Errorf("%s: %d pictures", name, len(cells))
		}
		for i := 1; i < len(cells); i++ {
			if cells[i].At <= cells[i-1].At && name != "c.avi" {
				t.Errorf("%s: %v after %v", name, cells[i].At, cells[i-1].At)
			}
		}
		if len(out["lines"].([]any)) == 0 {
			t.Errorf("%s: no facts", name)
		}
	}
	if code, _ := ask("Films/broken.mkv", map[string]any{"make": true}); code != http.StatusUnprocessableEntity {
		t.Errorf("a broken film: %d", code)
	}
	if code, _ := ask("Films/note.txt", map[string]any{"make": true}); code != http.StatusBadRequest {
		t.Errorf("a text: %d", code)
	}

	// Sealed on the disk, and still there after the film got another place.
	files, _ := filepath.Glob(filepath.Join(p.dir, "sheets", "*", "*"))
	more, _ := filepath.Glob(filepath.Join(p.dir, "sheets", "*", "*", "*"))
	n := 0
	for _, f := range append(files, more...) {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		n++
		if bytes.Contains(b, []byte("WEBP")) || bytes.Contains(b, []byte("a.mkv")) {
			t.Errorf("%s lies in the clear", f)
		}
	}
	if n == 0 {
		t.Error("nothing was kept")
	}
	p.mustPost("/api/files/rename", map[string]string{"vault": id, "path": "Films/a.mkv", "name": "z.mkv"})
	// Another name, a much longer one: the header has it, the grid moved down.
	longer := strings.Repeat("a very long name of a film ", 5) + ".mkv"
	_, before := ask("Films/z.mkv", nil)
	p.mustPost("/api/files/rename", map[string]string{"vault": id, "path": "Films/z.mkv", "name": longer})
	code, after := ask("Films/"+longer, nil)
	if code != http.StatusOK || after["none"] == true || before["none"] == true {
		t.Fatalf("after a rename: %d %v", code, after["none"])
	}
	if a, b := overviewCells(t, before), overviewCells(t, after); len(a) != len(b) || b[0].Y <= a[0].Y || b[7].At != a[7].At {
		t.Errorf("the header did not follow the name: %v, %v", a[0], b[0])
	}
	p.mustPost("/api/files/rename", map[string]string{"vault": id, "path": "Films/" + longer, "name": "z.mkv"})

	// Trying settings out keeps nothing; the job keeps, saves and skips.
	set := map[string]any{"cols": 2, "rows": 2, "show": []string{"name"}, "times": true, "lang": "en", "save": "folder"}
	code, out := p.post("/api/overview/preview", map[string]any{"vault": id, "path": "Films/b.mp4", "settings": set})
	if code != http.StatusOK || len(overviewCells(t, out)) != 4 {
		t.Fatalf("preview: %d %v", code, out["msg"])
	}
	if _, out := ask("Films/b.mp4", nil); len(out["cells"].([]any)) != 20 {
		t.Error("trying out changed the overview")
	}
	start := func(again bool) map[string]any {
		out := p.mustPost("/api/overview/start", map[string]any{"vault": id, "paths": []string{"Films/z.mkv", "Films/b.mp4", "Films/broken.mkv"}, "settings": set, "again": again})
		return p.waitJob(out["job"].(string))
	}
	live := func(j map[string]any) string {
		l, _ := j["live"].(map[string]any)
		num := func(k string) string { f, _ := l[k].(float64); return strconv.Itoa(int(f)) }
		return num("made") + " " + num("skipped") + " " + num("bad")
	}
	if got := live(start(false)); got != "2 0 1" {
		t.Errorf("first round: made, skipped, bad = %s", got)
	}
	if got := live(start(false)); got != "0 2 1" {
		t.Errorf("second round: %s", got)
	}
	if got := live(start(true)); got != "2 0 1" {
		t.Errorf("once more: %s", got)
	}
	if _, out := ask("Films/b.mp4", nil); len(out["cells"].([]any)) != 4 {
		t.Error("the new one did not take the place of the old one")
	}
	// The page has it already: it hears only that. Another grid takes the
	// place of the old one without being asked to (the user's wish), in the
	// file too, also when that was made without a file in between.
	_, out = ask("Films/b.mp4", nil)
	old := out["stamp"]
	if _, out := ask("Films/b.mp4", map[string]any{"have": old}); out["same"] != true {
		t.Error("the same one was sent again")
	}
	size := func() float64 {
		t.Helper()
		_, info := p.post("/api/overview", map[string]any{"vault": id, "path": "Films/b.mp4"})
		raw, _ := base64.StdEncoding.DecodeString(info["image"].(string))
		d, err := p.app.Drive(id)
		if err != nil {
			t.Fatal(err)
		}
		e, err := d.Stat("Films/Overviews/b (overview).webp")
		if err != nil {
			t.Fatal(err)
		}
		return float64(e.Size) - float64(len(raw))
	}
	set["cols"] = 3
	if got := live(start(false)); got != "2 0 1" {
		t.Errorf("another grid: %s", got)
	}
	if _, out := ask("Films/b.mp4", map[string]any{"have": old}); out["same"] == true || len(overviewCells(t, out)) != 6 {
		t.Error("the page was not given the new grid")
	}
	if size() != 0 {
		t.Error("the file is still the old one")
	}
	set["cols"], set["save"] = 1, ""
	if got := live(start(false)); got != "2 0 1" {
		t.Errorf("without a file: %s", got)
	}
	set["save"] = "folder"
	if got := live(start(false)); got != "2 0 1" || size() != 0 {
		t.Errorf("the file followed later: %s", got)
	}
	if got := live(start(false)); got != "0 2 1" {
		t.Errorf("nothing new: %s", got)
	}
	// The user deleted the files and asked for another grid: that one it is.
	p.mustPost("/api/files/delete", map[string]any{"vault": id, "paths": []string{"Films/Overviews"}})
	for i := 0; p.list(id, "Films") != "b.mp4 broken.mkv c.avi note.txt z.mkv" && i < 100; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	set["cols"], set["rows"] = 4, 3
	if got := live(start(false)); got != "2 0 1" || size() != 0 {
		t.Errorf("after the files were deleted: %s", got)
	}
	if _, out := ask("Films/b.mp4", nil); len(overviewCells(t, out)) != 12 {
		t.Error("not the grid that was asked for")
	}
	// A single film: its window makes it and the file as well.
	set["cols"] = 2
	p.mustPost("/api/overview/settings", map[string]any{"settings": set})
	if _, out := ask("Films/b.mp4", map[string]any{"make": true, "anew": true, "lang": "en"}); len(overviewCells(t, out)) != 6 || size() != 0 {
		t.Error("one film made anew: not the grid that was asked for, or not the file")
	}
	if got := p.list(id, "Films/Overviews"); got != "b (overview).webp z (overview).webp" {
		t.Errorf("saved: %s", got)
	}
	// By the button a JPEG beside the film; the files of before stay as they are.
	save := func(film, want string) {
		t.Helper()
		if code, out := p.post("/api/overview/save", map[string]any{"vault": id, "path": film}); code != http.StatusOK || out["name"] != want {
			t.Errorf("beside the film: %d %v", code, out)
		}
	}
	// Called as the film (1.0.4). Once more: it takes the place of the last
	// one, but never that of a picture of the user's own.
	save("Films/b.mp4", "b.jpg")
	save("Films/b.mp4", "b.jpg")
	p.upload(id, "Films/z.JPG", "the poster of the user", "")
	save("Films/z.mkv", "z (overview).jpg")
	save("Films/z.mkv", "z (overview).jpg")
	// Drawn anew, large and sharp (1.0.4); the kept one stays small.
	_, small := ask("Films/b.mp4", nil)
	code, out = p.post("/api/overview/picture", map[string]any{"vault": id, "path": "Films/b.mp4", "quality": "high"})
	raw, _ := base64.StdEncoding.DecodeString(out["image"].(string))
	if pic, err := jpeg.DecodeConfig(bytes.NewReader(raw)); code != http.StatusOK || err != nil || pic.Width != 2560 || small["w"].(float64) != 1280 {
		t.Errorf("the large picture: %d %v %v, the kept one %v", code, pic, err, small["w"])
	}
	// As the settings say now, not as the kept one was drawn (1.0.5), and a
	// smaller file where that was chosen.
	set["light"], set["cols"] = true, 4
	p.mustPost("/api/overview/settings", map[string]any{"settings": set})
	_, out = p.post("/api/overview/picture", map[string]any{"vault": id, "path": "Films/b.mp4", "quality": "small"})
	light, _ := base64.StdEncoding.DecodeString(out["image"].(string))
	pic, err := jpeg.Decode(bytes.NewReader(light))
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _, _ := pic.At(2, 2).RGBA(); r>>8 < 240 || pic.Bounds().Dx() == 2560 || len(light) >= len(raw) {
		t.Errorf("not light or not smaller: %d, %v, %d of %d bytes", r>>8, pic.Bounds(), len(light), len(raw))
	}
	if _, out := ask("Films/b.mp4", nil); len(overviewCells(t, out)) != 6 {
		t.Error("the kept one was made anew without being asked for")
	}
	if got := p.list(id, "Films"); got != "Overviews b.jpg b.mp4 broken.mkv c.avi note.txt z (overview).jpg z.JPG z.mkv" {
		t.Errorf("beside the film: %s", got)
	}
	if got := p.list(id, "Films/Overviews"); got != "b (overview).webp z (overview).webp" {
		t.Errorf("the files of before: %s", got)
	}
}

// Everyone sees the overview of the films shared with them; settings, trying
// out and whole folders are for administrators, deleting all for the owner.
func TestOverviewWho(t *testing.T) {
	p, id := vaultPage(t)
	p.upload(id, "Films/a.mkv", "a film", "")
	p.upload(id, "Secret/b.mkv", "another film", "")
	signedIn := func(name string, admin bool) *device {
		acc, err := p.app.AddAccount(name, "four short easy words", admin)
		if err != nil {
			t.Fatal(err)
		}
		p.mustPost("/api/accounts/tick", map[string]any{"account": acc.ID, "vault": id, "path": "Films", "allow": true})
		d := newDevice(t, p, RemoteOptions{})
		if code, _ := d.post("/api/account/signin", map[string]string{"name": name, "password": "four short easy words"}); code != http.StatusOK {
			t.Fatal("sign in " + name)
		}
		return d
	}
	user, admin := signedIn("Anna", false), signedIn("Admin", true)
	one := func(path string) map[string]any { return map[string]any{"vault": id, "path": path} }
	for d, secret := range map[*device]int{user: http.StatusNotFound, admin: http.StatusOK} { // administrators see all
		if code, body := d.post("/api/overview", one("Films/a.mkv")); code != http.StatusOK || !strings.Contains(string(body), `"none":true`) {
			t.Errorf("a shared film: %d %s", code, body)
		}
		if code, _ := d.post("/api/overview/picture", one("Secret/b.mkv")); secret == http.StatusForbidden && code != secret {
			t.Errorf("the large picture of a film not shared: %d", code)
		}
		if code, _ := d.post("/api/overview", one("Secret/b.mkv")); code != secret {
			t.Errorf("a film not shared: %d", code)
		}
		if code, _ := d.post("/api/thumbs/clear", map[string]any{"vault": id, "sheets": true}); code == http.StatusOK {
			t.Error("deleted all overviews")
		}
	}
	set := map[string]any{"settings": map[string]any{"cols": 2, "rows": 2}}
	many := map[string]any{"vault": id, "paths": []string{"Films/a.mkv"}, "settings": map[string]any{"cols": 2, "rows": 2}}
	for route, body := range map[string]any{"/api/overview/settings": set, "/api/overview/preview": one("Films/a.mkv"), "/api/overview/save": one("Films/a.mkv"), "/api/overview/start": many} {
		if code, _ := user.post(route, body); code != http.StatusForbidden {
			t.Errorf("%s as user: %d", route, code)
		}
	}
	if code, body := admin.post("/api/overview/settings", set); code != http.StatusOK || !strings.Contains(string(body), `"cols":2`) {
		t.Errorf("settings as admin: %d %s", code, body)
	}
	if code, body := admin.get("/api/overview/settings"); code != http.StatusOK || !strings.Contains(string(body), `"cols":2`) {
		t.Errorf("settings read as admin: %d %s", code, body)
	}
}

// A download with the tick gets its overview from the file that is there
// already, and "Delete all overviews" takes it away again.
func TestOverviewOfADownload(t *testing.T) {
	exe := realFFmpeg(t)
	p, id := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	file := filepath.Join(t.TempDir(), "film.mkv")
	if err := os.WriteFile(file, []byte(overviewFilm(t, exe, "a.mkv", "-c:v", "mpeg4", "-b:v", "3M")), 0o600); err != nil {
		t.Fatal(err)
	}
	site := videoSite(t)
	fakeYtDlp(t, p, `echo 'CBN "dl/0-1.mkv" A film'; cp '`+file+`' dl/0-1.mkv
`)
	j := p.waitJob(p.mustPost("/api/files/fetch", map[string]any{"vault": id, "path": "", "overview": true, "url": site + "/watch"})["job"].(string))
	if j["state"] != "done" {
		t.Fatalf("job %v", j)
	}
	_, out := p.post("/api/overview", map[string]any{"vault": id, "path": "A film.mkv"})
	if out["none"] == true || len(overviewCells(t, out)) != 20 {
		t.Fatalf("no overview of %s", p.list(id, ""))
	}
	p.mustPost("/api/thumbs/clear", map[string]any{"sheets": true})
	if _, out := p.post("/api/overview", map[string]any{"vault": id, "path": "A film.mkv"}); out["none"] != true {
		t.Error("still there after deleting all")
	}
}

// countingCloud counts what is asked of it.
type countingCloud struct {
	fs.Fs
	asked, bytes atomic.Int64
}

type countedObject struct {
	fs.Object
	c *countingCloud
}

type countedReader struct {
	io.ReadCloser
	c *countingCloud
}

func (c *countingCloud) List(ctx context.Context, dir string) (fs.DirEntries, error) {
	entries, err := c.Fs.List(ctx, dir)
	for i, e := range entries {
		if o, ok := e.(fs.Object); ok {
			entries[i] = &countedObject{o, c}
		}
	}
	return entries, err
}

func (c *countingCloud) Features() *fs.Features {
	ft := *c.Fs.Features()
	ft.ListP = nil
	return &ft
}

func (o *countedObject) Open(ctx context.Context, options ...fs.OpenOption) (io.ReadCloser, error) {
	o.c.asked.Add(1)
	rc, err := o.Object.Open(ctx, options...)
	return countedReader{rc, o.c}, err
}

func (r countedReader) Read(b []byte) (int, error) {
	n, err := r.ReadCloser.Read(b)
	r.c.bytes.Add(int64(n))
	return n, err
}

// An overview may only get faster: waiting for the cloud is what it costs,
// so the requests are counted (measured on a film of 540 MB: 29 for 20
// pictures, 2 s at a server, 4 s on a line of 250 Mbit).
func TestOverviewReadsLittle(t *testing.T) {
	exe := realFFmpeg(t)
	p, _ := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	dir := t.TempDir()
	run := func(args ...string) {
		if out, err := exec.Command(exe, append([]string{"-hide_banner", "-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	one, long := filepath.Join(dir, "one.mkv"), filepath.Join(dir, "long.mkv")
	run("-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=25:duration=8,noise=alls=20:allf=t", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-b:v", "12M", "-maxrate", "12M", "-bufsize", "12M", "-g", "50", one)
	run("-stream_loop", "14", "-i", one, "-c", "copy", long)

	loc := vault.Location{Path: filepath.Join(dir, "V")}
	keys := vault.Keys{Password: "vault password", Salt: "vault salt"}
	if err := vault.Create(t.Context(), loc, vault.DefaultCrypt(), keys); err != nil {
		t.Fatal(err)
	}
	f, err := vault.Open(t.Context(), "counted", loc, vault.DefaultCrypt(), keys)
	if err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(long)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := operations.Rcat(t.Context(), f, "long.mkv", in, time.Now(), nil); err != nil { // closes in
		t.Fatal(err)
	}
	cloud := &countingCloud{Fs: f}
	d, err := drive.Open(t.Context(), cloud, tuning.Of(tuning.Films, nil).VFS(true, false, 1<<30))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	e, err := d.Stat("long.mkv")
	if err != nil {
		t.Fatal(err)
	}
	made, err := p.srv.vaultSheet(t.Context(), d, "counted", e, sheet.Defaults(), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	asked, mb := cloud.asked.Load(), cloud.bytes.Load()>>20
	t.Logf("%d pictures of a film of %d MB: %d requests, %d MB", len(made.Cells), e.Size>>20, asked, mb)
	if len(made.Cells) != 20 || asked > 40 || mb > 60 {
		t.Errorf("%d pictures, %d requests, %d MB of %d", len(made.Cells), asked, mb, e.Size>>20)
	}
}

// A film on a drive of this computer (0.60) has its overview too, for the
// owner and administrators, not for accounts that only watch.
func TestOverviewOnThisComputer(t *testing.T) {
	exe := realFFmpeg(t)
	p, _ := vaultPage(t)
	p.srv.ffmpeg = ffmpeg.Fixed(exe)
	dir := t.TempDir()
	putFile(t, dir, "film.mkv", overviewFilm(t, exe, "a.mkv"))
	film := map[string]any{"vault": testDisk, "path": onDisk(dir) + "/film.mkv", "make": true}
	code, out := p.post("/api/overview", film)
	if code != http.StatusOK || len(overviewCells(t, out)) != 20 {
		t.Fatalf("%d %v", code, out["error"])
	}
	for name, want := range map[string]int{"Anna": http.StatusNotFound, "Admin": http.StatusOK} {
		if _, err := p.app.AddAccount(name, "four short easy words", name == "Admin"); err != nil {
			t.Fatal(err)
		}
		d := newDevice(t, p, RemoteOptions{})
		if code, _ := d.post("/api/account/signin", map[string]string{"name": name, "password": "four short easy words"}); code != http.StatusOK {
			t.Fatal("sign in " + name)
		}
		if code, body := d.post("/api/overview", film); code != want {
			t.Errorf("%s: %d %.200s", name, code, body)
		}
	}
	if !isThere(dir, "film.mkv") || len(p.list(testDisk, onDisk(dir))) != len("film.mkv") {
		t.Error("something else lies beside the film")
	}
}

// TestOverviewMarks: the lists say which films have an overview (0.63), a
// folder and the hits of a search alike, and one can search for the others.
// The hits come out of the index: their dates must be the exact ones.
func TestOverviewMarks(t *testing.T) {
	p, dir := start(t), filepath.Join(t.TempDir(), "V")
	p.enter()
	p.mustPost("/api/setup", map[string]string{"password": master})
	id := p.mustPost("/api/vaults/create", map[string]any{
		"name": "Films", "location": vault.Location{Path: dir}, "crypt": vault.DefaultCrypt(),
		"keys": vault.Keys{Password: "vault password", Salt: "vault salt"}, "profile": "films",
	})["vault"].(map[string]any)["id"].(string)
	for i, name := range []string{"Films/one.mp4", "Films/two.mp4", "Films/Sub/three.mkv", "Films/note.txt"} {
		p.upload(id, name, strings.Repeat("content", i+1), "")
	}
	d, err := p.srv.app.Drive(id)
	if err != nil {
		t.Fatal(err)
	}
	// Dates as a computer gives them, to the nanosecond (an upload has seconds).
	at := time.Now().Add(-time.Hour).Truncate(time.Second).Add(123456789)
	if err := filepath.WalkDir(dir, func(file string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			return os.Chtimes(file, at, at)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	d.Refresh()
	marked := func(from string) (names string) {
		t.Helper()
		code, body := p.get(from)
		var res map[string]json.RawMessage
		if code != http.StatusOK || json.Unmarshal(body, &res) != nil {
			t.Fatalf("%s: %d %s", from, code, body)
		}
		var list []struct {
			Path     string
			Overview bool
		}
		for _, field := range []string{"entries", "hits"} {
			if res[field] != nil && json.Unmarshal(res[field], &list) != nil {
				t.Fatalf("%s: %s", from, body)
			}
		}
		for _, e := range list {
			if e.Overview {
				names += e.Path + " "
			}
		}
		return names
	}
	folder, hits := "/api/list?vault="+id+"&path=Films", "/api/search?vault="+id+"&path=&deep=1&q=type:video"
	if got := p.settled(id, "overview:no"); strings.Count(got, ".m") != 3 {
		t.Fatalf("none has one: %q", got)
	}
	if got := marked(folder) + marked(hits); got != "" {
		t.Fatalf("nothing is made yet: %q", got)
	}
	since := d.Changes()
	for _, name := range []string{"Films/one.mp4", "Films/Sub/three.mkv"} {
		e, err := d.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if e.Modified.Nanosecond()%1e6 == 0 {
			t.Fatalf("%s: %v has no nanoseconds, so this proves less", name, e.Modified)
		}
		if err := p.srv.keepSheet(id, e, sheet.Sheet{Image: []byte("picture"), Film: sheet.Film{Info: probe.Info{Duration: 3084}}}); err != nil {
			t.Fatal(err)
		}
	}
	d.Announce()
	if d.Changes() == since {
		t.Error("the open pages are not told")
	}
	if got := marked(folder); got != "Films/one.mp4 " {
		t.Errorf("the folder: %q", got)
	}
	// The length on the picture of a row (0.73) comes out of the overview.
	var films []map[string]any
	for _, name := range []string{"Films/one.mp4", "Films/two.mp4"} {
		e, err := d.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		films = append(films, map[string]any{"path": name, "size": e.Size, "modified": e.Modified})
	}
	for range 2 { // read, then remembered
		got := p.mustPost("/api/lengths", map[string]any{"vault": id, "films": films})["lengths"].(map[string]any)
		if len(got) != 1 || got["Films/one.mp4"] != 3084.0 {
			t.Errorf("lengths: %v", got)
		}
	}
	if got := marked(hits); strings.Count(got, "Films/") != 2 || strings.Contains(got, "two") {
		t.Errorf("the hits: %q", got)
	}
	for query, want := range map[string]string{
		"overview:no": "Films/two.mp4", "übersicht:nein": "Films/two.mp4", "overview:yes three": "Films/Sub/three.mkv", "overview:no type:audio": "",
	} {
		if got := p.settled(id, query); got != want {
			t.Errorf("%s: %q, want %q", query, got, want)
		}
	}
}
