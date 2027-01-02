package bake

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

var quiet = slog.New(slog.DiscardHandler)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, data := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func openBaker(t *testing.T, root string, imps ...Importer) *Baker {
	t.Helper()
	if imps == nil {
		imps = DefaultImporters()
	}
	b, err := Open(Config{Root: root, Importers: imps, Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return b
}

func pngBytes(t *testing.T, w, h int, f func(x, y int) color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, f(x, y))
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// --- .meta and GUIDs ---

func TestMetaGivesStableGUIDs(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"shaders/a.wgsl": "fn a() {}\n", "notes.txt": "no importer"})
	b := openBaker(t, root)
	g, ok := b.GUIDOf("shaders/a.wgsl")
	if !ok {
		t.Fatal("no GUID")
	}
	meta, err := os.ReadFile(filepath.Join(root, "shaders/a.wgsl.meta"))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"schema_version\": 1,\n  \"guid\": \"" + g.String() + "\",\n  \"importer\": \"wgsl\"\n}\n"
	if string(meta) != want {
		t.Errorf(".meta is\n%s\nwant\n%s", meta, want)
	}
	if _, err := os.Stat(filepath.Join(root, "notes.txt.meta")); !os.IsNotExist(err) {
		t.Error("a .meta was made for a file no importer handles")
	}
	// Moving the file with its .meta keeps the GUID.
	if err := os.Rename(filepath.Join(root, "shaders"), filepath.Join(root, "moved")); err != nil {
		t.Fatal(err)
	}
	b2 := openBaker(t, root)
	if g2, _ := b2.GUIDOf("moved/a.wgsl"); g2 != g {
		t.Errorf("GUID changed on move: %v -> %v", g, g2)
	}
}

