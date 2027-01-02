package bake

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"image/color"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// recorder lists the sources that were imported rather than served from
// the cache.
type recorder struct {
	mu    sync.Mutex
	paths []string
}

// take returns the imported paths, sorted, and forgets them.
func (r *recorder) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.paths
	r.paths = nil
	slices.Sort(out)
	return out
}

type recording struct {
	Importer
	r *recorder
}

func (r recording) Import(ctx context.Context, in *ImportContext) error {
	r.r.mu.Lock()
	r.r.paths = append(r.r.paths, in.Path)
	r.r.mu.Unlock()
	return r.Importer.Import(ctx, in)
}

// interrupting cancels its bake on the nth import, as a writer killed in
// the middle of a pack build.
type interrupting struct {
	Importer
	n      *atomic.Int32
	at     int32
	cancel context.CancelFunc
}

func (i interrupting) Import(ctx context.Context, in *ImportContext) error {
	if i.n.Add(1) == i.at {
		i.cancel()
		return ctx.Err()
	}
	return i.Importer.Import(ctx, in)
}

// gated holds its nth import until wait closes.
type gated struct {
	Importer
	n    *atomic.Int32
	at   int32
	wait <-chan struct{}
}

func (g gated) Import(ctx context.Context, in *ImportContext) error {
	if g.n.Add(1) == g.at {
		<-g.wait
	}
	return g.Importer.Import(ctx, in)
}

func packImporters(wrap func(Importer) Importer) []Importer {
	imps := append(DefaultImporters(), Adapt(refImporter{}))
	if wrap != nil {
		for i, imp := range imps {
			imps[i] = wrap(imp)
		}
	}
	return imps
}

// writePackTree writes a small content pack's sources and their .meta
// files: shaders sharing an include, a texture, a material, a glTF model
// and a reference to the texture (adapt_test.go's refImporter).
func writePackTree(t *testing.T, root string) {
	t.Helper()
	writeFiles(t, root, map[string]string{
		"shaders/common.wgsl": "const A = 1;\n",
		"shaders/a.wgsl":      "#include \"common.wgsl\"\nfn a() {}\n",
		"shaders/b.wgsl":      "#include \"common.wgsl\"\nfn b() {}\n",
		"shaders/c.wgsl":      "fn c() {}\n",
		"t.png":               string(pngBytes(t, 16, 8, func(x, y int) color.NRGBA { return color.NRGBA{uint8(x * 16), uint8(y * 32), 7, 255} })),
		"m.material":          `{"schema_version": 1, "roughness": 0.5}`,
		"cube.glb":            string(glbtest.Cube()),
	})
	b := openBaker(t, root, packImporters(nil)...)
	g, _ := b.GUIDOf("t.png")
	writeFiles(t, root, map[string]string{"level.ref": g.String() + "\n"})
	if err := b.Scan(); err != nil {
		t.Fatal(err)
	}
}

