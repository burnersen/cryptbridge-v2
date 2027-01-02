// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ytdlp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// What a download needs to go on after a pause or a restart, to load only
// the sound, and to bring its subtitles.

// A file goes on after its run was ended, when it still is the same one.
func TestDirectGoesOnLater(t *testing.T) {
	AllowLocal.Store(true)
	defer func() { AllowLocal.Store(false) }()
	film := strings.Repeat("0123456789", 100000)
	tag, sent := `"a"`, int64(0)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", tag)
		w.Header().Set("Content-Type", "video/mp4")
		slow := &slowWriter{ResponseWriter: w, n: &sent}
		http.ServeContent(slow, r, "Film.mp4", time.Time{}, strings.NewReader(film))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/Film.mp4")
	dir := filepath.Join(t.TempDir(), "direct")
	part := func() (got int64) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		file, err := Direct(ctx, u, "", "", dir, func(r Report) {
			if r.Total != int64(len(film)) {
				t.Errorf("total %d", r.Total)
			}
			if r.Share > 0.3 {
				cancel()
			}
		})
		if err == nil || file != "" {
			t.Fatalf("ended: %q %v", file, err)
		}
		fi, err := os.Stat(filepath.Join(dir, "Film.mp4"))
		if err != nil {
			t.Fatal(err)
		}
		return fi.Size()
	}
	got := part()
	atomic.StoreInt64(&sent, 0)
	file, err := Direct(context.Background(), u, "", "", dir, func(Report) {})
	if err != nil || content(t, file) != film {
		t.Fatalf("goes on: %q %v", file, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("left: %v", left)
	}
	// The first answer is asked only for its headers, some of it is on its way.
	if n := atomic.LoadInt64(&sent); n > int64(len(film))-got+400000 {
		t.Errorf("%d bytes sent for the last %d", n, int64(len(film))-got)
	}
	os.RemoveAll(dir)
	part()
	tag, film = `"b"`, strings.Repeat("abcdefghij", 100000)
	if file, err := Direct(context.Background(), u, "", "", dir, func(Report) {}); err != nil || content(t, file) != film {
		t.Fatalf("another file: %q %v", file, err)
	}
}

// slowWriter counts what it sends, a little at a time.
type slowWriter struct {
	http.ResponseWriter
	n *int64
}

func (w *slowWriter) Write(b []byte) (int, error) {
	time.Sleep(3 * time.Millisecond)
	n, err := w.ResponseWriter.Write(b)
	atomic.AddInt64(w.n, int64(n))
	w.ResponseWriter.(http.Flusher).Flush()
	return n, err
}

// The next login is tried when the site still asks for one, and what helped
// is kept for the run after a pause.
func TestOtherLogin(t *testing.T) {
	dir := t.TempDir()
	exe := script(t, "yt-dlp", `echo "$*" >> calls.txt
case "$*" in
*"--write-subs"*firefox:/f*) echo sub > dl/0-1.de.srt; echo "ERROR: no English" >&2; exit 1 ;;
*"--cookies-from-browser firefox:/f"*) echo 'CBN "dl/0-1.mp4" Ein Film'; [ -f go ] || { echo x > dl/0-1.mp4.part; sleep 30; }; echo film > dl/0-1.mp4 ;;
*) echo "ERROR: [x] 1: Private video. Sign in" >&2; exit 1 ;;
esac
`)
	p := Page{URL: "https://example.org/x", Exe: exe, Login: Login{Cookies: "/a.txt"}, More: []Login{{Browser: "firefox:/f", Cookies: "/s.txt"}}, Subs: "de"}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := Portal(ctx, p, dir, func(Report) {}); err == nil {
		t.Fatal("it should have been ended")
	}
	if _, err := os.Stat(filepath.Join(dir, "dl", "0-1.mp4.part")); err != nil {
		t.Error("what was loaded is gone after a pause")
	}
	os.WriteFile(filepath.Join(dir, "go"), nil, 0o600)
	file, err := Portal(context.Background(), p, dir, func(Report) {})
	if err != nil || filepath.Base(file) != "Ein Film.mp4" {
		t.Fatalf("%q %v", file, err)
	}
	if subs := SubsOf(file); len(subs) != 1 || filepath.Base(subs[0]) != "Ein Film.de.srt" {
		t.Errorf("subtitles: %v", subs)
	}
	calls := strings.Split(strings.TrimSpace(content(t, filepath.Join(dir, "calls.txt"))), "\n")
	if len(calls) != 4 || !strings.Contains(calls[0], "--cookies /a.txt") || !strings.Contains(calls[2], "--cookies /s.txt") {
		t.Errorf("calls: %q", calls)
	}
	p.More = nil
	if _, err := Portal(context.Background(), p, t.TempDir(), func(Report) {}); !NeedsLogin(err) {
		t.Errorf("no login left: %v", err)
	}
}

