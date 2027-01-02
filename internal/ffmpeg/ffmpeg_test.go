// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package ffmpeg

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ulikunitz/xz"

	"github.com/burnersen/CryptCentral/internal/probe"
)

// kitVersion is FFMPEG_VERSION of the kit's tools/versions.env.
const kitVersion = "9.1"

func TestRuntimeJSON(t *testing.T) {
	p := Runtime()
	if p.Version != kitVersion || p.License == "" {
		t.Fatalf("version %q license %q", p.Version, p.License)
	}
	hex64 := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for _, key := range []string{"windows", "linux-amd64", "linux-arm64"} {
		b, ok := p.Builds[key]
		if !ok {
			t.Errorf("no build for %s", key)
			continue
		}
		if b.Size <= 0 || !hex64.MatchString(b.SHA256) || b.Version == "" || b.Build == "" || b.Source == "" || len(b.URLs) < 2 {
			t.Errorf("%s: incomplete: %+v", key, b)
		}
		mirror := "https://github.com/burnersen/CryptCentral/releases/download/ffmpeg-" + p.Version + "/"
		if len(b.URLs) > 0 && !strings.HasPrefix(b.URLs[0], mirror) {
			t.Errorf("%s: the own mirror must come first: %s", key, b.URLs[0])
		}
		for _, u := range b.URLs {
			if path.Base(u) != b.File || strings.Contains(u, "latest") {
				t.Errorf("%s: %s is not the pinned file %s", key, u, b.File)
			}
		}
		if !strings.Contains(b.Version, p.Version) {
			t.Errorf("%s: build %s is not FFmpeg %s", key, b.Version, p.Version)
		}
	}
	if platformOf("windows", "arm64") != "windows" || platformOf("linux", "arm64") != "linux-arm64" {
		t.Error("platforms")
	}
}

func TestWanted(t *testing.T) {
	for name, want := range map[string]string{
		"ffmpeg-9.0.2-full_build/bin/ffmpeg.exe": "ffmpeg.exe",
		"ffmpeg-9.0.2-full_build/LICENSE":        "LICENSE.txt",
		"x/LICENSE.txt":                          "LICENSE.txt",
		"x/bin/ffprobe.exe":                      "",
		"x/doc/bin/ffmpeg.exe":                   "",
		"../../bin/ffmpeg.exe":                   "",
		"x/bin/../../etc/ffmpeg.exe":             "",
	} {
		got, ok := wanted(name, "ffmpeg.exe")
		if got != want || ok != (want != "") {
			t.Errorf("%s: %q %v", name, got, ok)
		}
	}
	// With ffprobe asked for (0.35): both programs, nothing else.
	for name, want := range map[string]string{
		"x/bin/ffprobe.exe":  "ffprobe.exe",
		"x/bin/ffmpeg.exe":   "ffmpeg.exe",
		"x/bin/ffplay.exe":   "",
		"x/doc/ffprobe.exe":  "",
		"../bin/ffprobe.exe": "",
	} {
		got, ok := wanted(name, "ffmpeg.exe", "ffprobe.exe")
		if got != want || ok != (want != "") {
			t.Errorf("with ffprobe, %s: %q %v", name, got, ok)
		}
	}
}