func TestMetaRejectsBadFiles(t *testing.T) {
	for name, meta := range map[string]string{
		"duplicate key": `{"schema_version":1,"guid":"0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f","guid":"0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e80"}`,
		"newer":         `{"schema_version":9,"guid":"0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f"}`,
		"unknown key":   `{"schema_version":1,"guid":"0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f","gud":1}`,
		"no guid":       `{"schema_version":1}`,
	} {
		if _, err := ParseMeta([]byte(meta)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestScanProblems(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.wgsl": "a\n", "b.wgsl": "b\n", "Rock.wgsl": "r\n", "rock.wgsl": "r\n", "gone.png.meta": "{}"})
	openBaker(t, root) // creates the .meta files
	// Copy a's .meta over b's: two files now claim one GUID.
	m, _ := os.ReadFile(filepath.Join(root, "a.wgsl.meta"))
	_ = os.WriteFile(filepath.Join(root, "b.wgsl.meta"), m, 0o644)
	b := openBaker(t, root)
	var msgs []string
	for _, p := range b.Problems() {
		msgs = append(msgs, p.String())
	}
	all := strings.Join(msgs, "\n")
	wants := []string{"b.wgsl: duplicate GUID", "gone.png.meta: orphaned"}
	if ents, _ := os.ReadDir(root); slices.ContainsFunc(ents, func(e os.DirEntry) bool { return e.Name() == "Rock.wgsl" }) &&
		slices.ContainsFunc(ents, func(e os.DirEntry) bool { return e.Name() == "rock.wgsl" }) {
		// Only a case-sensitive file system can hold both.
		wants = append(wants, "rock.wgsl: differs from Rock.wgsl only in case")
	}
	for _, want := range wants {
		if !strings.Contains(all, want) {
			t.Errorf("problems lack %q:\n%s", want, all)
		}
	}
}

// --- WGSL includes ---

func TestExpandIncludes(t *testing.T) {
	files := map[string]string{
		"shaders/lighting.wgsl": "#include \"common.wgsl\"\nfn light() {}\n",
		"shaders/common.wgsl":   "const PI = 3.14;\n",
		"lib/util.wgsl":         "fn util() {}\n#include \"/shaders/common.wgsl\"\n",
	}
	read := func(p string) ([]byte, error) {
		if s, ok := files[p]; ok {
			return []byte(s), nil
		}
		return nil, os.ErrNotExist
	}
	main := "// main\n#include \"lighting.wgsl\"\n  #include \"/lib/util.wgsl\"\n#ifdef NORMAL_MAP\nfn main() {}\n#endif"
	sh, err := ExpandIncludes("shaders/main.wgsl", []byte(main), read, assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	wantSrc := "// main\nconst PI = 3.14;\nfn light() {}\nfn util() {}\n#ifdef NORMAL_MAP\nfn main() {}\n#endif\n"
	if sh.Source != wantSrc {
		t.Errorf("source:\n%s\nwant:\n%s", sh.Source, wantSrc)
	}
	wantFiles := []string{"shaders/main.wgsl", "shaders/lighting.wgsl", "shaders/common.wgsl", "lib/util.wgsl"}
	if !reflect.DeepEqual(sh.Files, wantFiles) {
		t.Errorf("files %v", sh.Files)
	}
	// Each output line maps back to where it was written.
	want := []string{"shaders/main.wgsl:1", "shaders/common.wgsl:1", "shaders/lighting.wgsl:2", "lib/util.wgsl:1",
		"shaders/main.wgsl:4", "shaders/main.wgsl:5", "shaders/main.wgsl:6"}
	for i, w := range want {
		f, l, ok := sh.Origin(i + 1)
		if got := f + ":" + strconv.Itoa(l); !ok || got != w {
			t.Errorf("line %d from %s, want %s", i+1, got, w)
		}
	}
	// The baked shader round-trips with its line map.
	if _, _, err := assets.Decode(assets.EncodeShader(assets.NewGUID(), sh), assets.DefaultLimits()); err != nil {
		t.Error(err)
	}
}

func TestExpandIncludesErrors(t *testing.T) {
	files := map[string]string{
		"a.wgsl": "#include \"b.wgsl\"\n",
		"b.wgsl": "x\n#include \"a.wgsl\"\n",
	}
	read := func(p string) ([]byte, error) {
		if s, ok := files[p]; ok {
			return []byte(s), nil
		}
		return nil, os.ErrNotExist
	}
	lim := assets.DefaultLimits()
	for _, tc := range []struct{ src, want string }{
		{"#include \"a.wgsl\"\n", "b.wgsl:2: include cycle: a.wgsl -> b.wgsl -> a.wgsl"},
		{"ok\n#include \"missing.wgsl\"\n", "m.wgsl:2: cannot read missing.wgsl"},
		{"#include \"../../etc/passwd\"\n", "m.wgsl:1: bad include path"},
		{"#include lighting.wgsl\n", "m.wgsl:1: #include needs a quoted path"},
	} {
		_, err := ExpandIncludes("m.wgsl", []byte(tc.src), read, lim)
		var ie *IncludeError
		if !errors.As(err, &ie) || !strings.HasPrefix(err.Error(), tc.want) {
			t.Errorf("%q: %v, want %q", tc.src, err, tc.want)
		}
	}
	lim.MaxIncludeDepth = 1
	if _, err := ExpandIncludes("m.wgsl", []byte("#include \"a.wgsl\"\n"), read, lim); !errors.Is(err, assets.ErrLimit) {
		t.Errorf("depth limit: %v", err)
	}
}

// --- baking and the cache ---

type countingImporter struct {
	Importer
	n *atomic.Int32
}

func (c countingImporter) Import(ctx context.Context, in *ImportContext) error {
	c.n.Add(1)
	return c.Importer.Import(ctx, in)
}

// TestIncludeChangeRebakes: changing an include re-bakes and reports the
// shader that uses it, and only when its bytes really changed.
func TestIncludeChangeRebakes(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"main.wgsl": "#include \"inc/common.wgsl\"\nfn main() {}\n", "inc/common.wgsl": "const A = 1;\n"})
	b := openBaker(t, root)
	g, _ := b.GUIDOf("main.wgsl")
	ctx := context.Background()
	if _, err := b.Open(ctx, g); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, root, map[string]string{"inc/common.wgsl": "const A = 2;\n"})
	changed, err := b.Changed(ctx, []string{"inc/common.wgsl"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(changed, g) {
		t.Fatalf("changed %v lacks main.wgsl %v", changed, g)
	}
	data, _ := b.Open(ctx, g)
	_, a, _ := assets.Decode(data, assets.DefaultLimits())
	if !strings.Contains(a.(*assets.Shader).Source, "A = 2") {
		t.Error("include change not baked")
	}
	// Touching without a change reports nothing for main.wgsl.
	changed, _ = b.Changed(ctx, []string{"inc/common.wgsl"})
	if slices.Contains(changed, g) {
		t.Error("unchanged bytes reported as changed")
	}
	// A broken include fails the bake; the GUID is still reported so the
	// registry's reload fails and keeps the last good version.
	writeFiles(t, root, map[string]string{"inc/common.wgsl": "#include \"../main.wgsl\"\n"})
	changed, err = b.Changed(ctx, []string{"inc/common.wgsl"})
	if err == nil || !slices.Contains(changed, g) {
		t.Errorf("cycle: changed %v, err %v", changed, err)
	}
	if _, err := b.Open(ctx, g); err == nil {
		t.Error("Open served a shader whose bake failed")
	}
	// Fixing it re-bakes through the recorded dependency.
	writeFiles(t, root, map[string]string{"inc/common.wgsl": "const A = 3;\n"})
	if changed, err := b.Changed(ctx, []string{"inc/common.wgsl"}); err != nil || !slices.Contains(changed, g) {
		t.Errorf("fix: changed %v, err %v", changed, err)
	}
}

// TestBakeCache: a second baker over the same cache imports nothing; an
// importer version bump re-bakes.
func TestBakeCache(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.wgsl": "fn a() {}\n", "b.wgsl": "fn b() {}\n"})
	var n atomic.Int32
	imp := countingImporter{ShaderImporter{}, &n}
	b := openBaker(t, root, imp)
	if err := b.BakeAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 2 {
		t.Fatalf("%d imports", n.Load())
	}
	b2 := openBaker(t, root, imp)
	r, err := b2.Bake(context.Background(), "a.wgsl")
	if err != nil || !r.Cached || n.Load() != 2 {
		t.Errorf("second baker: cached=%v imports=%d err=%v", r != nil && r.Cached, n.Load(), err)
	}
	b3 := openBaker(t, root, countingImporter{versioned{ShaderImporter{}}, &n})
	if r, _ := b3.Bake(context.Background(), "a.wgsl"); r.Cached || n.Load() != 3 {
		t.Error("importer version bump did not re-bake")
	}
}

type versioned struct{ ShaderImporter }

func (versioned) Version() int { return 99 }

// TestDoubleBakeIsByteIdentical: two independent bakes of the same tree
// (separate caches) give identical bytes (§15.15: CI double-bakes and
// byte-compares).
func TestDoubleBakeIsByteIdentical(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"t.png":      string(pngBytes(t, 32, 16, func(x, y int) color.NRGBA { return color.NRGBA{uint8(x * 8), uint8(y * 16), 99, 255} })),
		"s.wgsl":     "fn s() {}\n",
		"m.material": `{"schema_version": 1, "roughness": 0.25}`,
	})
	openBaker(t, root) // write the .meta files once
	var outs [2][]byte
	for i := range 2 {
		b, err := Open(Config{Root: root, CacheDir: t.TempDir(), Log: quiet})
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := b.Export(context.Background(), dir); err != nil {
			t.Fatal(err)
		}
		_ = b.Close()
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			data, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			outs[i] = append(append(outs[i], e.Name()...), data...)
		}
	}
	if len(outs[0]) == 0 || !bytes.Equal(outs[0], outs[1]) {
		t.Error("two bakes differ")
	}
}