func TestSoundAndSubtitleArgs(t *testing.T) {
	args := func(p Page) string { return strings.Join(p.loadArgs("dl"), " ") }
	subs := func(p Page) string { return strings.Join(p.subArgs(), " ") }
	a := args(Page{Quality: Sound, FFmpeg: "/f/ffmpeg"})
	if !strings.Contains(a, "-f ba[ext=m4a]/") || !strings.Contains(a, "-x --audio-format m4a") || strings.Contains(a, "--merge-output-format") || strings.Contains(a, "subs") {
		t.Errorf("sound: %s", a)
	}
	out := t.TempDir()
	for _, n := range []string{"0-1.mp4.part", "0-1.mp4.part-Frag3", "0-1.mp4.part-Frag4.part", "0-1.mp4.ytdl"} {
		os.WriteFile(filepath.Join(out, n), nil, 0o600)
	}
	if left := func() []os.DirEntry { l, _ := os.ReadDir(out); return l }; !dropFragments(out) || len(left()) != 2 {
		t.Errorf("fragments: %v", left())
	}
	if a = args(Page{Quality: SoundMP3}); !strings.Contains(a, "--audio-format mp3") {
		t.Errorf("mp3: %s", a)
	}
	if a = subs(Page{Subs: "de,en", AutoSubs: true, FFmpeg: "/f/ffmpeg"}); !strings.Contains(a, "--sub-langs de,de[-_]") || !strings.Contains(a, "eng --sub-format") || !strings.Contains(a, "--write-auto-subs --convert-subs srt") {
		t.Errorf("subtitles: %s", a)
	}
	if a = subs(Page{Subs: SubsAll, AutoSubs: true}); !strings.Contains(a, "--sub-langs all,-live_chat") || strings.Contains(a, "auto-subs") {
		t.Errorf("all: %s", a)
	}
	for s, ok := range map[string]bool{"": true, "de": true, "de,en": true, "all": true, "fr;x": false, "de,": false, ".*": false} {
		if ValidSubs(s) != ok {
			t.Errorf("ValidSubs(%q) is %v", s, !ok)
		}
	}
}

func TestCalled(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "0-1.mp4")
	os.WriteFile(file, nil, 0o600)
	os.WriteFile(filepath.Join(dir, "0-1.de.srt"), nil, 0o600)
	long := strings.Repeat("ä", 100)
	to, err := called(file, map[string]string{"0-1": long + "."})
	if err != nil || filepath.Base(to) != strings.Repeat("ä", 65)+".mp4" || len(SubsOf(to)) != 1 {
		t.Errorf("%q %v", to, err)
	}
}

