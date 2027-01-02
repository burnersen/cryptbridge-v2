// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package sheet

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"path"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/webp"

	xdraw "golang.org/x/image/draw"
)

const (
	// Width of an overview in pixels: a rough look at a film, not a poster
	// (the user's wish: it must not take much space). Wide enough for the
	// tiles to be sharp on a phone, where two stand side by side.
	Width     = 1280
	maxHeight = 12000
	maxWebP   = 16000 // a WebP ends at 16383
	gap       = 12
	cellMax   = 640 // a grid of one column
)

// What the user saves himself has to look sharp (1.0.4, his wish: "I want to
// be able to say: yes, that is sharp"), so it is drawn anew, larger, from
// pictures taken out of the film for it. What is kept stays small.
const (
	bigMax    = 3        // at most so many times as large
	bigPixels = 40 << 20 // and no larger than this, for the memory of a server
)

// Quality is how good the picture is that the user saves himself, and so how
// large its file (1.0.5, his wish: a choice beside the button).
type Quality struct {
	cell  float64 // so wide a picture of the grid should be
	least float64 // the whole at least so many times as large
	jpeg  int     // as image/jpeg counts
}

// QualityOf knows "small" and "high"; everything else is the one between.
func QualityOf(name string) Quality {
	switch name {
	case "small":
		return Quality{560, 1.25, 75}
	case "high":
		return Quality{800, 2, 90}
	}
	return Quality{720, 1.5, 82}
}

// Large are the settings for the large picture of the film of have, which may
// have been drawn with other settings.
func (s Settings) Large(have Sheet, q Quality) (Settings, error) {
	s.Big, s.Quality = 0, ""
	w, h, err := s.sizeFor(have)
	if err != nil {
		return s, err
	}
	s.Big = min(max(q.cell/float64(s.CellWidth()), q.least), bigMax, math.Sqrt(bigPixels/float64(max(w*h, 1))))
	return s, nil
}

// sizeFor is how large the overview of the film of have gets, about.
func (s Settings) sizeFor(have Sheet) (w, h int, err error) {
	head, err := newHeader(s, have.Film)
	if err != nil {
		return 0, 0, err
	}
	cell := s.CellWidth()
	if len(have.Cells) > 0 {
		c := have.Cells[0]
		cell = cell * c.H / max(c.W, 1)
	}
	rows := (max(len(s.TimesOf(have.Film.Info.Duration)), 1) + s.Cols - 1) / s.Cols
	return Width, min(head.height()+rows*(cell+2*gap+gap), maxHeight), nil // two gaps for the time
}

// px is a length of the normal overview in this one.
func (s Settings) px(n int) int {
	return int(float64(n) * s.scale())
}

// tallest is how high the overview may get.
func (s Settings) tallest() int {
	if s.Big > 0 {
		return s.px(maxHeight) // a JPEG, and Large looked at its size
	}
	return min(s.px(maxHeight), maxWebP)
}

// CellWidth is how wide the pictures of this grid are.
func (s Settings) CellWidth() int {
	return min((s.px(Width)-s.px(gap)*(s.Cols+1))/s.Cols, s.px(cellMax))
}

// Shot is one picture and its time.
type Shot struct {
	At   float64
	JPEG []byte
}

// Cell is where a picture stands in the overview, and where in the film.
type Cell struct {
	X  int     `json:"x"`
	Y  int     `json:"y"`
	W  int     `json:"w"`
	H  int     `json:"h"`
	At float64 `json:"at"`
}

// Sheet is a finished overview as it is kept.
type Sheet struct {
	W     int    `json:"w"`
	H     int    `json:"h"`
	Cells []Cell `json:"cells"`
	Lines []Line `json:"lines,omitempty"` // the facts as text, for a narrow screen
	Image []byte `json:"-"`               // WebP

	// What it was drawn from, for a film that got another name (Renamed).
	Set  Settings `json:"set"`
	Film Film     `json:"film"`
	Top  int      `json:"top"` // where the grid begins
}

// Pack is the form a Sheet is kept in: a line of JSON, then the picture.
func (s Sheet) Pack() ([]byte, error) {
	head, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return append(append(head, '\n'), s.Image...), nil
}

// Unpack reads what Pack made.
func Unpack(b []byte) (Sheet, error) {
	var s Sheet
	head, img, ok := bytes.Cut(b, []byte{'\n'})
	if !ok || len(img) == 0 {
		return s, errors.New("not an overview")
	}
	if err := json.Unmarshal(head, &s); err != nil {
		return s, err
	}
	s.Image = img
	return s, nil
}