// --- textures ---

func TestTextureImport(t *testing.T) {
	root := t.TempDir()
	grad := func(x, y int) color.NRGBA { return color.NRGBA{uint8(x * 4), uint8(y * 4), 128, 255} }
	writeFiles(t, root, map[string]string{
		"albedo.png": string(pngBytes(t, 64, 32, grad)),
		"normal.png": string(pngBytes(t, 16, 16, func(x, y int) color.NRGBA { return color.NRGBA{128, 128, 255, 255} })),
		"odd.png":    string(pngBytes(t, 6, 5, grad)),
		"lfs.png":    "version https://git-lfs.github.com/spec/v1\noid sha256:abc\nsize 12\n",
		"big.png":    string(pngBytes(t, 64, 64, grad)),
	})
	openBaker(t, root)
	writeFiles(t, root, map[string]string{
		"normal.png.meta": metaWith(t, root, "normal.png", `{"normal_map": true}`),
		"big.png.meta":    metaWith(t, root, "big.png", `{"max_size": 16, "compression": "none"}`),
	})
	b := openBaker(t, root)
	load := func(p string) (*assets.Texture, error) {
		g, _ := b.GUIDOf(p)
		data, err := b.Open(context.Background(), g)
		if err != nil {
			return nil, err
		}
		_, a, err := assets.Decode(data, assets.DefaultLimits())
		if err != nil {
			return nil, err
		}
		return a.(*assets.Texture), nil
	}
	tx, err := load("albedo.png")
	if err != nil {
		t.Fatal(err)
	}
	if tx.Format != assets.TexBC7SRGB || len(tx.Mips) != 7 || tx.Width != 64 {
		t.Errorf("albedo: %s %dx%d %d mips", tx.Format, tx.Width, tx.Height, len(tx.Mips))
	}
	if nm, _ := load("normal.png"); nm.Format != assets.TexBC5 || nm.Flags&assets.TexNormalXY == 0 {
		t.Errorf("normal map: %s flags %d", nm.Format, nm.Flags)
	}
	if odd, _ := load("odd.png"); odd.Format != assets.TexRGBA8SRGB {
		t.Errorf("6x5 image baked as %s", odd.Format)
	}
	if r, _ := b.Bake(context.Background(), "odd.png"); len(r.Warnings) != 1 {
		t.Errorf("warnings %v", r.Warnings)
	}
	if big, _ := load("big.png"); big.Width != 16 || big.Format != assets.TexRGBA8SRGB {
		t.Errorf("max_size: %dx%d %s", big.Width, big.Height, big.Format)
	}
	if _, err := load("lfs.png"); err == nil || !strings.Contains(err.Error(), "git lfs pull") {
		t.Errorf("LFS pointer: %v", err)
	}
}

