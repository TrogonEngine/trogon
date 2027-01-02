package looks

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx/internal/glyphs"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// textOf returns the letters of s, with the masks that the antialiasing needs.
func textOf(t testing.TB, s string, points, scale float32, smooth textfx.Antialias) *textfx.Text {
	t.Helper()
	fine := scale
	if smooth == textfx.High {
		fine *= 2
	}
	all, size, err := glyphs.Of(glyphs.Bold(), s, float64(points*fine))
	if err != nil {
		t.Fatal(err)
	}
	text := &textfx.Text{Scale: scale, Color: widget.ColorWhite, Antialias: smooth, Size: geometry.Sz(size.Width/fine, size.Height/fine)}
	for _, g := range all {
		text.Letters = append(text.Letters, textfx.Letter{Mask: g.Mask, Baseline: g.Baseline, Line: g.Line})
	}
	return text
}

// sample is a word that shows a look, and what stands behind it.
type sample struct {
	word      string
	top, down uint32
	at        time.Duration
}

var samples = map[string]sample{
	"Arcade":   {"PLAYER 1", 0x10002b, 0x3c096c, 300 * time.Millisecond},
	"Broken":   {"SYSTEM", 0x0a0a0c, 0x15151a, 1200 * time.Millisecond},
	"Burning":  {"EMBERS", 0x140a08, 0x2a120a, 0},
	"Candy":    {"Sugar", 0xffe3ee, 0xffc2d9, 0},
	"Chrome":   {"TURBO", 0x1a1030, 0x46186b, 0},
	"Comic":    {"KAPOW!", 0x35c4f0, 0x1583d8, 0},
	"Engraved": {"Pressed", 0x9aa3ad, 0x7f8994, 0},
	"Glass":    {"Clear", 0x1f6f8b, 0x7a3b8f, 0},
	"Gold":     {"ROYAL", 0x2a0d12, 0x12060a, 0},
	"Hologram": {"HOLO-7", 0x02121a, 0x03222b, 400 * time.Millisecond},
	"Ice":      {"FROST", 0x0a2540, 0x1d5f8a, 0},
	"Lava":     {"MAGMA", 0x1b0a06, 0x060202, 800 * time.Millisecond},
	"Lifted":   {"Chapter", 0x3d6b8e, 0x2b4d6b, 0},
	"Neon":     {"NEON", 0x0b0614, 0x1a0b2e, 0},
	"Outlined": {"Harbor", 0x7fb069, 0xd9c27a, 0},
	"Rainbow":  {"PRISM", 0x101018, 0x1c1c28, 0},
	"Silver":   {"KNIGHT", 0x1d2533, 0x0d1119, 0},
	"Stone":    {"RUINS", 0x6f7f52, 0x3a4a2c, 0},
	"Sunset":   {"SUNSET", 0x1b0b3b, 0x7a1f5c, 0},
	"Toxic":    {"TOXIC", 0x0c120a, 0x1c2a10, 0},
	"Tubes":    {"OPEN", 0x070a12, 0x101a2b, 0},

	"Aurora":     {"Hello", 0x0c0c16, 0x14121f, 600 * time.Millisecond},
	"Chalk":      {"Today", 0x24362e, 0x1c2b25, 0},
	"Electric":   {"VOLT", 0x070a16, 0x0e1530, 620 * time.Millisecond},
	"Fire":       {"INFERNO", 0x140806, 0x240c06, 700 * time.Millisecond},
	"Frozen":     {"Winter", 0x14304e, 0x2c5c86, 900 * time.Millisecond},
	"Glaze":      {"Fluid", 0x2a6fd0, 0xc04a8c, 300 * time.Millisecond},
	"Ink":        {"Secret", 0x1c2a4a, 0x16213a, 500 * time.Millisecond},
	"Iridescent": {"Bubble", 0x2a2440, 0x3c3458, 400 * time.Millisecond},
	"Karaoke":    {"Sing with\nme now", 0x2a1c3c, 0x4a2a50, 0},
	"Magic":      {"Wizard", 0x140a2c, 0x241048, 500 * time.Millisecond},
	"Party":      {"You win!", 0x2a1a5c, 0x46267a, 700 * time.Millisecond},
	"Retro":      {"LEVEL 1", 0x3c6ad0, 0x6a9cf0, 0},
	"Shimmer":    {"Loading", 0x101216, 0x16191f, 500 * time.Millisecond},
	"Speed":      {"Turbo", 0x10141f, 0x1a2234, 300 * time.Millisecond},
	"Titanium":   {"TITAN", 0x1c1c1e, 0x2c2c30, 0},
	"Water":      {"OCEAN", 0x0c2438, 0x14405c, 500 * time.Millisecond},
	"Written":    {"Hello", 0x1a2340, 0x2a3a66, 0},

	"Big":     {"Wow!", 0x2b78ff, 0x1a62e8, 900 * time.Millisecond},
	"Small":   {"oh no", 0x2b78ff, 0x1a62e8, 450 * time.Millisecond},
	"Shake":   {"Nope", 0x2b78ff, 0x1a62e8, 400 * time.Millisecond},
	"Nod":     {"Yes", 0x2b78ff, 0x1a62e8, 380 * time.Millisecond},
	"Explode": {"Boom", 0x2b78ff, 0x1a62e8, 650 * time.Millisecond},
	"Ripple":  {"Ripple", 0x2b78ff, 0x1a62e8, 500 * time.Millisecond},
	"Bloom":   {"Bloom", 0x2b78ff, 0x1a62e8, 500 * time.Millisecond},
	"Jitter":  {"So cold", 0x2b78ff, 0x1a62e8, 300 * time.Millisecond},
}