// Dark says that a picture shows next to nothing: black, or nearly so and
// without anything in it (a fade, the moment between two scenes).
func Dark(jpg []byte) bool {
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		return false
	}
	b := img.Bounds()
	var sum, bright, n int
	for y := b.Min.Y; y < b.Max.Y; y += 3 {
		for x := b.Min.X; x < b.Max.X; x += 3 {
			v := int(color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y)
			sum += v
			n++
			if v > 48 {
				bright++
			}
		}
	}
	return n > 0 && sum/n < 14 && bright*50 < n // less than 2 % of it is lit
}

type colours struct{ back, text, soft, accent color.RGBA }

var (
	dark  = colours{color.RGBA{16, 18, 22, 255}, color.RGBA{240, 242, 245, 255}, color.RGBA{165, 173, 185, 255}, color.RGBA{96, 174, 255, 255}}
	light = colours{color.RGBA{250, 250, 251, 255}, color.RGBA{20, 22, 26, 255}, color.RGBA{90, 97, 107, 255}, color.RGBA{20, 95, 200, 255}}
)

var fonts = sync.OnceValues(func() ([2]*opentype.Font, error) {
	bold, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return [2]*opentype.Font{}, err
	}
	regular, err := opentype.Parse(goregular.TTF)
	return [2]*opentype.Font{bold, regular}, err
})

// pen writes text of one size.
type pen struct {
	font.Face
	line int // from one line to the next
}

func newPen(bold bool, px float64) (pen, error) {
	f, err := fonts()
	if err != nil {
		return pen{}, err
	}
	which := f[1]
	if bold {
		which = f[0]
	}
	face, err := opentype.NewFace(which, &opentype.FaceOptions{Size: px, DPI: 72, Hinting: font.HintingFull})
	return pen{face, int(px * 1.36)}, err
}

func (p pen) width(s string) int { return font.MeasureString(p.Face, s).Ceil() }

func (p pen) write(dst draw.Image, c color.Color, x, base int, s string) int {
	d := font.Drawer{Dst: dst, Src: image.NewUniform(c), Face: p.Face, Dot: fixed.P(x, base)}
	d.DrawString(s)
	return d.Dot.X.Ceil()
}

// fold breaks a name into at most two lines of this width; what is longer
// loses its middle, as its end (part, resolution) says as much as its start.
func (p pen) fold(s string, width int) []string {
	if p.width(s) <= width {
		return []string{s}
	}
	r := []rune(s)
	fits := func(r []rune) int { // how many runes fit into one line
		n := 0
		for n < len(r) && p.width(string(r[:n+1])) <= width {
			n++
		}
		return max(n, 1)
	}
	n := fits(r)
	// Better at a place where a name has a joint.
	for i := n; i > n*2/3; i-- {
		if strings.ContainsRune(" ._-", r[i-1]) {
			n = i
			break
		}
	}
	first, rest := string(r[:n]), r[n:]
	for cut := 0; ; cut++ {
		second := string(rest)
		if cut > 0 {
			if cut >= len(rest) {
				return []string{first}
			}
			second = "…" + string(rest[cut:])
		}
		if p.width(second) <= width {
			return []string{strings.TrimRight(first, " "), strings.TrimLeft(second, " ")}
		}
	}
}

const between = "   ·   "

// wrap spreads the items of a line over as many lines as they need.
func (p pen) wrap(l Line, width int) []string {
	var out []string
	now := ""
	head := ""
	if l.Head != "" {
		head = l.Head + ":  "
	}
	for i, it := range l.Items {
		if i == 0 {
			now = head + it
			continue
		}
		if p.width(now+between+it) > width {
			out = append(out, now)
			now = strings.Repeat(" ", 4) + it
			continue
		}
		now += between + it
	}
	return append(out, now)
}

// header is what stands above the grid.
type header struct {
	gap         int
	title, fact pen
	name        []string
	facts       []written
	lines       []Line
}

type written struct {
	text   string
	accent bool
}

func newHeader(set Settings, film Film) (header, error) {
	h := header{gap: set.px(gap)}
	var err error
	if h.title, err = newPen(true, float64(set.px(27))); err != nil {
		return h, err
	}
	if h.fact, err = newPen(false, float64(set.px(18))); err != nil {
		return h, err
	}
	inner := set.px(Width) - 2*h.gap
	if slices.Contains(set.Show, "name") {
		h.name = h.title.fold(path.Base(film.Path), inner)
	}
	h.lines = set.Lines(film)
	for _, l := range h.lines {
		for _, t := range h.fact.wrap(l, inner) {
			h.facts = append(h.facts, written{t, l.Head == ""})
		}
	}
	return h, nil
}

