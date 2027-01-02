// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package sheet

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"path"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/burnersen/CryptCentral/internal/probe"
)

func picture(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func film() Film {
	return Film{Path: "Films/Some Film.mkv", Size: 513_000_000, Modified: time.Date(2026, 12, 31, 15, 0, 0, 0, time.Local), Info: probe.Info{
		Known: true, Container: "matroska", Duration: 888, Size: 513_000_000,
		Streams: []probe.Stream{
			{Type: "video", Codec: "hevc", Width: 1920, Height: 1080, FPS: 23.976, HDR: "HDR10", BitDepth: 10},
			{Type: "audio", Codec: "eac3", Channels: 6, Lang: "ger"},
			{Type: "audio", Codec: "aac", Channels: 2, Lang: "eng"},
			{Type: "subtitle", Codec: "subrip", Lang: "ger"},
		},
	}}
}

// Settings from outside stay in their limits.
func TestClean(t *testing.T) {
	got := Settings{Cols: 99, Rows: 99, Every: -3, Show: []string{"fps", "nonsense", "name", "fps"}, Save: "/etc", Lang: "xx"}.Clean()
	want := Settings{Cols: MaxCols, Rows: MaxCells / MaxCols, Show: []string{"name", "fps"}, Lang: "en"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if one := (Settings{}).Clean(); one.Cols != 1 || one.Rows != 1 || one.Show == nil {
		t.Errorf("empty: %+v", one)
	}
	if d := Defaults(); !reflect.DeepEqual(d, d.Clean()) {
		t.Error("the standard is not clean")
	}
}

func TestTimesOf(t *testing.T) {
	grid := Settings{Cols: 2, Rows: 2}
	if got := grid.TimesOf(100); !reflect.DeepEqual(got, []float64{20, 40, 60, 80}) {
		t.Error(got)
	}
	every := Settings{Cols: 4, Every: 30}
	if got := every.TimesOf(100); !reflect.DeepEqual(got, []float64{30, 60, 90}) {
		t.Error(got)
	}
	if got := every.TimesOf(20); !reflect.DeepEqual(got, []float64{10}) {
		t.Error("shorter than a step:", got)
	}
	long := Settings{Cols: 4, Every: 1}.TimesOf(7200)
	if len(long) > MaxCells || long[len(long)-1] < 7000 {
		t.Error("too many, or not to the end:", len(long), long[len(long)-1])
	}
	if grid.TimesOf(0) != nil {
		t.Error("a length nobody knows")
	}
}

// What stands above the pictures, only what was chosen, in both languages.
func TestLines(t *testing.T) {
	text := func(s Settings) string {
		var b strings.Builder
		for _, l := range s.Lines(film()) {
			b.WriteString(l.Head + ": " + strings.Join(l.Items, " | ") + "\n")
		}
		return b.String()
	}
	set := Defaults()
	set.Lang = "de"
	de := text(set)
	for _, w := range []string{"14:48", "513 MB", "MKV", "H.265", "1920", "23,976", "HDR10", "Ton", "Dolby Digital Plus", "5.1", "Deutsch", "Untertitel"} {
		if !strings.Contains(de, w) {
			t.Errorf("%q is missing in\n%s", w, de)
		}
	}
	set.Lang, set.Show = "en", []string{"codec", "folder"}
	en := text(set)
	if !strings.Contains(en, "H.265") || !strings.Contains(en, "Films") || strings.Contains(en, "MKV") || strings.Contains(en, "14:48") {
		t.Errorf("only codec and folder:\n%s", en)
	}
	// A film nobody could read has at least its name and size.
	bare := Defaults().Lines(Film{Path: "a.avi", Size: 1000})
	if len(bare) == 0 {
		t.Error("nothing at all")
	}
}

// The picture the user saves: the same grid, larger, never beyond the limit.
func TestLarge(t *testing.T) {
	for _, set := range []Settings{{Cols: 4, Rows: 2, Times: true, Show: Facts}, {Cols: 1, Rows: 8}, {Cols: 10, Rows: 1}} {
		shots := make([]Shot, 8)
		for i := range shots {
			shots[i] = Shot{At: float64(i), JPEG: picture(t, 640, 360, color.RGBA{30, 200, 30, 255})}
		}
		small, _, err := Draw(set, film(), shots)
		if err != nil {
			t.Fatal(err)
		}
		big, err := set.Large(small, QualityOf("high"))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := DrawJPEG(big, film(), shots, QualityOf("high"))
		if err != nil {
			t.Fatal(err)
		}
		c, err := jpeg.DecodeConfig(bytes.NewReader(raw))
		if err != nil || c.Width != int(big.Big*Width) || big.Big < 1.9 || big.Big > bigMax || c.Width*c.Height > bigPixels*11/10 {
			t.Errorf("%d columns: %d × %d, %v times as large, %v", set.Cols, c.Width, c.Height, big.Big, err)
		}
	}
	// What counts are the settings of now, whatever the kept one was drawn
	// with (1.0.5): a tall grid stays within the limit, each step is larger.
	upright := Sheet{W: Width, H: 100, Set: Defaults(), Film: film(), Cells: []Cell{{W: 90, H: 160}}}
	tall, last := Settings{Cols: 4, Rows: 30, Quality: QualityHigh}, 0.0
	if b, err := tall.Large(upright, QualityOf("high")); err != nil || b.Quality != "" || b.Big*b.Big*Width*maxHeight > bigPixels*1.01 {
		t.Errorf("a very tall one: %v times as large, %v", b.Big, err)
	}
	for _, q := range []string{"small", "", "high"} {
		b, err := Defaults().Large(upright, QualityOf(q))
		if err != nil || b.Big <= last {
			t.Errorf("%q: %v times as large, %v", q, b.Big, err)
		}
		last = b.Big
	}
}

// The kept one in a better quality (1.0.5): the same grid, larger; also the
// tallest one is a picture WebP can hold.
func TestQuality(t *testing.T) {
	var shots []Shot
	for i := range 30 {
		shots = append(shots, Shot{At: float64(i), JPEG: picture(t, 90, 160, color.RGBA{30, 200, 30, 255})})
	}
	for q, w := range map[string]int{"": Width, QualityBetter: Width * 3 / 2, QualityHigh: Width * 2} {
		out, _, err := Draw(Settings{Cols: 1, Rows: 30, Quality: q}.Clean(), film(), shots)
		if err != nil || out.W != w || out.H > maxWebP {
			t.Errorf("%q: %d × %d, %v", q, out.W, out.H, err)
		}
	}
	if (Settings{Quality: "other"}).Clean().Quality != "" {
		t.Error("a quality nobody knows")
	}
}

// Every picture lies where the cell says, so a tap finds the right moment.
func TestDraw(t *testing.T) {
	colours := []color.RGBA{{220, 30, 30, 255}, {30, 200, 30, 255}, {30, 30, 220, 255}, {200, 200, 30, 255}, {200, 30, 200, 255}}
	var shots []Shot
	for i, c := range colours {
		w, h := 640, 360
		if i == 3 {
			w, h = 200, 400 // another shape in the middle
		}
		shots = append(shots, Shot{At: float64(i * 100), JPEG: picture(t, w, h, c)})
	}
	for _, set := range []Settings{{Cols: 2, Rows: 3, Times: true, Show: Facts}, {Cols: 10, Rows: 1, Light: true, Times: true}, {Cols: 1, Rows: 5}} {
		out, raw, err := Draw(set, film(), shots)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != out.W || b.Dy() != out.H || len(out.Cells) != len(shots) {
			t.Fatalf("%v, said %d × %d, %d cells", b, out.W, out.H, len(out.Cells))
		}
		for i, c := range out.Cells {
			r, g, b, _ := img.At(c.X+c.W/2, c.Y+c.H/2).RGBA()
			far := func(have uint32, want uint8) bool { d := int(have>>8) - int(want); return d > 12 || d < -12 }
			if far(r, colours[i].R) || far(g, colours[i].G) || far(b, colours[i].B) || c.At != shots[i].At {
				t.Errorf("%d columns, cell %d: %d %d %d at %v", set.Cols, i, r>>8, g>>8, b>>8, c.At)
			}
			if !image.Rect(c.X, c.Y, c.X+c.W, c.Y+c.H).In(img.Bounds()) {
				t.Errorf("cell %d outside", i)
			}
		}
		out.Image = raw
		packed, err := out.Pack()
		if err != nil {
			t.Fatal(err)
		}
		back, err := Unpack(packed)
		if err != nil {
			t.Fatal(err)
		}
		if again, err := back.Pack(); err != nil || !bytes.Equal(again, packed) || !reflect.DeepEqual(back.Cells, out.Cells) {
			t.Errorf("not the same after unpacking: %v", err)
		}
	}
	if _, err := Unpack([]byte("nonsense")); err == nil {
		t.Error("nonsense was unpacked")
	}
	if _, _, err := Draw(Defaults(), film(), nil); err == nil {
		t.Error("drawn without pictures")
	}
}

func TestDark(t *testing.T) {
	if !Dark(picture(t, 320, 180, color.RGBA{6, 6, 6, 255})) || Dark(picture(t, 320, 180, color.RGBA{90, 90, 90, 255})) {
		t.Error("dark and bright are not told apart")
	}
}

func TestFileOf(t *testing.T) {
	for _, c := range []struct {
		save, lang, want string
	}{
		{SaveBeside, "en", "Films/Some Film (overview).webp"},
		{SaveFolder, "de", "Films/Übersichtsbilder/Some Film (Übersicht).webp"},
	} {
		if got := (Settings{Save: c.save, Lang: c.lang}).FileOf("Films/Some Film.mkv"); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
	if got := (Settings{Save: SaveBeside}).FileOf("top.mp4"); got != "top (overview).webp" {
		t.Error(got)
	}
}

// Only what stands in the header makes an overview old.
func TestStale(t *testing.T) {
	s := Sheet{Top: 40, Film: film(), Set: Settings{Show: []string{"name"}}}
	if s.Stale("Films/Some Film.mkv") || s.Stale("Old/Some Film.mkv") || !s.Stale("Films/Other.mkv") {
		t.Error("only the name counts here")
	}
	s.Set.Show = []string{"folder"}
	if s.Stale("Films/Other.mkv") || !s.Stale("Old/Some Film.mkv") {
		t.Error("only the folder counts here")
	}
}

func TestSameLook(t *testing.T) {
	a := Defaults()
	for name, c := range map[string]struct {
		change func(*Settings)
		same   bool
	}{
		"nothing":       {func(*Settings) {}, true},
		"where it lies": {func(s *Settings) { s.Save = SaveFolder }, true},
		"order of facts": {func(s *Settings) {
			s.Show = []string{"subtitles", "sound", "colour", "fps", "resolution", "codec", "container", "bitrate", "size", "length", "name"}
		}, true},
		"columns":  {func(s *Settings) { s.Cols = 3 }, false},
		"rows":     {func(s *Settings) { s.Rows = 6 }, false},
		"distance": {func(s *Settings) { s.Every = 60 }, false},
		"light":    {func(s *Settings) { s.Light = true }, false},
		"facts":    {func(s *Settings) { s.Show = nil }, false},
		"quality":  {func(s *Settings) { s.Quality = QualityHigh }, false},
		"language": {func(s *Settings) { s.Lang = "de" }, false},
	} {
		b := Defaults()
		c.change(&b)
		if a.SameLook(b) != c.same || b.SameLook(a) != c.same {
			t.Errorf("%s: not %v", name, c.same)
		}
	}
	a.Every, a.Rows = 60, 9
	b := a
	if b.Rows = 2; !a.SameLook(b) {
		t.Error("rows do not count with a distance")
	}
}

// A name as long as a vault allows still gets a file, and two films that
// differ only at the end do not share one.
func TestFileOfLongName(t *testing.T) {
	set := Settings{Save: SaveFolder, Lang: "de"}
	stem := strings.Repeat("Ä film ", 17)
	a, second := set.JPEGOf("Films/"+stem+"one.mkv", maxName)
	b, _ := set.JPEGOf("Films/"+stem+"two.mkv", maxName)
	for _, p := range []string{a, b, second} {
		if path.Dir(p) != "Films" {
			t.Errorf("not beside the film: %q", p)
		}
		n := path.Base(p)
		if len(n) > maxName || !utf8.ValidString(n) || !strings.HasSuffix(n, map[bool]string{true: " (Übersicht).jpg", false: ".jpg"}[p == second]) {
			t.Errorf("%d %q", len(n), n)
		}
	}
	if a == b {
		t.Errorf("both %q", a)
	}
	// As the film, if only it fits (1.0.4, the user's wish).
	if a, second := set.JPEGOf("Films/A.Film.mp4", maxName); a != "Films/A.Film.jpg" || second != "Films/A.Film (Übersicht).jpg" {
		t.Errorf("%q, %q", a, second)
	}
	if a, _ := set.JPEGOf(stem+"one.mkv", 230); a != stem+"one.jpg" {
		t.Errorf("on a disk: %q", a)
	}
}
