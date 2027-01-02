package bake

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func decodeOK(t *testing.T, data []byte) (pix []byte, w, h int) {
	t.Helper()
	pix, w, h, err := DecodeImage(data, assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return pix, w, h
}

func wantErr(t *testing.T, name string, data []byte, kind error, text string) {
	t.Helper()
	_, _, _, err := DecodeImage(data, assets.DefaultLimits())
	if !errors.Is(err, kind) || !strings.Contains(err.Error(), text) {
		t.Errorf("%s: got %v, want %v about %q", name, err, kind, text)
	}
}

func testPNG(t testing.TB) ([]byte, *image.NRGBA) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 9, 5))
	for y := range 5 {
		for x := range 9 {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x * 28), uint8(y * 60), 200, uint8(255 - 25*x)})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes(), img
}

func zipped(t testing.TB, files ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(files); i += 2 {
		f, err := z.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(files[i+1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestMergedImage(t *testing.T) {
	data, img := testPNG(t)
	pix, w, h := decodeOK(t, zipped(t, "mimetype", "application/x-krita", "maindoc.xml", "<DOC/>", "mergedimage.png", string(data)))
	if w != 9 || h != 5 || !bytes.Equal(pix, img.Pix) {
		t.Fatalf("%dx%d, other pixels than the merged image", w, h)
	}
	wantErr(t, "another zip", zipped(t, "readme", "x"), assets.ErrUnsupported, "mergedimage.png")
	wantErr(t, "not a png", zipped(t, "mergedimage.png", "x"), assets.ErrCorrupt, "not a PNG")
	wantErr(t, "torn", []byte("PK\x03\x04 and no more"), assets.ErrCorrupt, "zip")
}

// psd builds a Photoshop file from planes of 8-bit samples.
func psd(version, w, h, depth, mode, layers int, rle bool, planes ...[]byte) []byte {
	be := binary.BigEndian
	b := append([]byte("8BPS"), 0, byte(version), 0, 0, 0, 0, 0, 0)
	b = be.AppendUint16(b, uint16(len(planes)))
	b = be.AppendUint32(b, uint32(h))
	b = be.AppendUint32(b, uint32(w))
	b = be.AppendUint16(b, uint16(depth))
	b = be.AppendUint16(b, uint16(mode))
	b = be.AppendUint32(b, 0)
	b = be.AppendUint32(b, 0)
	inner := make([]byte, 4*version, 4*version+2)
	inner[4*version-1] = 2 // the layer info is only the count
	inner = be.AppendUint16(inner, uint16(int16(layers)))
	if version == 2 {
		b = be.AppendUint32(b, 0)
	}
	b = be.AppendUint32(b, uint32(len(inner)))
	b = append(b, inner...)
	if !rle {
		b = append(b, 0, 0)
		for _, p := range planes {
			b = append(b, p...)
		}
		return b
	}
	b = append(b, 0, 1)
	var packed []byte
	for _, p := range planes {
		row := len(p) / h
		for y := range h {
			// One run for equal bytes, or one literal; and a no-op.
			line := p[y*row:][:row]
			n := 2
			if slices.Max(line) == slices.Min(line) && row > 1 {
				packed = append(packed, byte(1-row), line[0])
			} else {
				packed = append(append(packed, byte(row-1)), line...)
				n = row + 1
			}
			packed = append(packed, 0x80)
			if n++; version == 2 {
				b = be.AppendUint32(b, uint32(n))
			} else {
				b = be.AppendUint16(b, uint16(n))
			}
		}
	}
	return append(b, packed...)
}

func TestPhotoshop(t *testing.T) {
	red, green, blue := []byte{10, 20, 30, 40}, []byte{50, 50, 50, 50}, []byte{90, 91, 92, 93}
	rgb := []byte{10, 50, 90, 255, 20, 50, 91, 255, 30, 50, 92, 255, 40, 50, 93, 255}
	wide := func(p []byte) (out []byte) {
		for _, v := range p {
			out = append(out, v, 7)
		}
		return out
	}
	for name, c := range map[string]struct {
		data []byte
		want []byte
	}{
		"raw":       {psd(1, 2, 2, 8, 3, 1, false, red, green, blue), rgb},
		"packed":    {psd(1, 2, 2, 8, 3, 1, true, red, green, blue), rgb},
		"large":     {psd(2, 2, 2, 8, 3, 1, true, red, green, blue), rgb},
		"16 bits":   {psd(1, 2, 2, 16, 3, 1, false, wide(red), wide(green), wide(blue)), rgb},
		"grey":      {psd(1, 4, 1, 8, 1, 1, false, red), []byte{10, 10, 10, 255, 20, 20, 20, 255, 30, 30, 30, 255, 40, 40, 40, 255}},
		"a channel": {psd(1, 1, 1, 8, 3, 1, false, []byte{200}, []byte{150}, []byte{100}, []byte{128}), []byte{200, 150, 100, 128}},
		// Half covered, over white: 255-128 of each value is the white.
		"transparency": {psd(1, 2, 1, 8, 3, -1, false, []byte{227, 255}, []byte{127, 255}, []byte{255, 255}, []byte{128, 0}), []byte{199, 0, 255, 128, 255, 255, 255, 0}},
	} {
		if pix, _, _ := decodeOK(t, c.data); !bytes.Equal(pix, c.want) {
			t.Errorf("%s: got %v, want %v", name, pix, c.want)
		}
	}
	whole := psd(1, 2, 2, 8, 3, 1, true, red, green, blue)
	for n := 4; n < len(whole); n++ {
		if _, _, _, err := DecodeImage(whole[:n], assets.DefaultLimits()); err == nil {
			t.Fatalf("no error for the first %d of %d bytes", n, len(whole))
		}
	}
	wantErr(t, "cmyk", psd(1, 1, 1, 8, 4, 1, false, red[:1], red[:1], red[:1], red[:1]), assets.ErrUnsupported, "colour mode 4")
	wantErr(t, "huge", psd(1, 1<<20, 1, 8, 3, 1, false), assets.ErrCorrupt, "header")
	wantErr(t, "wide", psd(1, 1<<20, 1, 8, 3, 1, false, nil, nil, nil), assets.ErrLimit, "1048576")
	// Version info that says the merged picture is missing.
	info := append([]byte("8BIM"), 0x04, 0x21, 0, 0, 0, 0, 0, 6, 0, 0, 0, 1, 0, 0)
	bare := psd(1, 2, 2, 8, 3, 1, false, red, green, blue)
	bare = slices.Concat(bare[:30], []byte{0, 0, 0, byte(len(info))}, info, bare[34:])
	// Files with 16 bits hold no layers in the usual place.
	for name, c := range map[string]struct {
		version int
		block   string
		want    []byte
	}{
		"layers over white":  {1, "8BIMLr16\x00\x00\x00\x02\xff\xff\x00\x00", []byte{199, 0, 255, 128}},
		"a channel":          {1, "8BIMLr16\x00\x00\x00\x02\x00\x01\x00\x00", []byte{227, 127, 255, 128}},
		"merged, after more": {1, "8BIMPatt\x00\x00\x00\x01x\x00\x00\x008BIMMt16\x00\x00\x00\x00", []byte{199, 0, 255, 128}},
		"large":              {2, "8B64Lr16\x00\x00\x00\x00\x00\x00\x00\x02\xff\xff\x00\x00", []byte{199, 0, 255, 128}},
		"torn":               {1, "8BIMLr16\x7f\xff\xff\xff\xff\xff\x00\x00", []byte{227, 127, 255, 128}},
	} {
		data := psd(c.version, 1, 1, 16, 3, 0, false, []byte{227, 0}, []byte{127, 0}, []byte{255, 0}, []byte{128, 0})
		// No layer info, then a global mask of two bytes.
		inner := slices.Concat(make([]byte, 4*c.version), []byte{0, 0, 0, 2, 0, 0}, []byte(c.block))
		size := 34 + 4*c.version
		data = slices.Concat(data[:size-4], []byte{0, 0, 0, byte(len(inner))}, inner, data[size+4*c.version+2:])
		if pix, _, _ := decodeOK(t, data); !bytes.Equal(pix, c.want) {
			t.Errorf("16 bits, %s: got %v, want %v", name, pix, c.want)
		}
	}
	wantErr(t, "not merged", bare, assets.ErrUnsupported, "Maximize Compatibility")
}

// ase builds Aseprite files.
type ase struct {
	w, h, depth int
	frames      [][]byte
	chunks      int
	counts      []int
	groups      bool // groups have an opacity and a blend mode
}

var le = binary.LittleEndian

func (a *ase) frame() *ase {
	a.frames, a.counts = append(a.frames, nil), append(a.counts, 0)
	return a
}

func (a *ase) chunk(kind int, body []byte) *ase {
	i := len(a.frames) - 1
	b := le.AppendUint32(a.frames[i], uint32(len(body)+6))
	a.frames[i] = append(le.AppendUint16(b, uint16(kind)), body...)
	a.counts[i]++
	return a
}

func u16s(v ...int) (b []byte) {
	for _, v := range v {
		b = le.AppendUint16(b, uint16(v))
	}
	return b
}

func (a *ase) layer(flags, kind, level, blend, opacity int, name string) *ase {
	b := append(u16s(flags, kind, level, 0, 0, blend), byte(opacity), 0, 0, 0)
	return a.chunk(0x2004, append(append(b, u16s(len(name))...), name...))
}

func (a *ase) cel(layer, x, y, opacity, kind, z int, body ...byte) *ase {
	b := append(u16s(layer, x, y), byte(opacity))
	return a.chunk(0x2005, slices.Concat(b, u16s(kind, z), make([]byte, 5), body))
}

func packed(w, h int, pix ...byte) []byte {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, _ = zw.Write(pix)
	_ = zw.Close()
	return append(u16s(w, h), z.Bytes()...)
}

func (a *ase) bytes() []byte {
	b := append(make([]byte, 4), u16s(aseMagic, len(a.frames), a.w, a.h, a.depth)...)
	flags := uint32(1)
	if a.groups {
		flags = 3
	}
	b = append(le.AppendUint32(b, flags), make([]byte, 110)...)
	for i, f := range a.frames {
		b = le.AppendUint32(b, uint32(len(f)+16))
		b = append(b, u16s(aseFrameMagic, a.counts[i], 100, 0)...)
		b = append(le.AppendUint32(b, uint32(a.counts[i])), f...)
	}
	le.PutUint32(b, uint32(len(b)))
	return b
}

func TestAseprite(t *testing.T) {
	red, blue, half := []byte{255, 0, 0, 255}, []byte{0, 0, 255, 255}, []byte{0, 255, 0, 128}
	none := make([]byte, 4)
	file := func(depth int) *ase { return (&ase{w: 2, h: 1, depth: depth}).frame() }
	palette := func(a *ase) *ase {
		b := append(u16s(4, 0, 0, 0, 2, 0), make([]byte, 8)...)
		b = append(b, 1, 0, 9, 9, 9, 255, 1, 0, 'x') // a named colour
		b = append(b, 0, 0, 255, 0, 0, 255)
		return a.chunk(0x2019, append(b, 0, 0, 0, 0, 255, 255))
	}
	for name, c := range map[string]struct {
		file *ase
		want [][]byte
	}{
		"one layer":  {file(32).layer(1, 0, 0, 0, 255, "a").cel(0, 0, 0, 255, 2, 0, packed(2, 1, slices.Concat(red, blue)...)...), [][]byte{red, blue}},
		"raw cel":    {file(32).layer(1, 0, 0, 0, 255, "a").cel(0, 0, 0, 255, 0, 0, slices.Concat(u16s(2, 1), red, blue)...), [][]byte{red, blue}},
		"off canvas": {file(32).layer(1, 0, 0, 0, 255, "a").cel(0, -1, -1, 255, 2, 0, packed(2, 2, slices.Concat(red, red, red, blue)...)...), [][]byte{blue, none}},
		"covered":    {file(32).layer(1, 0, 0, 0, 255, "a").layer(1, 0, 0, 0, 255, "b").cel(0, 0, 0, 255, 2, 0, packed(1, 1, red...)...).cel(1, 0, 0, 255, 2, 0, packed(2, 1, slices.Concat(half, half)...)...), [][]byte{{127, 128, 0, 255}, half}},
		"opacity":    {file(32).layer(1, 0, 0, 0, 128, "a").cel(0, 0, 0, 128, 2, 0, packed(1, 1, red...)...), [][]byte{{255, 0, 0, 64}, none}},
		"z-index":    {file(32).layer(1, 0, 0, 0, 255, "a").layer(1, 0, 0, 0, 255, "b").cel(0, 0, 0, 255, 2, 2, packed(1, 1, red...)...).cel(1, 0, 0, 255, 2, 0, packed(2, 1, slices.Concat(blue, blue)...)...), [][]byte{red, blue}},
		"multiply":   {file(32).layer(1, 0, 0, 0, 255, "a").layer(1, 0, 0, 1, 255, "b").cel(0, 0, 0, 255, 2, 0, packed(1, 1, 200, 100, 50, 255)...).cel(1, 0, 0, 255, 2, 0, packed(2, 1, 128, 128, 128, 255, 128, 128, 128, 255)...), [][]byte{{100, 50, 25, 255}, {128, 128, 128, 255}}},
		"hidden group": {file(32).layer(0, 1, 0, 0, 255, "g").layer(1, 0, 1, 0, 255, "in").layer(1, 0, 0, 0, 255, "out").
			cel(1, 0, 0, 255, 2, 0, packed(2, 1, slices.Concat(red, red)...)...).cel(2, 0, 0, 255, 2, 0, packed(1, 1, blue...)...), [][]byte{blue, none}},
		"grey":        {file(16).layer(1, 0, 0, 0, 255, "a").cel(0, 0, 0, 255, 2, 0, packed(2, 1, 90, 255, 30, 128)...), [][]byte{{90, 90, 90, 255}, {30, 30, 30, 128}}},
		"indexed":     {palette(file(8)).layer(1, 0, 0, 0, 255, "a").cel(0, 0, 0, 255, 2, 0, packed(2, 1, 0, 2)...), [][]byte{none, blue}},
		"backdrop":    {palette(file(8)).layer(9, 0, 0, 0, 255, "a").cel(0, 0, 0, 255, 2, 0, packed(2, 1, 0, 1)...), [][]byte{{9, 9, 9, 255}, red}},
		"old palette": {file(8).chunk(0x0004, append(u16s(1), 1, 1, 255, 0, 0)).layer(1, 0, 0, 0, 255, "a").cel(0, 0, 0, 255, 2, 0, packed(2, 1, 1, 0)...), [][]byte{red, none}},
		"frames": {file(32).layer(1, 0, 0, 0, 255, "a").cel(0, 0, 0, 255, 2, 0, packed(1, 1, red...)...).
			frame().cel(0, 1, 0, 255, 1, 0, u16s(0)...).frame(), [][]byte{red, none, none, red, none, none}},
		// The third frame keeps the palette of the second, also for a cel
		// that is linked to the first.
		"palette per frame": {(&ase{w: 1, h: 1, depth: 8}).frame().chunk(0x0004, append(u16s(1), 1, 1, 255, 0, 0)).layer(1, 0, 0, 0, 255, "a").cel(0, 0, 0, 255, 2, 0, packed(1, 1, 1)...).
			frame().chunk(0x0004, append(u16s(1), 1, 1, 0, 0, 255)).cel(0, 0, 0, 255, 2, 0, packed(1, 1, 1)...).frame().cel(0, 0, 0, 255, 1, 0, u16s(0)...), [][]byte{red, blue, blue}},
	} {
		if pix, w, h := decodeOK(t, c.file.bytes()); h != 1 || w != len(c.want) || !bytes.Equal(pix, slices.Concat(c.want...)) {
			t.Errorf("%s: got %dx%d %v, want %v", name, w, h, pix, c.want)
		}
	}

	base := func() *ase { return file(32).layer(1, 0, 0, 0, 255, "shade") }
	wantErr(t, "blend", file(32).layer(1, 0, 0, 12, 255, "shade").cel(0, 0, 0, 255, 2, 0, packed(1, 1, red...)...).bytes(), assets.ErrUnsupported, `"shade"`)
	wantErr(t, "tilemap", base().cel(0, 0, 0, 255, 3, 0).bytes(), assets.ErrUnsupported, "tilemap")
	wantErr(t, "no layer", base().cel(5, 0, 0, 255, 3, 0).bytes(), assets.ErrCorrupt, "layer 5")
	wantErr(t, "bad link", base().cel(0, 0, 0, 255, 1, 0, u16s(0)...).bytes(), assets.ErrCorrupt, "links to 0")
	wantErr(t, "bomb", base().cel(0, 0, 0, 255, 2, 0, packed(65535, 65535)...).bytes(), assets.ErrLimit, "too much")
	wantErr(t, "short cel", base().cel(0, 0, 0, 255, 2, 0, packed(2, 1, red...)...).bytes(), assets.ErrCorrupt, "cel")
	wide := file(32)
	wide.w = 60000
	wantErr(t, "wide", wide.bytes(), assets.ErrLimit, "60000")
}

func TestAsepriteGroups(t *testing.T) {
	red, blue := []byte{200, 0, 0, 255}, []byte{0, 0, 200, 255}
	grey := []byte{128, 128, 128, 255}
	one := func(p []byte) []byte { return packed(1, 1, p...) }
	file := func() *ase { return (&ase{w: 1, h: 1, depth: 32, groups: true}).frame() }
	inside := func(blend, opacity int) *ase { // two layers in a group over blue
		return file().layer(1, 0, 0, 0, 255, "below").layer(1, 1, 0, blend, opacity, "group").layer(1, 0, 1, 0, 255, "a").layer(1, 0, 1, 0, 255, "b").
			cel(0, 0, 0, 255, 2, 0, one(blue)...).cel(2, 0, 0, 255, 2, 0, one(grey)...).cel(3, 0, 0, 255, 2, 0, one(red)...)
	}
	old := inside(1, 128)
	old.groups = false
	for name, c := range map[string]struct {
		file *ase
		want []byte
	}{
		"opacity":  {inside(0, 128), []byte{100, 0, 100, 255}}, // no grey: b covers a
		"blend":    {inside(1, 255), []byte{0, 0, 0, 255}},
		"not used": {old, red},
		"alone":    {file().layer(1, 1, 0, 0, 128, "group").layer(1, 0, 1, 0, 255, "a").cel(1, 0, 0, 255, 2, 0, one(red)...), []byte{200, 0, 0, 128}},
		"nested": {file().layer(1, 1, 0, 0, 128, "outer").layer(1, 1, 1, 0, 128, "inner").layer(1, 0, 2, 0, 255, "a").
			cel(2, 0, 0, 255, 2, 0, one(red)...), []byte{200, 0, 0, 64}},
		// The layers in a group blend with each other only.
		"apart": {file().layer(1, 0, 0, 0, 255, "below").layer(1, 1, 0, 0, 255, "group").layer(1, 0, 1, 1, 255, "a").
			cel(0, 0, 0, 255, 2, 0, one(blue)...).cel(2, 0, 0, 255, 2, 0, one(red)...), red},
		"z-index": {inside(0, 255).cel(2, 0, 0, 255, 2, 2, one(grey)...), grey},
		"hidden":  {file().layer(0, 1, 0, 12, 128, "group").layer(1, 0, 1, 0, 255, "a").cel(1, 0, 0, 255, 2, 0, one(red)...), make([]byte, 4)},
	} {
		got, _, _ := decodeOK(t, c.file.bytes())
		for i := range c.want {
			if d := int(got[i]) - int(c.want[i]); d > 1 || d < -1 {
				t.Errorf("%s: got %v, want %v", name, got, c.want)
				break
			}
		}
	}
	wantErr(t, "group blend", inside(12, 255).bytes(), assets.ErrUnsupported, `"group"`)
	deep := (&ase{w: 1000, h: 1000, depth: 32, groups: true}).frame()
	for i := range 400 {
		deep.layer(1, 1, i, 0, 255, "g")
	}
	wantErr(t, "deep groups", deep.layer(1, 0, 400, 0, 255, "a").cel(400, 0, 0, 255, 2, 0, one(red)...).bytes(), assets.ErrLimit, "groups")
}

func TestAsepriteBlendModes(t *testing.T) {
	for mode, want := range map[int]byte{0: 200, 1: 78, 2: 222, 4: 100, 5: 200, 16: 255, 17: 0} {
		if got := aseBlend(mode)(100, 200); got != int(want) {
			t.Errorf("mode %d: %d, want %d", mode, got, want)
		}
	}
}

// ImageMagick writes Photoshop files, and reads them back as Photoshop does:
// with the white taken out of half-covered pixels.
func TestPhotoshopFromImageMagick(t *testing.T) {
	magick, err := exec.LookPath("magick")
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), magick, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		pix, _, _ := decodeOK(t, data)
		return pix
	}
	src, _ := testPNG(t)
	if err := os.WriteFile(filepath.Join(dir, "in.png"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"in.png", "out.psd"}, {"in.png", "-compress", "None", "out.psd"}, {"in.png", "-depth", "16", "out.psb"}, {"in.png", "-alpha", "off", "out.psd"}} {
		out := args[len(args)-1]
		run(args...)
		run(out+"[0]", "-depth", "8", "back.png")
		got, want := read(out), read("back.png")
		if len(got) != len(want) {
			t.Fatalf("%v: %d bytes, want %d", args, len(got), len(want))
		}
		for i := range got {
			// The fainter a pixel, the less of its colour is left.
			slack := 1 + 255/(int(want[i|3])+1)
			if d := int(got[i]) - int(want[i]); d > slack || -d > slack {
				t.Fatalf("%v: byte %d is %d, want %d", args, i, got[i], want[i])
			}
		}
	}
}

func FuzzPaint(f *testing.F) {
	f.Add(psd(1, 2, 2, 8, 3, -1, true, make([]byte, 4), make([]byte, 4), make([]byte, 4), make([]byte, 4)))
	f.Add(psd(2, 2, 2, 16, 1, 1, false, make([]byte, 8)))
	f.Add((&ase{w: 2, h: 1, depth: 32}).frame().layer(1, 0, 0, 1, 255, "a").cel(0, 0, 0, 255, 2, 0, packed(1, 1, 1, 2, 3, 4)...).frame().cel(0, 0, 0, 9, 1, 0, 0, 0).bytes())
	groups := (&ase{w: 2, h: 1, depth: 32, groups: true}).frame().layer(1, 1, 0, 1, 99, "g").layer(1, 0, 1, 0, 255, "a").cel(1, 0, 0, 255, 2, 0, packed(1, 1, 1, 2, 3, 4)...)
	f.Add(groups.bytes())
	data, _ := testPNG(f)
	f.Add(zipped(f, "mergedimage.png", string(data)))
	lim := assets.DefaultLimits()
	lim.MaxTextureSize, lim.MaxFileBytes = 64, 1<<20
	f.Fuzz(func(t *testing.T, data []byte) {
		pix, w, h, err := DecodeImage(data, lim)
		if err == nil && len(pix) != 4*w*h {
			t.Fatalf("%d bytes for %dx%d", len(pix), w, h)
		}
	})
}