// copyTree copies the sources and .meta files under src to dst, without
// the bake cache.
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			if d.Name() == ".engine" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// exportPack exports cfg's root into dir and returns the pack.
func exportPack(t *testing.T, cfg Config, dir string) map[string][]byte {
	t.Helper()
	if cfg.Importers == nil {
		cfg.Importers = packImporters(nil)
	}
	cfg.Log = quiet
	b, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := b.Export(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	return readPack(t, dir)
}

func readPack(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	pack := map[string][]byte{}
	for _, e := range ents {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		pack[e.Name()] = data
	}
	return pack
}

func samePack(t *testing.T, got, want map[string][]byte) {
	t.Helper()
	if len(want) == 0 {
		t.Fatal("empty reference pack")
	}
	for name, data := range want {
		if g, ok := got[name]; !ok {
			t.Errorf("pack lacks %s", name)
		} else if !bytes.Equal(g, data) {
			t.Errorf("%s differs from the clean bake", name)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("pack has extra file %s", name)
		}
	}
}

// TestPackIsPathIndependent: the same sources baked in two unrelated
// absolute directories, with separate caches and pack directories, give
// byte-identical packs, and no absolute path reaches a pack or a cache.
func TestPackIsPathIndependent(t *testing.T) {
	src := t.TempDir()
	writePackTree(t, src)
	roots := []string{filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "some", "deeper", "b")}
	caches := []string{"", filepath.Join(t.TempDir(), "elsewhere", "cache")}
	var packs [2]map[string][]byte
	var dirs [2]string
	for i, root := range roots {
		copyTree(t, src, root)
		dirs[i] = filepath.Join(t.TempDir(), "pack")
		packs[i] = exportPack(t, Config{Root: root, CacheDir: caches[i]}, dirs[i])
	}
	samePack(t, packs[1], packs[0])
	if len(packs[0]) < 10 {
		t.Errorf("pack has %d assets; the tree bakes more", len(packs[0]))
	}
	for _, dir := range []string{dirs[0], dirs[1], filepath.Join(roots[0], ".engine"), caches[1]} {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(p)
			for _, abs := range []string{src, roots[0], roots[1], os.TempDir()} {
				if bytes.Contains(data, []byte(filepath.ToSlash(abs))) || bytes.Contains(data, []byte(abs)) {
					t.Errorf("%s holds the absolute path %s", p, abs)
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestPackRecoversFromDamagedCache: two writers race on one cache, one is
// interrupted part-way, then objects and manifests are damaged and an
// earlier export left stale files. The next export still matches a clean
// bake byte for byte and repairs the cache.
func TestPackRecoversFromDamagedCache(t *testing.T) {
	src := t.TempDir()
	writePackTree(t, src)
	cleanRoot := filepath.Join(t.TempDir(), "clean")
	copyTree(t, src, cleanRoot)
	clean := exportPack(t, Config{Root: cleanRoot}, t.TempDir())

	root := filepath.Join(t.TempDir(), "work")
	copyTree(t, src, root)
	cacheDir := filepath.Join(t.TempDir(), "cache")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// The first writer holds its third import until the second has been
	// interrupted on its second, so the second always imports something
	// the first has not cached yet, and both write the same objects.
	var n1, n2 atomic.Int32
	writers := [][]Importer{
		packImporters(func(imp Importer) Importer { return gated{imp, &n1, 3, ctx.Done()} }),
		packImporters(func(imp Importer) Importer { return interrupting{imp, &n2, 2, cancel} }),
	}
	ctxs := []context.Context{t.Context(), ctx}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() {
			b, err := Open(Config{Root: root, CacheDir: cacheDir, Importers: writers[i], Log: quiet})
			if err != nil {
				errs[i] = err
				return
			}
			defer b.Close()
			b.workers = 1 // the gates count imports in source order
			errs[i] = b.BakeAll(ctxs[i])
		})
	}
	wg.Wait()
	if errs[0] != nil {
		t.Fatal(errs[0])
	}
	if !errors.Is(errs[1], context.Canceled) {
		t.Fatalf("the interrupted writer finished: %v", errs[1])
	}

	// Damage the cache: torn temporaries, truncated, flipped and missing
	// objects, and manifests that do not parse, give a GUID the source
	// does not derive or name a malformed object.
	objs, _ := filepath.Glob(filepath.Join(cacheDir, "objects", "*", "*.g3b"))
	mans, _ := filepath.Glob(filepath.Join(cacheDir, "manifests", "*.json"))
	if len(objs) < 6 || len(mans) < 6 {
		t.Fatalf("%d objects, %d manifests", len(objs), len(mans))
	}
	slices.Sort(objs)
	slices.Sort(mans)
	for i, p := range objs {
		data, _ := os.ReadFile(p)
		switch i % 4 {
		case 0:
			data = data[:len(data)/2]
		case 1:
			data[len(data)/2] ^= 0xff
		case 2:
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i, p := range mans {
		data, _ := os.ReadFile(p)
		var m manifest
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		switch i % 4 {
		case 0:
			data = data[:len(data)/3]
		case 1:
			m.Outputs[0].GUID = assets.NewGUID()
			data, _ = json.Marshal(&m)
		case 2:
			m.Outputs[0].Object = "0"
			data, _ = json.Marshal(&m)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFiles(t, cacheDir, map[string]string{"objects/ab/.tmp-1": "torn", "manifests/.tmp-2": "{"})

	// An earlier, interrupted export left a stale asset and a temporary.
	dir := t.TempDir()
	stale := assets.NewGUID().String() + ".g3b"
	writeFiles(t, dir, map[string]string{stale: "stale", ".tmp-3": "torn", "notes.txt": "not the exporter's"})

	got := exportPack(t, Config{Root: root, CacheDir: cacheDir}, dir)
	if string(got["notes.txt"]) != "not the exporter's" {
		t.Error("export removed a file it did not write")
	}
	delete(got, "notes.txt")
	samePack(t, got, clean)

	// Every object left in the cache is intact again.
	objs, _ = filepath.Glob(filepath.Join(cacheDir, "objects", "*", "*.g3b"))
	for _, p := range objs {
		data, _ := os.ReadFile(p)
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:])+".g3b" != filepath.Base(p) {
			t.Errorf("%s is still damaged", p)
		}
	}
}

// TestOpenReimportsDamagedObject: the dev path serves an import, never the
// damaged bytes of a cached object.
func TestOpenReimportsDamagedObject(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.wgsl": "fn a() {}\n"})
	b := openBaker(t, root)
	g, _ := b.GUIDOf("a.wgsl")
	want, err := b.Open(t.Context(), g)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(want)
	p := b.cache.objectPath(hex.EncodeToString(sum[:]))
	if err := os.WriteFile(p, []byte("damaged"), 0o644); err != nil {
		t.Fatal(err)
	}
	b2 := openBaker(t, root)
	if got, err := b2.Open(t.Context(), g); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("Open after damage: %v", err)
	}
	if got, _ := os.ReadFile(p); !bytes.Equal(got, want) {
		t.Error("the damaged object was not rewritten")
	}
}

// TestChangedInputRebakesOnlyDependants: a changed input re-bakes exactly
// the sources the dependency graph lists for it, in the session that sees
// the change and in a later one over the warm cache, and the warm cache
// then exports what a clean bake of the edited tree does.
func TestChangedInputRebakesOnlyDependants(t *testing.T) {
	root := t.TempDir()
	writePackTree(t, root)
	rec := &recorder{}
	imps := packImporters(func(imp Importer) Importer { return recording{imp, rec} })
	b := openBaker(t, root, imps...)
	ctx := t.Context()
	if err := b.BakeAll(ctx); err != nil {
		t.Fatal(err)
	}
	all := []string{"cube.glb", "level.ref", "m.material", "shaders/a.wgsl", "shaders/b.wgsl", "shaders/c.wgsl", "shaders/common.wgsl", "t.png"}
	if got := rec.take(); !slices.Equal(got, all) {
		t.Fatalf("first bake imported %v", got)
	}
	expect := func(what string, b *Baker, p string, want []string) {
		t.Helper()
		if got := b.Dependants(p); !slices.Equal(got, want) {
			t.Errorf("%s: Dependants(%s) = %v, want %v", what, p, got, want)
		}
		if got := rec.take(); !slices.Equal(got, want) {
			t.Errorf("%s: re-baked %v, want %v", what, got, want)
		}
	}

	// In the session that sees it: an include.
	shaders := []string{"shaders/a.wgsl", "shaders/b.wgsl", "shaders/common.wgsl"}
	writeFiles(t, root, map[string]string{"shaders/common.wgsl": "const A = 2;\n"})
	changed, err := b.Changed(ctx, []string{"shaders/common.wgsl"})
	if err != nil {
		t.Fatal(err)
	}
	var want []assets.GUID
	for _, p := range shaders {
		g, _ := b.GUIDOf(p)
		want = append(want, g)
	}
	slices.SortFunc(want, assets.GUID.Compare)
	if !slices.Equal(changed, want) {
		t.Errorf("Changed reported %v, want %v", changed, want)
	}
	expect("include", b, "shaders/common.wgsl", shaders)

	// A .meta another source reads through ReadSource.
	g, _ := b.GUIDOf("t.png")
	texDeps := []string{"level.ref", "t.png"}
	writeFiles(t, root, map[string]string{"t.png.meta": `{"schema_version": 1, "guid": "` + g.String() + `", "importer": "texture", "settings": {"color_space": "linear"}}`})
	if _, err := b.Changed(ctx, []string{"t.png.meta"}); err != nil {
		t.Fatal(err)
	}
	expect("meta", b, "t.png.meta", texDeps)

	// In a later session over the warm cache: a source others read, and a
	// move, which renames the shader's file in its baked bytes.
	writeFiles(t, root, map[string]string{"t.png": string(pngBytes(t, 8, 8, func(x, y int) color.NRGBA { return color.NRGBA{9, uint8(x * 32), uint8(y * 32), 255} }))})
	for _, p := range []string{"shaders/c.wgsl", "shaders/c.wgsl.meta"} {
		if err := os.MkdirAll(filepath.Join(root, "shaders", "moved"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(root, p), filepath.Join(root, "shaders", "moved", filepath.Base(p))); err != nil {
			t.Fatal(err)
		}
	}
	b2 := openBaker(t, root, imps...)
	if err := b2.BakeAll(ctx); err != nil {
		t.Fatal(err)
	}
	if got := rec.take(); !slices.Equal(got, []string{"level.ref", "shaders/moved/c.wgsl", "t.png"}) {
		t.Errorf("warm cache re-baked %v", got)
	}
	if got := b2.Dependants("t.png"); !slices.Equal(got, texDeps) {
		t.Errorf("Dependants(t.png) = %v", got)
	}

	warm := exportPack(t, Config{Root: root}, t.TempDir())
	cleanRoot := filepath.Join(t.TempDir(), "clean")
	copyTree(t, root, cleanRoot)
	samePack(t, warm, exportPack(t, Config{Root: cleanRoot}, t.TempDir()))
}

func TestValidSum(t *testing.T) {
	ok := strings.Repeat("0a", 32)
	for sum, want := range map[string]bool{ok: true, "": false, "0": false, strings.ToUpper(ok): false, ok[:63] + "g": false, ok + "00": false} {
		if validSum(sum) != want {
			t.Errorf("validSum(%q) = %v", sum, !want)
		}
	}
}