// TestPNGColourUnderTransparency: every kind of PNG keeps the colour of its
// transparent texels, as edges take it when they are filtered.
func TestPNGColourUnderTransparency(t *testing.T) {
	want := []byte{40, 200, 40, 0, 40, 200, 40, 255, 40, 200, 40, 0, 200, 40, 40, 128}
	shallow := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	copy(shallow.Pix, want)
	deep := image.NewNRGBA64(shallow.Rect)
	for i, v := range want {
		deep.Pix[2*i], deep.Pix[2*i+1] = v, v
	}
	indexed := image.NewPaletted(shallow.Rect, color.Palette{color.NRGBA{40, 200, 40, 0}, color.NRGBA{40, 200, 40, 255}, color.NRGBA{200, 40, 40, 128}})
	indexed.Pix = []byte{0, 1, 0, 2}
	for name, img := range map[string]image.Image{"8 bits": shallow, "16 bits": deep, "indexed": indexed} {
		var file bytes.Buffer
		if err := png.Encode(&file, img); err != nil {
			t.Fatal(err)
		}
		got, w, h, err := DecodeImage(file.Bytes(), assets.DefaultLimits())
		if err != nil || w != 2 || h != 2 || !bytes.Equal(got, want) {
			t.Errorf("%s: %dx%d %v (%v), want %v", name, w, h, got, err, want)
		}
	}
}