// TestGallery writes pictures of the looks to the folder in TEXTFX_GALLERY.
// TEXTFX_BACK is a color to show them on, as ffffff, or "busy".
func TestGallery(t *testing.T) {
	dir := os.Getenv("TEXTFX_GALLERY")
	if dir == "" {
		t.Skip("TEXTFX_GALLERY names no folder")
	}
	kinds := []textfx.Antialias{textfx.Off, textfx.Normal, textfx.High}
	for _, scale := range []float32{1, 2} {
		looks := All()
		all, small := make([]*image.RGBA, 0, len(looks)), make([]*image.RGBA, 0, len(looks))
		for _, l := range looks {
			img := show(t, l, 100, scale, textfx.Normal)
			all = append(all, img)
			save(t, filepath.Join(dir, fmt.Sprintf("look-%s@%gx.png", strings.ToLower(l.Name), scale)), img)
			small = append(small, enlarge(show(t, l, 32, scale, textfx.Normal), 2))
		}
		save(t, filepath.Join(dir, fmt.Sprintf("looks@%gx.png", scale)), sheet(all, 4))
		save(t, filepath.Join(dir, fmt.Sprintf("small@%gx.png", scale)), sheet(small, 5))
	}
	var presets, strips []*image.RGBA //nolint:prealloc // the pictures cost far more
	for _, l := range All() {
		var all, strip []*image.RGBA
		s := newStage(t, l, 56, 2, textfx.Normal)
		for _, p := range l.Presets {
			effects := l.Effects(56, p.Name, nil)
			if l.Name == "Written" {
				effects = l.Effects(56, p.Name, Settings{"progress": float32(0.62)})
			}
			all = append(all, s.show(effects, samples[l.Name].at))
		}
		presets = append(presets, row(all))
		if textfx.Animated(l.Effects(40, "", nil)) || progress(l) != "" {
			s := newStage(t, l, 40, 2, textfx.Normal)
			long := 1600 * time.Millisecond
			for i := range 8 {
				at := long * time.Duration(i) / 8
				strip = append(strip, s.show(l.moment(40, "", at, long), at))
			}
			strips = append(strips, row(strip))
		}
	}
	save(t, filepath.Join(dir, "presets@2x.png"), column(presets))
	save(t, filepath.Join(dir, "motion-looks.png"), column(strips))
	var smooth []*image.RGBA
	for _, l := range All() {
		if slices.Contains([]string{"Arcade", "Chrome", "Comic", "Gold", "Ice", "Outlined", "Broken"}, l.Name) {
			for _, k := range kinds {
				smooth = append(smooth, enlarge(show(t, l, 48, 1, k), 3))
			}
		}
	}
	save(t, filepath.Join(dir, "antialias@1x.png"), sheet(smooth, len(kinds)))
}