// With the real yt-dlp (CRYPTCENTRAL_TEST_YTDLP) and FFmpeg: a film whose
// picture and sound come in many parts is ended in the middle and goes on,
// without loading again what is there, and is whole. The sound alone, and
// the subtitles.
func TestGoOnWithRealYtDlp(t *testing.T) {
	exe := os.Getenv("CRYPTCENTRAL_TEST_YTDLP")
	ff, err := exec.LookPath("ffmpeg")
	if exe == "" || err != nil {
		t.Skip("needs CRYPTCENTRAL_TEST_YTDLP and FFmpeg")
	}
	t.Setenv("no_proxy", "127.0.0.1")
	site := t.TempDir()
	cmd := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=1280x720:r=25", "-f", "lavfi", "-i", "sine", "-t", "60",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-c:a", "aac",
		"-map", "0", "-map", "1", "-f", "hls", "-hls_time", "1", "-hls_playlist_type", "vod", "-var_stream_map", "v:0,agroup:a a:0,agroup:a,language:de",
		"-master_pl_name", "all.m3u8", "-hls_segment_filename", "s%v_%03d.ts", "p%v.m3u8")
	cmd.Dir = site
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	master := content(t, filepath.Join(site, "all.m3u8"))
	master = strings.Replace(master, "#EXT-X-STREAM-INF:", "#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"s\",NAME=\"Deutsch\",LANGUAGE=\"de\",URI=\"sub.m3u8\"\n#EXT-X-STREAM-INF:SUBTITLES=\"s\",", 1)
	os.WriteFile(filepath.Join(site, "all.m3u8"), []byte(master), 0o600)
	os.WriteFile(filepath.Join(site, "sub.m3u8"), []byte("#EXTM3U\n#EXT-X-TARGETDURATION:60\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXTINF:60,\nsub.vtt\n#EXT-X-ENDLIST\n"), 0o600)
	os.WriteFile(filepath.Join(site, "sub.vtt"), []byte("WEBVTT\n\n00:01.000 --> 00:03.000\nGrüße\n"), 0o600)
	os.WriteFile(filepath.Join(site, "page.html"), []byte(`<title>Dr. Who 1.5: Teil "Eins"</title><video><source src="all.m3u8" type="application/x-mpegurl"><track kind="subtitles" srclang="de" src="sub.vtt"></video>`), 0o600)
	var mu sync.Mutex
	asked := map[string]int{}
	files := http.FileServer(http.Dir(site))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".ts") {
			time.Sleep(60 * time.Millisecond)
			mu.Lock()
			asked[r.URL.Path]++
			mu.Unlock()
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	plug, err := NewPlugin(filepath.Join(t.TempDir(), "plugin")).Ready()
	if err != nil {
		t.Fatal(err)
	}
	length := func(file string) string {
		out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name,nb_frames:format=duration", "-of", "csv=p=0", file).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	page := Page{URL: srv.URL + "/page.html", Exe: exe, FFmpeg: ff, Plugins: plug, Subs: "de"}
	for _, at := range []int{20, 90} { // in the picture, in the sound
		dir := t.TempDir()
		mu.Lock()
		clear(asked)
		mu.Unlock()
		ctx, cancel := context.WithCancel(context.Background())
		if _, err := Portal(ctx, page, dir, func(Report) {
			mu.Lock()
			defer mu.Unlock()
			if len(asked) > at {
				cancel()
			}
		}); err == nil {
			t.Fatal("not ended")
		}
		cancel()
		time.Sleep(200 * time.Millisecond) // a request may still be on its way
		mu.Lock()
		before := len(asked)
		mu.Unlock()
		var title string
		file, err := Portal(context.Background(), page, dir, func(r Report) { title = r.Title })
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock() // the site may still count
		again, all := 0, len(asked)
		for _, n := range asked {
			again += n - 1
		}
		mu.Unlock()
		got := length(file)
		if !strings.HasPrefix(filepath.Base(file), "Dr. Who 1.5： Teil ＂Eins＂") || !strings.HasSuffix(file, ".mp4") || !strings.Contains(got, "h264,1500") || !strings.Contains(got, "\n60.") || again > 8 || before <= at {
			t.Errorf("at %v: %q %q %s, %d parts before, %d again", at, title, file, got, before, again)
		}
		if subs := SubsOf(file); len(subs) != 1 || !strings.HasSuffix(subs[0], ".de.srt") || !strings.Contains(content(t, subs[0]), "Grüße") {
			t.Errorf("subtitles: %q", subs)
		}
		t.Logf("at %v: %d parts before, %d again of %d", at, before, again, all)
	}
	for q, want := range map[string]string{Sound: "aac", SoundMP3: "mp3"} {
		page.Quality, page.Subs = q, ""
		file, err := Portal(context.Background(), page, t.TempDir(), func(Report) {})
		if err != nil {
			t.Fatal(err)
		}
		if got := length(file); !strings.HasPrefix(got, want) || strings.Contains(got, "h264") {
			t.Errorf("%s: %s %s", q, file, got)
		}
		t.Log(filepath.Base(file))
	}
}