// height is where the grid begins.
func (h header) height() int {
	if len(h.name)+len(h.facts) == 0 {
		return h.gap
	}
	return h.gap + len(h.name)*h.title.line + len(h.facts)*h.fact.line + h.gap/2
}

func (h header) paint(img draw.Image, col colours) {
	y := h.gap
	for _, n := range h.name {
		h.title.write(img, col.text, h.gap, y+h.title.line*3/4, n)
		y += h.title.line
	}
	for _, f := range h.facts {
		c := col.soft
		if f.accent {
			c = col.accent
		}
		h.fact.write(img, c, h.gap, y+h.fact.line*3/4, f.text)
		y += h.fact.line
	}
}

// Draw puts an overview together; the picture is a PNG, for WebP (FFmpeg).
func Draw(set Settings, film Film, shots []Shot) (Sheet, []byte, error) {
	out, img, err := compose(set, film, shots)
	if err != nil {
		return out, nil, err
	}
	raw, err := asPNG(img)
	return out, raw, err
}

// DrawJPEG gives the overview as the JPEG the user saves, best with the
// settings of Large.
func DrawJPEG(set Settings, film Film, shots []Shot, q Quality) ([]byte, error) {
	_, img, err := compose(set, film, shots)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: q.jpeg})
	if err != nil {
		return nil, err
	}
	return append(Mark(film.Path), buf.Bytes()[2:]...), nil // after the two bytes every JPEG begins with
}

func compose(set Settings, film Film, shots []Shot) (Sheet, *image.RGBA, error) {
	if len(shots) == 0 {
		return Sheet{}, nil, errors.New("no pictures")
	}
	pictures := make([]image.Image, len(shots))
	for i, s := range shots {
		img, err := jpeg.Decode(bytes.NewReader(s.JPEG))
		if err != nil {
			return Sheet{}, nil, err
		}
		pictures[i] = img
	}
	col := dark
	if set.Light {
		col = light
	}
	head, err := newHeader(set, film)
	if err != nil {
		return Sheet{}, nil, err
	}
	// A narrow cell gets a smaller time, so it never runs into its neighbour.
	cellW, gap := set.CellWidth(), set.px(gap)
	stamp, err := newPen(true, min(float64(set.px(18)), float64(cellW)/7))
	if err != nil {
		return Sheet{}, nil, err
	}

	// The size of a cell is that of the first picture; one of another shape
	// (a film that changes it) is fitted in.
	size := pictures[0].Bounds().Size()
	cellH := max(cellW*size.Y/max(size.X, 1), 1)
	rows := (len(shots) + set.Cols - 1) / set.Cols
	foot := 0
	if set.Times {
		foot = stamp.line
	}

	top := head.height()
	if h := top + rows*(cellH+foot+gap); h > set.tallest() { // tall films in many rows
		cellH = max((set.tallest()-top)/rows-foot-gap, 1)
	}

	out := Sheet{W: set.px(Width), H: top + rows*(cellH+foot+gap), Lines: head.lines, Set: set, Film: film, Top: top}
	img := image.NewRGBA(image.Rect(0, 0, out.W, out.H))
	draw.Draw(img, img.Bounds(), image.NewUniform(col.back), image.Point{}, draw.Src)
	head.paint(img, col)

	// The grid in the middle: a single narrow column would stand at the edge.
	left := (out.W - set.Cols*cellW - (set.Cols-1)*gap) / 2
	long := film.Info.Duration >= 3600
	for i, p := range pictures {
		x, y := left+(i%set.Cols)*(cellW+gap), top+(i/set.Cols)*(cellH+foot+gap)
		b := p.Bounds()
		w, h := cellW, cellW*b.Dy()/max(b.Dx(), 1)
		if h > cellH {
			w, h = cellH*b.Dx()/max(b.Dy(), 1), cellH
		}
		at := image.Rect(0, 0, w, h).Add(image.Pt(x+(cellW-w)/2, y+(cellH-h)/2))
		xdraw.ApproxBiLinear.Scale(img, at, p, b, draw.Src, nil)
		out.Cells = append(out.Cells, Cell{X: at.Min.X, Y: at.Min.Y, W: at.Dx(), H: at.Dy(), At: shots[i].At})
		if set.Times {
			t := Clock(shots[i].At, long)
			stamp.write(img, col.text, x+(cellW-stamp.width(t))/2, y+cellH+foot*4/5, t)
		}
	}
	return out, img, nil
}

func asPNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img)
	return buf.Bytes(), err
}

// Stale says that the film lies at p now and the header tells something else.
func (s Sheet) Stale(p string) bool {
	return s.Top > 0 && (path.Base(p) != path.Base(s.Film.Path) && slices.Contains(s.Set.Show, "name") ||
		path.Dir(p) != path.Dir(s.Film.Path) && slices.Contains(s.Set.Show, "folder"))
}

// Renamed writes the header anew for a film that lies at p now, without
// reading the film again; the picture is a PNG, as from Draw.
func (s Sheet) Renamed(p string) (Sheet, []byte, error) {
	old, err := webp.Decode(bytes.NewReader(s.Image))
	if err != nil {
		return s, nil, err
	}
	s.Film.Path = p
	head, err := newHeader(s.Set, s.Film)
	if err != nil {
		return s, nil, err
	}
	col := dark
	if s.Set.Light {
		col = light
	}
	from, by := s.Top, head.height()-s.Top
	s.Top, s.H, s.Lines = s.Top+by, s.H+by, head.lines
	img := image.NewRGBA(image.Rect(0, 0, s.W, s.H))
	draw.Draw(img, img.Bounds(), image.NewUniform(col.back), image.Point{}, draw.Src)
	head.paint(img, col)
	draw.Draw(img, image.Rect(0, s.Top, s.W, s.H), old, image.Pt(0, from), draw.Src)
	s.Cells = slices.Clone(s.Cells)
	for i := range s.Cells {
		s.Cells[i].Y += by
	}
	raw, err := asPNG(img)
	return s, raw, err
}

// FileOf is where the overview of the film at p is saved as a file, in the
// language it was made in: "Film (overview).webp" beside it, or in a folder
// of its own there.
func (s Settings) FileOf(p string) string { return s.fileOf(p, ".webp") }

// JPEGOf is where the button "Save beside the video" puts it (1.0.2, the
// user's wish: what he saves himself has to open everywhere; all the rest
// stays a small WebP): called as the film, "Film.jpg" (1.0.4, his wish). Where
// another picture has that name already, second says "Film (overview).jpg".
// longest is how long a name may be there, in bytes.
func (s Settings) JPEGOf(p string, longest int) (first, second string) {
	stem, end := strings.TrimSuffix(path.Base(p), path.Ext(p)), ".jpg"
	beside := func(end string) string { return path.Join(path.Dir(p), fitting(stem, end, longest)) }
	return beside(end), beside(" (" + s.called() + ")" + end)
}

func (s Settings) called() string {
	if s.Lang == "de" {
		return "Übersicht"
	}
	return "overview"
}

// Mark is how a JPEG of DrawJPEG begins, a comment no viewer shows: so the
// next one of the same film may take its place, and no other picture.
func Mark(film string) []byte {
	sum := sha256.Sum256([]byte(path.Base(film)))
	text := "CryptCentral overview " + hex.EncodeToString(sum[:6])
	return append([]byte{0xff, 0xd8, 0xff, 0xfe, 0, byte(len(text) + 2)}, text...)
}

func (s Settings) fileOf(p, ext string) string {
	folder := "Overviews"
	if s.Lang == "de" {
		folder = "Übersichtsbilder"
	}
	name := fitting(strings.TrimSuffix(path.Base(p), path.Ext(p)), " ("+s.called()+")"+ext, maxName)
	if s.Save == SaveFolder {
		return path.Join(path.Dir(p), folder, name)
	}
	return path.Join(path.Dir(p), name)
}

// maxName is the longest name of a file in a vault, in bytes (drive.ValidName).
const maxName = 150

// fitting is stem+end, the stem cut where both together are too long. Four
// letters made of the whole name then keep two films apart.
func fitting(stem, end string, longest int) string {
	if len(stem)+len(end) <= longest {
		return stem + end
	}
	sum := sha256.Sum256([]byte(stem))
	end = "~" + hex.EncodeToString(sum[:2]) + end
	cut := longest - len(end)
	for cut > 0 && !utf8.RuneStart(stem[cut]) {
		cut--
	}
	return strings.TrimRight(stem[:cut], " .") + end
}