// enlarge shows every pixel as a square.
func enlarge(m *image.RGBA, by int) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, m.Rect.Dx()*by, m.Rect.Dy()*by))
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			out.SetRGBA(x, y, m.RGBAAt(x/by, y/by))
		}
	}
	return out
}

// show paints a sample of a look with room around it.
func show(t testing.TB, l Look, size, scale float32, smooth textfx.Antialias) *image.RGBA {
	t.Helper()
	return newStage(t, l, size, scale, smooth).show(l.Effects(size, "", nil), samples[l.Name].at)
}

// stage shows a look at several times.
type stage struct {
	text *textfx.Text
	back *image.RGBA
	room image.Point
	r    textfx.Renderer
}

func newStage(t testing.TB, l Look, size, scale float32, smooth textfx.Antialias) *stage {
	t.Helper()
	s := samples[l.Name]
	text := textOf(t, s.word, size, scale, smooth)
	room := image.Pt(int(size*scale/2.2), int(size*scale/2.6))
	return &stage{text: text, room: room, back: background(s, image.Rect(0, 0, int(text.Size.Width*scale)+2*room.X, int(text.Size.Height*scale)+2*room.Y))}
}

func (s *stage) show(effects []textfx.Effect, at time.Duration) *image.RGBA {
	out := image.NewRGBA(s.back.Rect)
	copy(out.Pix, s.back.Pix)
	if img, p := s.r.Draw(s.text, effects, at); img != nil {
		draw.Draw(out, img.Rect.Add(p).Add(s.room), img, image.Point{}, draw.Over)
	}
	return out
}

// progress returns the name of the option that says how far a look is.
func progress(l Look) string {
	for _, o := range l.Options {
		if o.Name == "progress" || o.Name == "level" || o.Name == "hidden" || o.Name == "burned" {
			return o.Name
		}
	}
	return ""
}

// moment returns the effects of a look at a time of a film of it, where what
// makes progress goes there and back.
func (l Look) moment(size float32, preset string, at, long time.Duration) []textfx.Effect {
	name := progress(l)
	if name == "" || name == "burned" {
		return l.Effects(size, preset, nil)
	}
	k := at.Seconds() / long.Seconds()
	v := float32(min(max(k*1.5-0.1, 0), 1))
	if name == "hidden" || name == "level" {
		v = float32(0.5 - 0.5*math.Cos(2*math.Pi*k))
	}
	return l.Effects(size, preset, Settings{name: v})
}

