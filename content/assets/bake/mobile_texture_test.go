package bake

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image/color"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake/bc"
	"github.com/trogonengine/trogon/content/assets/bake/ktx2"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/texcodec"
)

func mobileImage(w, h int, alpha bool) []byte {
	rgba := make([]byte, 4*w*h)
	for y := range h {
		for x := range w {
			o := 4 * (y*w + x)
			rgba[o], rgba[o+1], rgba[o+2], rgba[o+3] = byte(4*x), byte(255-3*y), byte(60+(x^y)&63), 255
			if alpha {
				rgba[o+3] = byte(255 - 2*x)
			}
		}
	}
	return rgba
}

// decodeMip0 decodes a baked texture's top level to RGBA8.
func decodeMip0(t *testing.T, tx *assets.Texture) []byte {
	t.Helper()
	d, err := decodeLevel(tx.Format, tx.Mips[0], int(tx.Width), int(tx.Height))
	if err != nil {
		t.Fatalf("%s: %v", tx.Format, err)
	}
	return d
}

func psnr(a, b []byte) float64 {
	var se float64
	for i := range a {
		d := float64(int(a[i]) - int(b[i]))
		se += d * d
	}
	if se == 0 {
		return math.Inf(1)
	}
	return 10 * math.Log10(255*255*float64(len(a))/se)
}

// TestTargetFormats: one setting bakes BC on a desktop target and ETC2,
// EAC or ASTC on a mobile one, and every result decodes close to its
// source.
func TestTargetFormats(t *testing.T) {
	lim := assets.DefaultLimits()
	for _, c := range []struct {
		target, compression string
		normal, linear      bool
		alpha               bool
		size                int
		want                assets.TextureFormat
		warn                bool
	}{
		{"", "", false, false, false, 64, assets.TexBC7SRGB, false},
		{"desktop", "", true, false, false, 64, assets.TexBC5, false},
		{"mobile", "", false, false, false, 64, assets.TexASTC4x4SRGB, false},
		{"android", "", false, true, true, 64, assets.TexASTC4x4, false},
		{"ios", "", true, false, false, 64, assets.TexEACRG11, false},
		{"android-etc2", "", false, false, false, 64, assets.TexETC2RGB8SRGB, false},
		{"android-etc2", "", false, false, true, 64, assets.TexETC2RGBA8SRGB, false},
		{"mobile", "bc1", false, false, false, 64, assets.TexETC2RGB8SRGB, false},
		{"mobile", "bc4", false, true, false, 64, assets.TexEACR11, false},
		{"mobile", "bc7", false, false, true, 64, assets.TexASTC4x4SRGB, false},
		{"mobile", "astc8x8", false, false, false, 64, assets.TexASTC8x8SRGB, false},
		{"mobile", "astc6x6", false, false, false, 48, assets.TexASTC6x6SRGB, false},
		{"mobile", "astc6x6", false, false, false, 64, assets.TexASTC4x4SRGB, true},
		{"mobile", "astc8x8", false, true, false, 36, assets.TexASTC4x4, true},
		{"mobile", "etc2", false, false, false, 30, assets.TexRGBA8SRGB, true},
		{"desktop", "eac-rg11", false, true, false, 64, assets.TexBC5, false},
		{"desktop", "astc8x8", false, false, false, 64, assets.TexBC7SRGB, false},
		{"desktop", "etc2", false, false, false, 64, assets.TexBC1SRGB, false},
		{"desktop", "bc1", false, false, false, 64, assets.TexBC1SRGB, false},
		{"desktop", "etc2", false, false, true, 64, assets.TexBC7SRGB, false},
		{"desktop", "bc1", false, true, true, 64, assets.TexBC7, true},
		{"mobile", "none", false, false, false, 64, assets.TexRGBA8SRGB, false},
	} {
		s := TextureSettings{Target: c.target, Compression: c.compression, NormalMap: c.normal}
		if c.linear {
			s.ColorSpace = "linear"
		}
		rgba := mobileImage(c.size, c.size, c.alpha)
		tx, warn, err := BakeTexture("t", rgba, c.size, c.size, s, lim)
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		if tx.Format != c.want || (len(warn) > 0) != c.warn {
			t.Errorf("%q %q normal %v %dx%d: %s, warnings %q; want %s", c.target, c.compression, c.normal, c.size, c.size, tx.Format, warn, c.want)
			continue
		}
		if c.normal != (tx.Flags&assets.TexNormalXY != 0) {
			t.Errorf("%s: normal flag %v", tx.Format, tx.Flags)
		}
		if len(tx.Mips) != assets.MaxMips(uint32(c.size), uint32(c.size)) {
			t.Errorf("%s: %d mips", tx.Format, len(tx.Mips))
		}
		got := decodeMip0(t, tx)
		// Compare the channels the format keeps.
		keep := 4
		switch tx.Format {
		case assets.TexBC4, assets.TexEACR11:
			keep = 1
		case assets.TexBC5, assets.TexEACRG11:
			keep = 2
		}
		var a, b []byte
		for i := range got {
			if i%4 < keep {
				a, b = append(a, rgba[i]), append(b, got[i])
			}
		}
		if p := psnr(a, b); p < 26 {
			t.Errorf("%s: %.1f dB", tx.Format, p)
		}
	}
	if _, err := pickFormat(TextureSettings{Compression: "pvrtc"}, true, true); !errors.Is(err, assets.ErrUnsupported) {
		t.Errorf("unknown compression: %v", err)
	}
	for _, target := range []string{"mobile", "android", "ios", "android-etc2", "ios-low"} {
		if !MobileTarget(target) {
			t.Errorf("%q is not mobile", target)
		}
	}
	for _, target := range []string{"", "desktop", "mobileish", "web"} {
		if MobileTarget(target) {
			t.Errorf("%q is mobile", target)
		}
	}
}