// archive makes a zip or tar.xz with an FFmpeg of content.
func archive(t *testing.T, kind, exe, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	files := map[string]string{"top/bin/" + exe: content, "top/bin/" + probeName(exe): "the probe", "top/bin/ffplay": "other",
		"top/LICENSE": "GPL", "top/doc/readme": "x"}
	if kind == "zip" {
		z := zip.NewWriter(&buf)
		for name, body := range files {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.WriteString(w, body)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	x, err := xz.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(x)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(tw, body)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := x.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testTool(t *testing.T, kind string, body []byte, served map[string][]byte) *Tool {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := served[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(body)
	file := "ffmpeg-test." + kind
	b := Build{File: file, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:]), Version: "9.0.2",
		URLs: []string{srv.URL + "/mirror/" + file, srv.URL + "/original/" + file}}
	return &Tool{dir: filepath.Join(t.TempDir(), "ffmpeg"), build: b, ok: true, exe: exeName()}
}

func TestInstallFromTheSecondAddress(t *testing.T) {
	for _, kind := range []string{"zip", "tar.xz"} {
		t.Run(kind, func(t *testing.T) {
			body := archive(t, kind, exeName(), "the program")
			tool := testTool(t, kind, body, map[string][]byte{"/original/ffmpeg-test." + kind: body})
			if _, ok := tool.Path(); ok {
				t.Fatal("installed before the install")
			}
			var last int64
			exe, err := tool.Install(context.Background(), func(done, total int64) { last = done })
			if err != nil {
				t.Fatal(err)
			}
			if b, err := os.ReadFile(exe); err != nil || string(b) != "the program" {
				t.Fatalf("%q %v", b, err)
			}
			if p, ok := tool.Path(); !ok || p != exe || last != int64(len(body)) {
				t.Fatalf("path %q %v, progress %d", p, ok, last)
			}
			entries, _ := os.ReadDir(filepath.Dir(exe))
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			want := []string{"LICENSE.txt", exeName(), probeName(exeName()), marker, probeMarker}
			slices.Sort(names)
			slices.Sort(want)
			if !slices.Equal(names, want) {
				t.Errorf("unpacked %v, want %v", names, want)
			}
			if p, ok := tool.ProbePath(); !ok || filepath.Dir(p) != filepath.Dir(exe) {
				t.Errorf("ffprobe %q %v", p, ok)
			}
			top, _ := os.ReadDir(tool.dir)
			if len(top) != 1 {
				t.Errorf("left in the folder: %v", top)
			}
			if info := tool.Info(); !info.Installed || info.Size != int64(len(body)) {
				t.Errorf("info %+v", info)
			}
		})
	}
}

// An update that moves the pin leaves the earlier version installed: the
// server then fetches the new one by itself (0.38.3).
func TestOlderInstalled(t *testing.T) {
	body := archive(t, "tar.xz", exeName(), "the program")
	tool := testTool(t, "tar.xz", body, map[string][]byte{"/mirror/ffmpeg-test.tar.xz": body})
	if tool.OlderInstalled() {
		t.Fatal("nothing installed, nothing older")
	}
	// As 0.38.0 left it: 9.0.2 installed whole, the pin is now 9.1.
	exe, err := tool.Install(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if tool.OlderInstalled() {
		t.Fatal("this version is installed")
	}
	old := filepath.Dir(exe)
	tool.build.Version = "9.1"
	if !tool.OlderInstalled() {
		t.Fatal("the earlier version was not seen")
	}
	// An unfinished folder of an earlier version does not count.
	if err := os.Remove(filepath.Join(old, marker)); err != nil {
		t.Fatal(err)
	}
	if tool.OlderInstalled() {
		t.Fatal("an earlier folder without its marker counted")
	}
	if err := writeMarker(filepath.Join(old, exeName()), filepath.Join(old, marker)); err != nil {
		t.Fatal(err)
	}
	if _, err := tool.Install(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if tool.OlderInstalled() {
		t.Error("still older after the install")
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the earlier version stayed: %v", err)
	}
	if Fixed(exe).OlderInstalled() {
		t.Error("a fixed FFmpeg never fetches")
	}
}

// An FFmpeg installed by 0.34 or earlier has no ffprobe: it still counts
// as there, and InstallProbe takes only ffprobe from a new download.
func TestInstallProbeAfterAnOldInstall(t *testing.T) {
	body := archive(t, "tar.xz", exeName(), "the program")
	tool := testTool(t, "tar.xz", body, map[string][]byte{"/mirror/ffmpeg-test.tar.xz": body})
	exe, err := tool.Install(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// As 0.34 left it: no ffprobe, no marker of it.
	home := filepath.Dir(exe)
	if err := os.Remove(filepath.Join(home, probeName(exeName()))); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(home, probeMarker)); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(exe)
	if _, ok := tool.Path(); !ok {
		t.Fatal("FFmpeg of an old install must still count")
	}
	if info := tool.Info(); !info.Installed || info.Probe {
		t.Fatalf("info %+v", info)
	}
	var loaded int64
	probe, err := tool.InstallProbe(context.Background(), func(done, total int64) { loaded = done })
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(probe); err != nil || string(b) != "the probe" || filepath.Dir(probe) != home || loaded != int64(len(body)) {
		t.Fatalf("ffprobe %q %q %v, loaded %d", probe, b, err, loaded)
	}
	if after, _ := os.Stat(exe); !os.SameFile(before, after) {
		t.Error("FFmpeg was replaced")
	}
	if info := tool.Info(); !info.Installed || !info.Probe {
		t.Errorf("info %+v", info)
	}
	if top, _ := os.ReadDir(tool.dir); len(top) != 1 {
		t.Errorf("left in the folder: %v", top)
	}
	if _, err := os.Stat(filepath.Join(home, "probe.new")); !os.IsNotExist(err) {
		t.Errorf("probe.new left: %v", err)
	}
	// A second call needs no download.
	if p, err := tool.InstallProbe(context.Background(), func(int64, int64) { t.Error("downloaded again") }); err != nil || p != probe {
		t.Errorf("%q %v", p, err)
	}
}

// Fixed (the tests' FFmpeg) finds its ffprobe beside it.
func TestFixedProbe(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, exeName())
	if p, ok := Fixed(exe).ProbePath(); ok {
		t.Fatalf("ffprobe without a file: %q", p)
	}
	if err := os.WriteFile(filepath.Join(dir, probeName(exe)), []byte("x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if p, ok := Fixed(exe).ProbePath(); !ok || p != filepath.Join(dir, probeName(exe)) {
		t.Errorf("%q %v", p, ok)
	}
}

func TestInstallRefusesAnotherFile(t *testing.T) {
	body := archive(t, "zip", exeName(), "the program")
	bad := archive(t, "zip", exeName(), "the program, changed")
	tool := testTool(t, "zip", body, map[string][]byte{"/mirror/ffmpeg-test.zip": bad, "/original/ffmpeg-test.zip": append(append([]byte{}, body...), 'x')})
	_, err := tool.Install(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("got %v", err)
	}
	if left, _ := os.ReadDir(tool.dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if _, ok := tool.Path(); ok {
		t.Error("counts as installed")
	}
}

func TestInstallWithoutBuild(t *testing.T) {
	tool := &Tool{dir: t.TempDir()}
	if _, err := tool.Install(context.Background(), nil); !errors.Is(err, ErrNoBuild) {
		t.Fatal(err)
	}
}

func TestMP4Name(t *testing.T) {
	for in, want := range map[string]string{"Film.mkv": "Film.mp4", "a.b.AVI": "a.b.mp4", "noext": "noext.mp4"} {
		if got := NameAs(in, FormatMP4); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestRemuxArgs(t *testing.T) {
	info := probe.Info{Known: true, Streams: []probe.Stream{
		{Type: "video", Codec: "hevc"},
		{Type: "audio", Codec: "ac3", Channels: 6},
		{Type: "audio", Codec: "aac", Channels: 2},
		{Type: "audio", Codec: "dts", Channels: 2},
		{Type: "subtitle", Codec: "hdmv_pgs_subtitle"},
		{Type: "subtitle", Codec: "subrip"},
	}}
	enc2 := func(n string) string {
		return "-filter:a:" + n + " aresample=async=1:first_pts=0 -c:a:" + n + " aac -ac:a:" + n + " 2 -b:a:" + n + " 192k"
	}
	enc6 := func(n string) string {
		return "-filter:a:" + n + " aresample=async=1:first_pts=0 -c:a:" + n + " aac -ac:a:" + n + " 6 -b:a:" + n + " 384k"
	}
	// Both: every stereo track first (the 5.1 film's stereo is the default),
	// then 5.1.
	got := strings.Join(remuxArgs(info, "IN", "OUT", SoundBoth), " ")
	want := "-hide_banner -nostats -progress pipe:1 -y -i IN -map 0:v:0" +
		" -map 0:a:0 " + enc2("0") + " -metadata:s:a:0 title=Stereo -disposition:a:0 default" +
		" -map 0:a:1 -c:a:1 copy -disposition:a:1 0" +
		" -map 0:a:2 " + enc2("2") + " -disposition:a:2 0" +
		" -map 0:a:0 " + enc6("3") + " -disposition:a:3 0" +
		" -map 0:s:1 -c:s:0 mov_text -disposition:s:0 0 -c:v copy -tag:v hvc1 -max_muxing_queue_size 4096 -movflags +faststart -f mp4 OUT"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	got = strings.Join(remuxArgs(info, "IN", "OUT", SoundSurround), " ")
	if !strings.Contains(got, "-map 0:a:1 -c:a:0 copy -disposition:a:0 default") || !strings.Contains(got, "-map 0:a:0 "+enc6("2")) || strings.Contains(got, "Stereo") {
		t.Errorf("surround: %s", got)
	}
	got = strings.Join(remuxArgs(info, "IN", "OUT", SoundStereo), " ")
	if !strings.Contains(got, "-map 0:a:0 "+enc2("0")+" -disposition:a:0 default -map 0:a:1 -c:a:1 copy") || strings.Contains(got, " 6 ") {
		t.Errorf("stereo: %s", got)
	}

	// An MP4 converted before (5.1 and stereo in each language, both
	// marked default): only copied, stereo first, one default, nothing new.
	again := probe.Info{Known: true, Streams: []probe.Stream{
		{Type: "video", Codec: "hevc", Tag: "hvc1"},
		{Type: "audio", Codec: "aac", Channels: 6, Lang: "ger", Default: true},
		{Type: "audio", Codec: "aac", Channels: 2, Lang: "ger", Default: true},
		{Type: "audio", Codec: "aac", Channels: 6, Lang: "eng"},
		{Type: "audio", Codec: "aac", Channels: 2, Lang: "eng"},
	}}
	got = strings.Join(remuxArgs(again, "IN", "OUT", SoundBoth), " ")
	if !strings.Contains(got, "-map 0:a:1 -c:a:0 copy -metadata:s:a:0 language=ger -disposition:a:0 default"+
		" -map 0:a:3 -c:a:1 copy -metadata:s:a:1 language=eng -disposition:a:1 0"+
		" -map 0:a:0 -c:a:2 copy -metadata:s:a:2 language=ger -disposition:a:2 0"+
		" -map 0:a:2 -c:a:3 copy -metadata:s:a:3 language=eng -disposition:a:3 0") || strings.Contains(got, "-c:a:4") {
		t.Errorf("again: %s", got)
	}
	got = strings.Join(remuxArgs(probe.Info{Container: "avi"}, "IN", "OUT", ""), " ")
	want = "-hide_banner -nostats -progress pipe:1 -y -i IN -map 0:v:0 -map 0:a? -c:v copy -c:a aac -b:a 192k -max_muxing_queue_size 4096 -movflags +faststart -f mp4 OUT"
	if got != want {
		t.Errorf("unknown: got\n%s", got)
	}
}

func TestProgress(t *testing.T) {
	var seen []float64
	out := &tail{max: 100}
	p := &progressWriter{fn: func(f float64) { seen = append(seen, f) }, err: out}
	_, _ = out.Write([]byte("Input #0, matroska\n  Duration: 00:01:40.00, start: 0.000000\n"))
	_, _ = p.Write([]byte("frame=1\nout_time_us=25000000\nprog"))
	_, _ = p.Write([]byte("ress=continue\nout_time_us=N/A\nout_time_us=500000000\nprogress=end\n"))
	if !slices.Equal(seen, []float64{0.25, 1, 1}) {
		t.Errorf("progress %v", seen)
	}
	for range 50 {
		_, _ = out.Write([]byte("0123456789"))
	}
	if len(out.String()) > 100 || out.duration() != 100 {
		t.Errorf("tail %d, duration %v", len(out.String()), out.duration())
	}
}

type nopCloser struct{ io.ReadSeeker }

func (nopCloser) Close() error { return nil }

func TestServe(t *testing.T) {
	film := []byte("0123456789abcdef")
	addr, stop, err := serve(func() (io.ReadSeekCloser, error) { return nopCloser{bytes.NewReader(film)}, nil }, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(addr, "http://127.0.0.1:") {
		t.Fatal(addr)
	}
	req, _ := http.NewRequest(http.MethodGet, addr, nil)
	req.Header.Set("Range", "bytes=10-")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(b) != "abcdef" {
		t.Fatalf("%d %q", resp.StatusCode, b)
	}
	other := addr[:strings.LastIndex(addr, "/")-4] + "/x/film"
	if resp, err := http.Get(other); err != nil || resp.StatusCode != http.StatusNotFound {
		t.Errorf("another path: %v %v", resp, err)
	}
	stop()
	if _, err := http.Get(addr); err == nil {
		t.Error("still served after stop")
	}
}

// stop returns once a request that was still being answered when FFmpeg
// went has closed its handle of the film, not before.
func TestServeStopWaitsForTheHandles(t *testing.T) {
	var closed atomic.Bool
	reading := make(chan struct{})
	slow := &slowFilm{reading: reading, closed: &closed}
	addr, stop, err := serve(func() (io.ReadSeekCloser, error) { return slow, nil }, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(addr)
	if err != nil {
		t.Fatal(err)
	}
	<-reading
	io.ReadFull(resp.Body, make([]byte, 4))
	resp.Body.Close() // FFmpeg ended in the middle
	began := time.Now()
	stop()
	if !closed.Load() {
		t.Fatal("stop returned before the handle was closed")
	}
	if took := time.Since(began); took >= stopGrace {
		t.Fatalf("stop waited %v", took)
	}
}

// slowFilm is a film that takes a while to read, and says when it is
// read and closed.
type slowFilm struct {
	reading chan struct{}
	closed  *atomic.Bool
	once    sync.Once
}

func (f *slowFilm) Read(p []byte) (int, error) {
	f.once.Do(func() { close(f.reading) })
	time.Sleep(20 * time.Millisecond)
	for i := range p {
		p[i] = 'f'
	}
	return len(p), nil
}
func (f *slowFilm) Seek(offset int64, whence int) (int64, error) {
	if whence == io.SeekEnd {
		return 1 << 20, nil
	}
	return 0, nil
}
func (f *slowFilm) Close() error { f.closed.Store(true); return nil }

// TestLiveRemux runs the real FFmpeg (kit 06, T5): set
// CRYPTCENTRAL_TEST_FFMPEG to its program file, or to "original": then
// the test installs the build of this computer from its original address
// ("mirror": first from the own mirror)
// with the program's own code first. The mirror workflow does that with
// every build before it goes into the mirror. FFmpeg makes its own test
// films: H.264 with AC-3 sound and SRT subtitles in an MKV, and H.265 with
// AAC.
func TestLiveRemux(t *testing.T) {
	exe := liveFFmpeg(t)
	dir := t.TempDir()
	srt := filepath.Join(dir, "subs.srt")
	if err := os.WriteFile(srt, []byte("1\n00:00:00,500 --> 00:00:02,000\nHello\n\n2\n00:00:04,500 --> 00:00:05,000\nLater\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	film := func(name string, args ...string) string {
		out := filepath.Join(dir, name)
		args = append([]string{"-hide_banner", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25:duration=4",
			"-f", "lavfi", "-i", "sine=frequency=440:duration=4"}, args...)
		var stderr bytes.Buffer
		if err := runChild(context.Background(), childOptions{Stderr: &stderr}, exe, append(args, out)...); err != nil {
			t.Fatalf("making %s: %v: %s", name, err, stderr.String())
		}
		return out
	}
	tool := &Tool{fixed: exe}
	cases := []struct {
		film  string
		video string
		audio string
		subs  int
		tag   string
	}{
		{film("h264-ac3.mkv", "-i", srt, "-map", "0:v", "-map", "1:a", "-map", "2:s", "-c:v", "libx264", "-c:a", "ac3", "-ac", "6", "-c:s", "srt"), "h264", "aac", 1, ""},
		{film("hevc-aac.mkv", "-c:v", "libx265", "-c:a", "aac"), "hevc", "aac", 0, "hvc1"},
	}
	for _, c := range cases {
		info := probeFile(t, c.film)
		dst := filepath.Join(dir, NameAs(filepath.Base(c.film), FormatMP4))
		var last float64
		open := func() (io.ReadSeekCloser, error) { return os.Open(c.film) }
		if err := tool.Remux(context.Background(), open, time.Now(), info, FormatMP4, SoundBoth, dst, func(f float64) { last = f }); err != nil {
			t.Fatalf("%s: %v", c.film, err)
		}
		got := probeFile(t, dst)
		var video, audio string
		subs := 0
		for _, s := range got.Streams {
			switch s.Type {
			case "video":
				video = s.Codec
			case "audio":
				audio = s.Codec
			case "subtitle":
				subs++
			}
		}
		if got.Container != "mp4" || video != c.video || audio != c.audio || subs != c.subs || last != 1 {
			t.Errorf("%s: %+v, progress %v", c.film, got, last)
		}
		if c.tag != "" {
			b, _ := os.ReadFile(dst)
			if !bytes.Contains(b, []byte(c.tag)) {
				t.Errorf("%s: no %s", dst, c.tag)
			}
		}
	}
}

func probeFile(t *testing.T, name string) probe.Info {
	t.Helper()
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fi, _ := f.Stat()
	info, err := probe.File(f, fi.Size(), name)
	if err != nil || !info.Known {
		t.Fatalf("%s: %v %+v", name, err, info)
	}
	return info
}

func TestCutArgs(t *testing.T) {
	hevc := probe.Info{Known: true, Container: "matroska", Streams: []probe.Stream{{Type: "video", Codec: "hevc"}}}
	part := Part{Start: 1.5, End: 61}
	got := strings.Join(cutArgs(hevc, "SRC", part, "DST", "mkv"), " ")
	if !strings.Contains(got, "-ss 1.500 -to 61.000 -i SRC -map 0 -c copy -avoid_negative_ts make_zero") || !strings.HasSuffix(got, "-f matroska DST") || strings.Contains(got, "hvc1") {
		t.Errorf("mkv: %s", got)
	}
	got = strings.Join(cutArgs(hevc, "SRC", part, "DST", "mp4"), " ")
	if !strings.Contains(got, "-map 0:v:0 -map 0:a? -c copy -tag:v hvc1 -movflags +faststart") || !strings.HasSuffix(got, "-f mp4 DST") {
		t.Errorf("mp4: %s", got)
	}
	if strings.Index(got, "-ss") > strings.Index(got, "-i SRC") {
		t.Errorf("-ss must come before -i: %s", got)
	}
	if got := concatList([]string{"/w/a'b.mkv", "/w/c.mkv"}, []float64{7.0591}); got != "file '/w/a'\\''b.mkv'\nduration 7.059\nfile '/w/c.mkv'\n" {
		t.Errorf("list: %q", got)
	}
}

func TestCutNames(t *testing.T) {
	for name, want := range map[string]string{"Film.mkv": "mkv", "a.MP4": "mp4", "b.m4v": "mp4", "c.mov": "mov", "d.webm": "webm", "e.avi": "mkv", "f": "mkv"} {
		if got := CutFormat(name); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
	if got := CutNames("My.Film.avi", "mkv", 1); len(got) != 1 || got[0] != "My.Film-cut.mkv" {
		t.Errorf("one: %v", got)
	}
	if got := CutNames("Film.mp4", "mp4", 2); strings.Join(got, " ") != "Film-cut1.mp4 Film-cut2.mp4" {
		t.Errorf("two: %v", got)
	}
}

// TestLiveCut cuts with the real FFmpeg (see TestLiveRemux): two parts of
// a film of 12 seconds, joined and apart, as MKV and as MP4.
func TestLiveCut(t *testing.T) {
	exe := liveFFmpeg(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "film.mkv")
	var stderr bytes.Buffer
	err := runChild(context.Background(), childOptions{Stderr: &stderr}, exe, "-hide_banner", "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25:duration=12", "-f", "lavfi", "-i", "sine=frequency=440:duration=12",
		"-c:v", "libx264", "-g", "25", "-c:a", "aac", src)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr.String())
	}
	tool := &Tool{fixed: exe}
	info := probeFile(t, src)
	open := func() (io.ReadSeekCloser, error) { return os.Open(src) }
	parts := []Part{{Start: 1, End: 4}, {Start: 7, End: 9}}
	for _, c := range []struct {
		format string
		join   bool
		files  int
		length float64
	}{{"mkv", true, 1, 5}, {"mp4", true, 1, 5}, {"mp4", false, 2, 3}} {
		work := t.TempDir()
		seen := map[string]bool{}
		cut, err := tool.Cut(context.Background(), open, time.Now(), info, parts, c.join, c.format, work, func(s string, _ float64) { seen[s] = true })
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		if len(cut.Pieces) != c.files || cut.Format != c.format || !seen["cut"] || seen["join"] != (c.join) {
			t.Fatalf("%+v: files %v, steps %v", c, cut, seen)
		}
		got := probeFile(t, cut.Pieces[0].File)
		// Every part starts at the key frame before its start: up to a second early here.
		if got.Duration < c.length-0.5 || got.Duration > c.length+2.6 || len(got.Streams) != 2 {
			t.Errorf("%+v: %+v", c, got)
		}
	}
}

var live struct {
	once sync.Once
	exe  string
	err  error
}

// liveFFmpeg is the real FFmpeg of the live tests, installed once for all
// of them when CRYPTCENTRAL_TEST_FFMPEG is "original".
func liveFFmpeg(t *testing.T) string {
	t.Helper()
	exe := os.Getenv("CRYPTCENTRAL_TEST_FFMPEG")
	if exe == "" {
		t.Skip("CRYPTCENTRAL_TEST_FFMPEG not set")
	}
	if exe != "original" && exe != "mirror" {
		return exe
	}
	live.once.Do(func() {
		dir, err := os.MkdirTemp("", "cc-ffmpeg-")
		if err != nil {
			live.err = err
			return
		}
		tool := New(dir)
		if !tool.ok {
			live.err = errors.New("no build for " + Platform())
			return
		}
		if exe == "original" {
			tool.build.URLs = tool.build.URLs[len(tool.build.URLs)-1:]
		}
		live.exe, live.err = tool.Install(context.Background(), nil)
		t.Logf("installed %s from %s", live.exe, tool.build.URLs[0])
	})
	if live.err != nil {
		t.Fatal(live.err)
	}
	return live.exe
}

// TestLiveSoundAndSubtitle: the player's two asks (live.go) with the real
// FFmpeg: an MKV with AC-3 sound plays as a fragmented MP4 with AAC, from
// a point in the film on, and its SRT subtitles come out as WebVTT.
func TestLiveSoundAndSubtitle(t *testing.T) {
	exe := liveFFmpeg(t)
	dir := t.TempDir()
	srt := filepath.Join(dir, "subs.srt")
	if err := os.WriteFile(srt, []byte("1\n00:00:00,500 --> 00:00:02,000\nHello\n\n2\n00:00:04,500 --> 00:00:05,000\nLater\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	film := filepath.Join(dir, "film.mkv")
	cmd := exec.Command(exe, "-hide_banner", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25:duration=6",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=6", "-i", srt, "-map", "0:v", "-map", "1:a", "-map", "2:s",
		"-c:v", "libx264", "-g", "25", "-c:a", "ac3", "-ac", "6", "-c:s", "srt", film)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	tool := Fixed(exe)
	info := probeFile(t, film)
	open := func() (io.ReadSeekCloser, error) { return os.Open(film) }

	var mp4 bytes.Buffer
	if err := tool.Sound(context.Background(), open, time.Now(), info, 0, 2, &mp4); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "live.mp4")
	if err := os.WriteFile(out, mp4.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	got := probeFile(t, out)
	var audio string
	for _, s := range got.Streams {
		if s.Type == "audio" {
			audio = s.Codec
		}
	}
	if audio != "aac" || !bytes.Contains(mp4.Bytes()[:4096], []byte("moov")) {
		t.Errorf("live: %+v", got)
	}

	var vtt bytes.Buffer
	if err := tool.Subtitle(context.Background(), open, time.Now(), 0, 0, 0, &vtt); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(vtt.Bytes(), []byte("WEBVTT")) || !bytes.Contains(vtt.Bytes(), []byte("Hello")) {
		t.Errorf("subtitle: %q", vtt.String())
	}
	// A key frame every second (-g 25): the live film from 3.5 s begins at 3 s.
	if at, err := tool.Keyframe(context.Background(), open, time.Now(), 3.5); err != nil || at != 3 {
		t.Errorf("Keyframe(3.5) = %v, %v; want 3", at, err)
	}
	// From second 3 on: only the later cue, in the time of the film.
	vtt.Reset()
	if err := tool.Subtitle(context.Background(), open, time.Now(), 0, 3, 0, &vtt); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(vtt.Bytes(), []byte("Hello")) || !bytes.Contains(vtt.Bytes(), []byte("00:04.500 --> 00:05.000\nLater")) {
		t.Errorf("subtitle from 3 s: %q", vtt.String())
	}
	// Only the first 2 s: the later cue is not read.
	vtt.Reset()
	if err := tool.Subtitle(context.Background(), open, time.Now(), 0, 0, 2, &vtt); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(vtt.Bytes(), []byte("Hello")) || bytes.Contains(vtt.Bytes(), []byte("Later")) {
		t.Errorf("subtitle of 2 s: %q", vtt.String())
	}
}

func TestRemuxKeepsLanguages(t *testing.T) {
	info := probe.Info{Known: true, Streams: []probe.Stream{
		{Type: "video", Codec: "hevc"},
		{Type: "audio", Codec: "eac3", Channels: 6, Lang: "de"},
		{Type: "subtitle", Codec: "subrip", Lang: "de-DE"},
		{Type: "subtitle", Codec: "subrip", Lang: "und"},
	}}
	got := strings.Join(remuxArgs(info, "in", "out", SoundBoth), " ")
	for _, want := range []string{"-metadata:s:a:0 language=ger", "-metadata:s:a:1 language=ger", "-metadata:s:s:0 language=ger"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "s:s:1") {
		t.Errorf("an unknown language must stay unset: %s", got)
	}
}

func TestParseFrameCRC(t *testing.T) {
	out := "#software: Lavf\n#tb 0: 1/12800\n#media_type 0: video\n0,     254976,     256000,      512,     3466, 0xfaedc7c8\n"
	if at, err := parseFrameCRC(out); err != nil || at != 20 {
		t.Fatalf("got %v, %v", at, err)
	}
	if _, err := parseFrameCRC("#tb 0: 1/1000\n"); err == nil {
		t.Fatal("no frame must be an error")
	}
}

// TestLiveFrame: the preview picture of a film (0.30) with the real
// FFmpeg: a JPEG no larger than asked, also from the middle of the film;
// a second after its end gives none.
func TestLiveFrame(t *testing.T) {
	exe := liveFFmpeg(t)
	dir := t.TempDir()
	film := filepath.Join(dir, "film.mp4")
	cmd := exec.Command(exe, "-hide_banner", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=25:duration=4",
		"-c:v", "libx264", "-g", "25", film)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	tool := Fixed(exe)
	open := func() (io.ReadSeekCloser, error) { return os.Open(film) }
	jpg, err := tool.Frame(context.Background(), open, time.Now(), 2, 320, false)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(jpg))
	if err != nil || cfg.Width != 320 || cfg.Height != 180 {
		t.Fatalf("frame %v: %+v", err, cfg)
	}
	// quick: the key frame before the second, and nothing read on to it.
	if jpg, err := tool.Frame(context.Background(), open, time.Now(), 2.5, 320, true); err != nil || len(jpg) < 100 {
		t.Fatalf("quick: %d bytes, %v", len(jpg), err)
	}
	if _, err := tool.Frame(context.Background(), open, time.Now(), 30, 320, false); err == nil {
		t.Fatal("a second after the end must give no frame")
	}
}