func metaWith(t *testing.T, root, p, settings string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, p+MetaExt))
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseMeta(b)
	if err != nil {
		t.Fatal(err)
	}
	m.Settings = []byte(settings)
	out, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestMipsAverageInLinearLight: black and white average to sRGB 188
// (linear 0.5), not 128.
func TestMipsAverageInLinearLight(t *testing.T) {
	px := []byte{0, 0, 0, 255, 255, 255, 255, 255, 0, 0, 0, 255, 255, 255, 255, 255}
	got, _, _ := halve(px, 2, 2, true)
	if got[0] != 188 || got[3] != 255 {
		t.Errorf("sRGB average %v", got)
	}
	got, _, _ = halve(px, 2, 2, false)
	if got[0] != 128 {
		t.Errorf("linear average %v", got)
	}
	for v := range 256 {
		if toSRGB(toLinear(byte(v))) != byte(v) {
			t.Fatalf("sRGB table does not round-trip %d", v)
		}
	}
}

// --- materials ---

func TestMaterialImport(t *testing.T) {
	tex := assets.NewGUID()
	src := `{"schema_version": 1, "name": "brick", "roughness": 0.8, "alpha_mode": "mask",
		"features": ["WET"],
		"textures": {"base_color": {"texture": "` + tex.String() + `", "sampler": {"wrap_u": "clamp", "mag": "nearest"}}}}`
	in := &ImportContext{Path: "brick.material", GUID: assets.NewGUID(), Source: []byte(src), Limits: assets.DefaultLimits()}
	if err := (MaterialImporter{}).Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	_, a, err := assets.Decode(in.outputs[0].Data, assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	m := a.(*assets.Material)
	if m.Roughness != 0.8 || m.Metallic != 1 || m.Textures[assets.SlotBaseColor].Texture != tex ||
		m.Textures[assets.SlotBaseColor].Sampler.WrapU != assets.WrapClamp || m.Textures[assets.SlotBaseColor].Sampler.Mag != assets.FilterNearest {
		t.Errorf("material %+v", m)
	}
	if want := []string{"ALPHA_MASK", "BASE_COLOR_MAP", "WET"}; !reflect.DeepEqual(m.Features, want) {
		t.Errorf("features %v", m.Features)
	}
	for _, bad := range []string{
		`{"schema_version": 1, "roughness": 0.5, "roughness": 0.6}`,
		`{"schema_version": 1, "roughnes": 0.5}`,
		`{"schema_version": 2}`,
		`{"schema_version": 1, "textures": {"albedo": {}}}`,
	} {
		in := &ImportContext{Path: "x.material", Source: []byte(bad), Limits: assets.DefaultLimits()}
		if err := (MaterialImporter{}).Import(context.Background(), in); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

// TestExportMatchesDevLoad: the release layout serves the same bytes as
// the dev baker, so both go through one runtime loader.
func TestExportMatchesDevLoad(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.wgsl": "fn a() {}\n"})
	b := openBaker(t, root)
	dir := t.TempDir()
	if err := b.Export(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	g, _ := b.GUIDOf("a.wgsl")
	dev, _ := b.Open(context.Background(), g)
	f, err := os.Open(filepath.Join(dir, g.String()+".g3b"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rel, _ := io.ReadAll(f)
	if !bytes.Equal(dev, rel) {
		t.Error("exported bytes differ from the dev bake")
	}
}

func TestRawImporter(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"room.scene": "{\"entities\": []}"})
	b := openBaker(t, root, RawImporter{Exts: []string{".scene"}})
	g, _ := b.GUIDOf("room.scene")
	data, err := b.Open(context.Background(), g)
	if err != nil {
		t.Fatal(err)
	}
	if _, a, _ := assets.Decode(data, assets.DefaultLimits()); string(a.(*assets.Blob).Data) != "{\"entities\": []}" {
		t.Error("blob bytes changed")
	}
	if _, err := b.Open(context.Background(), assets.NewGUID()); !errors.Is(err, assets.ErrNotFound) {
		t.Errorf("unknown GUID: %v", err)
	}
}