// TestBakeMobileTarget bakes the same tree for a desktop and a mobile
// target through the baker; the importers see the target.
func TestBakeMobileTarget(t *testing.T) {
	root := t.TempDir()
	grad := func(x, y int) color.NRGBA { return color.NRGBA{uint8(x * 4), uint8(y * 4), 128, 255} }
	writeFiles(t, root, map[string]string{"albedo.png": string(pngBytes(t, 64, 32, grad))})
	for target, want := range map[string]assets.TextureFormat{"desktop": assets.TexBC7SRGB, "mobile": assets.TexASTC4x4SRGB, "android-etc2": assets.TexETC2RGB8SRGB} {
		b, err := Open(Config{Root: root, Target: target, Log: slog.New(slog.DiscardHandler)})
		if err != nil {
			t.Fatal(err)
		}
		g, _ := b.GUIDOf("albedo.png")
		data, err := b.Open(context.Background(), g)
		if err != nil {
			t.Fatal(err)
		}
		_, a, err := assets.Decode(data, assets.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		if tx := a.(*assets.Texture); tx.Format != want {
			t.Errorf("target %q baked %s, want %s", target, tx.Format, want)
		}
		_ = b.Close()
	}
}

func writeKTX2(t *testing.T, tx *assets.Texture) []byte {
	t.Helper()
	f, err := ktx2.FromTexture(tx)
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A level count of zero asks the loader for the mip chain.
func TestImportKTX2GeneratesMips(t *testing.T) {
	lim := assets.DefaultLimits()
	rgba := mobileImage(32, 32, true)
	full, _, err := BakeTexture("p", rgba, 32, 32, TextureSettings{Compression: "none"}, lim)
	if err != nil {
		t.Fatal(err)
	}
	top := *full
	top.Mips = full.Mips[:1]
	file := writeKTX2(t, &top)
	for _, c := range []struct {
		count  uint32
		noMips bool
		want   [][]byte
	}{{1, false, top.Mips}, {0, false, full.Mips}, {0, true, top.Mips}} {
		binary.LittleEndian.PutUint32(file[40:], c.count)
		got, warn, err := ImportKTX2("p.ktx2", file, TextureSettings{NoMips: c.noMips}, lim)
		if err != nil || len(warn) != 0 || got.Format != top.Format || !slices.EqualFunc(got.Mips, c.want, bytes.Equal) {
			t.Errorf("level count %d, no mips %v: %d levels of %s, want %d: %v %v", c.count, c.noMips, len(got.Mips), got.Format, len(c.want), warn, err)
		}
	}
}

// TestImportKTX2 keeps a file's levels when the target samples them and
// re-bakes them otherwise.
func TestImportKTX2(t *testing.T) {
	lim := assets.DefaultLimits()
	rgba := mobileImage(32, 32, true)
	astc, _, err := BakeTexture("a", rgba, 32, 32, TextureSettings{Target: "mobile"}, lim)
	if err != nil {
		t.Fatal(err)
	}
	normal, _, _ := BakeTexture("n", rgba, 32, 32, TextureSettings{NormalMap: true}, lim)
	plain, _, _ := BakeTexture("p", rgba, 32, 32, TextureSettings{Compression: "none", ColorSpace: "linear"}, lim)
	file := writeKTX2(t, astc)
	// Mobile: kept byte for byte.
	got, warn, err := ImportKTX2("a.ktx2", file, TextureSettings{Target: "mobile"}, lim)
	if err != nil || got.Format != assets.TexASTC4x4SRGB || len(warn) != 0 || string(got.Mips[0]) != string(astc.Mips[0]) || len(got.Mips) != len(astc.Mips) {
		t.Fatalf("mobile import: %v %q %v", got.Format, warn, err)
	}
	// Desktop: decoded and baked as BC7, with a warning.
	got, warn, err = ImportKTX2("a.ktx2", file, TextureSettings{Target: "desktop"}, lim)
	if err != nil || got.Format != assets.TexBC7SRGB || len(warn) != 1 {
		t.Fatalf("desktop import: %v %q %v", got.Format, warn, err)
	}
	if p := psnr(rgba, decodeMip0(t, got)); p < 26 {
		t.Errorf("ASTC re-baked as BC7: %.1f dB", p)
	}
	// A BC5 normal map becomes EAC RG11 on mobile, still a normal map.
	got, _, err = ImportKTX2("n.ktx2", writeKTX2(t, normal), TextureSettings{Target: "ios", NormalMap: true}, lim)
	if err != nil || got.Format != assets.TexEACRG11 || got.Flags&assets.TexNormalXY == 0 {
		t.Fatalf("normal map import: %v flags %d: %v", got.Format, got.Flags, err)
	}
	// RGBA8 stays RGBA8 under "auto"; an explicit setting bakes it.
	got, _, err = ImportKTX2("p.ktx2", writeKTX2(t, plain), TextureSettings{Target: "mobile"}, lim)
	if err != nil || got.Format != assets.TexRGBA8 {
		t.Fatalf("RGBA8 import: %v: %v", got.Format, err)
	}
	got, _, err = ImportKTX2("p.ktx2", writeKTX2(t, plain), TextureSettings{Target: "mobile", Compression: "astc8x8"}, lim)
	if err != nil || got.Format != assets.TexASTC8x8 {
		t.Fatalf("RGBA8 import as ASTC 8x8: %v: %v", got.Format, err)
	}
	// The GPU takes whole blocks only, and max_size holds for every file.
	for _, c := range []struct {
		size, max, want uint32
		format          assets.TextureFormat
	}{{12, 0, 12, assets.TexBC7SRGB}, {10, 0, 10, assets.TexRGBA8SRGB}, {16, 8, 8, assets.TexBC7SRGB}} {
		blocks, err := bc.Encode(assets.TexBC7SRGB, mobileImage(int(c.size), int(c.size), false), int(c.size), int(c.size))
		if err != nil {
			t.Fatal(err)
		}
		src := &assets.Texture{Format: assets.TexBC7SRGB, Width: c.size, Height: c.size, Mips: [][]byte{blocks}}
		got, warn, err := ImportKTX2("b.ktx2", writeKTX2(t, src), TextureSettings{MaxSize: c.max}, lim)
		if err != nil {
			t.Fatal(err)
		}
		if kept := c.want == c.size && c.format == src.Format; got.Format != c.format || got.Width != c.want || got.Height != c.want || (len(warn) == 0) != kept {
			t.Errorf("%d with max_size %d: %s of %dx%d, warnings %q", c.size, c.max, got.Format, got.Width, got.Height, warn)
		}
	}
	// Other tools write BC7 in modes that the engine's encoder does not:
	// here red with half its alpha, in mode 5.
	red := []byte{1 << 5, 0xFF, 0x3F, 0, 0, 0, 0, 2, 2, 0, 0, 0, 0, 0, 0, 0}
	for _, c := range []struct {
		size uint32
		set  TextureSettings
		want assets.TextureFormat
	}{
		{10, TextureSettings{}, assets.TexRGBA8SRGB},
		{16, TextureSettings{MaxSize: 8}, assets.TexBC7SRGB},
		{16, TextureSettings{Compression: "bc7"}, assets.TexBC7SRGB},
		{16, TextureSettings{Target: "ios"}, assets.TexASTC4x4SRGB},
	} {
		n := int(c.size+3) / 4
		src := &assets.Texture{Format: assets.TexBC7SRGB, Width: c.size, Height: c.size, Mips: [][]byte{bytes.Repeat(red, n*n)}}
		got, _, err := ImportKTX2("b.ktx2", writeKTX2(t, src), c.set, lim)
		if err != nil {
			t.Fatalf("%d %+v: %v", c.size, c.set, err)
		}
		texel := decodeMip0(t, got)[:4]
		if got.Format != c.want || texel[0] < 253 || texel[1] > 2 || texel[2] > 2 || texel[3] < 126 || texel[3] > 130 {
			t.Errorf("%d %+v: %s of %v", c.size, c.set, got.Format, texel)
		}
	}
	// The cut-outs of a BC1 file stay when it needs a new bake: here the
	// left half of each block is red and the right half transparent.
	cut := &assets.Texture{Format: assets.TexBC1SRGB, Width: 16, Height: 16, Mips: [][]byte{bytes.Repeat([]byte{0, 0, 0, 0xF8, 0xF5, 0xF5, 0xF5, 0xF5}, 16)}}
	got, _, err = ImportKTX2("c.ktx2", writeKTX2(t, cut), TextureSettings{MaxSize: 8}, lim)
	if err != nil {
		t.Fatal(err)
	}
	if texels := decodeMip0(t, got); got.Width != 8 || texels[0] < 253 || texels[3] < 253 || texels[7] > 2 {
		t.Errorf("BC1 with cut-outs: %s of %d texels, %v", got.Format, got.Width, texels[:8])
	}
	if _, _, err := ImportKTX2("x.ktx2", []byte("not a ktx2 file at all, but long enough to have a header....................."), TextureSettings{}, lim); !errors.Is(err, assets.ErrCorrupt) {
		t.Errorf("garbage: %v", err)
	}
}

// A file with only X and Y of its normals gets Z back when it is stored in a
// format that has room for it.
func TestImportKTX2NormalZ(t *testing.T) {
	encode := map[assets.TextureFormat]func([]byte, int) ([]byte, error){
		assets.TexBC5:     func(px []byte, n int) ([]byte, error) { return bc.Encode(assets.TexBC5, px, n, n) },
		assets.TexEACRG11: func(px []byte, n int) ([]byte, error) { return texcodec.Encode(assets.TexEACRG11.GFX(), px, n, n) },
	}
	for format, enc := range encode {
		for _, c := range []struct {
			size        int
			compression string
			target      string
		}{{10, "", "desktop"}, {10, "", "ios"}, {12, "none", "desktop"}, {12, "astc4x4", "desktop"}} {
			for texel, blue := range map[[2]byte]int{{128, 128}: 255, {204, 128}: 230} {
				px := bytes.Repeat([]byte{texel[0], texel[1], 0, 255}, c.size*c.size)
				mip, err := enc(px, c.size)
				if err != nil {
					t.Fatal(err)
				}
				src := &assets.Texture{Format: format, Width: uint32(c.size), Height: uint32(c.size), Mips: [][]byte{mip}}
				got, _, err := ImportKTX2("n.ktx2", writeKTX2(t, src), TextureSettings{Target: c.target, Compression: c.compression, NormalMap: true}, assets.DefaultLimits())
				if err != nil {
					t.Fatal(err)
				}
				if p := decodeMip0(t, got); got.Flags&assets.TexNormalXY != 0 || max(int(p[2])-blue, blue-int(p[2])) > 3 {
					t.Errorf("%s of %d, compression %q for %s: %s with flags %d, texel %d, want blue %d", format, c.size, c.compression, c.target, got.Format, got.Flags, p[:4], blue)
				}
			}
		}
	}
}

// TestKTX2Importer bakes a Zstandard .ktx2 file through the baker.
func TestKTX2Importer(t *testing.T) {
	root := t.TempDir()
	etc, err := texcodec.Encode(assets.TexETC2RGBA8SRGB.GFX(), mobileImage(16, 16, true), 16, 16)
	if err != nil {
		t.Fatal(err)
	}
	f, err := ktx2.FromTexture(&assets.Texture{Format: assets.TexETC2RGBA8SRGB, Width: 16, Height: 16, Mips: [][]byte{etc}})
	if err != nil {
		t.Fatal(err)
	}
	f.Supercompression = ktx2.SupercompressionZstandard
	file, err := f.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "t.ktx2"), file, 0o644); err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]assets.TextureFormat{"android": assets.TexETC2RGBA8SRGB, "": assets.TexBC7SRGB} {
		b, err := Open(Config{Root: root, Target: target, Log: slog.New(slog.DiscardHandler)})
		if err != nil {
			t.Fatal(err)
		}
		g, ok := b.GUIDOf("t.ktx2")
		if !ok {
			t.Fatal("t.ktx2 has no GUID")
		}
		data, err := b.Open(context.Background(), g)
		if err != nil {
			t.Fatal(err)
		}
		_, a, err := assets.Decode(data, assets.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		tx := a.(*assets.Texture)
		if tx.Format != want || !strings.HasSuffix(tx.Name, "t.ktx2") {
			t.Errorf("target %q: %s %q, want %s", target, tx.Format, tx.Name, want)
		}
		if target == "android" && !bytes.Equal(tx.Mips[0], etc) {
			t.Error("the mobile bake changed the original ETC2 blocks")
		}
		_ = b.Close()
	}
}