// TestFilms writes the raw frames of every animated look to the folder in
// TEXTFX_FILMS, with their size in the name.
func TestFilms(t *testing.T) {
	dir := os.Getenv("TEXTFX_FILMS")
	if dir == "" {
		t.Skip("TEXTFX_FILMS names no folder")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, l := range All() {
		only := os.Getenv("TEXTFX_LOOK")
		if !textfx.Animated(l.Effects(40, "", nil)) && progress(l) == "" || only != "" && !strings.Contains(only, l.Name) {
			continue
		}
		// A film without a rest begins with the end of itself, so that it repeats
		// without a jump.
		const blend = 500 * time.Millisecond
		long := 3 * time.Second
		for _, e := range l.Effects(80, "", nil) {
			switch e := e.(type) {
			case textfx.Move:
				long = max(e.Every, 0)
			case textfx.Shine:
				long = max(e.Every, 0)
			}
		}
		for rest := long; rest > 0 && long < 2*time.Second; {
			long += rest
		}
		if long == 0 {
			long = 3 * time.Second
		}
		s := newStage(t, l, 80, 1.5, textfx.Normal)
		w, h := s.back.Rect.Dx()&^1, s.back.Rect.Dy()&^1
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s_%dx%d.rgba", strings.ToLower(l.Name), w, h)))
		if err != nil {
			t.Fatal(err)
		}
		for at := time.Duration(0); at < long; at += time.Second / 60 {
			img := s.show(l.moment(80, "", at, long), at)
			if at < blend && l.option("every") == nil && (progress(l) == "" || progress(l) == "burned") {
				blendInto(img, s.show(l.moment(80, "", at+long, long), at+long), 1-at.Seconds()/blend.Seconds())
			}
			for y := range h {
				if _, err := f.Write(img.Pix[y*img.Stride : y*img.Stride+4*w]); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// blendInto mixes a part of another picture into one.
func blendInto(m, other *image.RGBA, part float64) {
	for i, v := range m.Pix {
		m.Pix[i] = uint8(float64(v)*(1-part) + float64(other.Pix[i])*part + 0.5)
	}
}

func (l Look) option(name string) *Option {
	for i := range l.Options {
		if l.Options[i].Name == name {
			return &l.Options[i]
		}
	}
	return nil
}

// row puts pictures next to each other without any room.
func row(all []*image.RGBA) *image.RGBA {
	w, h := 0, 0
	for _, m := range all {
		w, h = w+m.Rect.Dx(), max(h, m.Rect.Dy())
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	x := 0
	for _, m := range all {
		draw.Draw(out, m.Rect.Add(image.Pt(x, 0)), m, image.Point{}, draw.Src)
		x += m.Rect.Dx()
	}
	return out
}

// column puts pictures below each other.
func column(all []*image.RGBA) *image.RGBA {
	w, h := 0, 0
	for _, m := range all {
		w, h = max(w, m.Rect.Dx()), h+m.Rect.Dy()
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Rect, image.NewUniform(color.Gray{0x50}), image.Point{}, draw.Src)
	y := 0
	for _, m := range all {
		draw.Draw(out, m.Rect.Add(image.Pt(0, y)), m, image.Point{}, draw.Src)
		y += m.Rect.Dy()
	}
	return out
}

func background(s sample, r image.Rectangle) *image.RGBA {
	out := image.NewRGBA(r)
	top, bottom := widget.Hex(s.top), widget.Hex(s.down)
	back := os.Getenv("TEXTFX_BACK")
	if hex, err := strconv.ParseUint(back, 16, 32); err == nil {
		top, bottom = widget.Hex(uint32(hex)), widget.Hex(uint32(hex))
	}
	for y := range r.Dy() {
		for x := range r.Dx() {
			c := top.Lerp(bottom, float32(y)/float32(r.Dy()))
			if back == "busy" {
				u, v := float64(x), float64(y)
				c = widget.RGBA(wave(u/31+v/17), wave(u/13-v/23), wave(u/47+v/9), 1)
			}
			red, green, blue, _ := c.RGBA8()
			out.SetRGBA(x, y, color.RGBA{red, green, blue, 255})
		}
	}
	return out
}

func wave(v float64) float32 { return float32(0.5 + 0.4*math.Sin(v)) }

// sheet puts pictures next to each other.
func sheet(all []*image.RGBA, columns int) *image.RGBA {
	var w, h int
	for _, m := range all {
		w, h = max(w, m.Rect.Dx()), max(h, m.Rect.Dy())
	}
	out := image.NewRGBA(image.Rect(0, 0, w*columns, h*((len(all)+columns-1)/columns)))
	draw.Draw(out, out.Rect, image.NewUniform(color.Gray{0x50}), image.Point{}, draw.Src)
	for i, m := range all {
		draw.Draw(out, m.Rect.Add(image.Pt(i%columns*w, i/columns*h)), m, image.Point{}, draw.Src)
	}
	return out
}

func save(t testing.TB, path string, img image.Image) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
