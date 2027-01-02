package bake

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image/color"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// writePak bakes cfg's root and returns its outputs in one canonical
// byte string (GUID, length, data per output), which is what a pak's
// bytes depend on.
func writePak(t *testing.T, cfg Config) []byte {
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
	outs, err := b.Objects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	for _, o := range outs {
		buf.Write(o.GUID[:])
		buf.WriteString(strconv.Itoa(len(o.Data)) + "\n")
		buf.Write(o.Data)
	}
	return buf.Bytes()
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// TestObjectsMatchExport: the outputs are exactly the exported assets,
// and two clean bakes in unrelated directories give the same outputs, so
// the same pak hash (M6.11; the pak itself is checked in the assets
// package).
func TestObjectsMatchExport(t *testing.T) {
	src := t.TempDir()
	writePackTree(t, src)
	var hashes [2]string
	for i, root := range []string{filepath.Join(t.TempDir(), "one"), filepath.Join(t.TempDir(), "x", "two")} {
		copyTree(t, src, root)
		hashes[i] = sum(writePak(t, Config{Root: root, CacheDir: filepath.Join(t.TempDir(), "cache")}))
	}
	if hashes[0] != hashes[1] {
		t.Fatalf("two clean bakes give outputs %s and %s", hashes[0], hashes[1])
	}
	export := exportPack(t, Config{Root: src}, t.TempDir())
	b, err := Open(Config{Root: src, Importers: packImporters(nil), Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	outs, err := b.Objects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(outs) != len(export) {
		t.Errorf("%d outputs, export %d files", len(outs), len(export))
	}
	for i, o := range outs {
		if i > 0 && bytes.Compare(outs[i-1].GUID[:], o.GUID[:]) >= 0 {
			t.Fatal("outputs not sorted by GUID")
		}
		if data, ok := export[o.GUID.String()+".g3b"]; !ok || !bytes.Equal(data, o.Data) {
			t.Errorf("%s differs from the export", o.GUID)
		}
	}
}

// TestRacingWritersOneKey: eight bakers with their own state share one
// cache and bake the same source, so they race on one bake key: on its
// manifest and on its objects. Every one succeeds, and the cache they
// leave serves a pak identical to a clean bake.
func TestRacingWritersOneKey(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"t.png": string(pngBytes(t, 64, 64, func(x, y int) color.NRGBA { return color.NRGBA{uint8(x * 4), uint8(y * 4), 9, 255} })),
	})
	openBaker(t, root) // the .meta, once
	clean := writePak(t, Config{Root: root, CacheDir: t.TempDir(), Importers: DefaultImporters()})
	cache := t.TempDir()
	for round := range 5 {
		var wg sync.WaitGroup
		errs := make([]error, 8)
		for i := range errs {
			wg.Go(func() {
				b, err := Open(Config{Root: root, CacheDir: cache, Log: quiet})
				if err != nil {
					errs[i] = err
					return
				}
				defer b.Close()
				_, errs[i] = b.Bake(t.Context(), "t.png")
			})
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d writer %d: %v", round, i, err)
			}
		}
		if got := writePak(t, Config{Root: root, CacheDir: cache, Importers: DefaultImporters()}); !bytes.Equal(got, clean) {
			t.Fatalf("round %d: the raced cache gives another pak", round)
		}
		// Clear the cache so the next round races on writes again.
		if err := os.RemoveAll(cache); err != nil {
			t.Fatal(err)
		}
	}
}

// bumped is an importer at another version, so each round of the killed
// writer misses the cache and writes every manifest and object again.
type bumped struct {
	Importer
	v int
}

func (b bumped) Version() int { return b.v }

// TestKilledWriterChild is the child of TestKilledWriter: it bakes the
// tree in BAKE_KILL_ROOT into the cache in BAKE_KILL_CACHE over and over,
// deleting the objects first, until it is killed.
func TestKilledWriterChild(t *testing.T) {
	root, cache := os.Getenv("BAKE_KILL_ROOT"), os.Getenv("BAKE_KILL_CACHE")
	if root == "" {
		t.Skip("child of TestKilledWriter")
	}
	for i := 1; ; i++ {
		objs, _ := filepath.Glob(filepath.Join(cache, "objects", "*", "*.g3b"))
		for _, o := range objs {
			_ = os.Remove(o)
		}
		imps := packImporters(func(imp Importer) Importer { return bumped{imp, 1000 + i} })
		b, err := Open(Config{Root: root, CacheDir: cache, Importers: imps, Log: quiet})
		if err != nil {
			t.Fatal(err)
		}
		if err := b.BakeAll(context.Background()); err != nil {
			t.Fatal(err)
		}
		_ = b.Close()
		fmt.Println("round", i)
	}
}

// TestKilledWriter: a writer process killed with SIGKILL at random points
// while it writes the cache leaves torn temporaries and missing objects;
// the next bake from that cache still writes the clean pak (M6.11).
func TestKilledWriter(t *testing.T) {
	if testing.Short() {
		t.Skip("starts child processes")
	}
	src := t.TempDir()
	writePackTree(t, src)
	clean := writePak(t, Config{Root: src, CacheDir: t.TempDir()})
	cache := t.TempDir()
	rng := rand.New(rand.NewPCG(1, 2))
	for kill := range 12 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestKilledWriterChild$", "-test.v")
		cmd.Env = append(os.Environ(), "BAKE_KILL_ROOT="+src, "BAKE_KILL_CACHE="+cache)
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(20+rng.IntN(200)) * time.Millisecond)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if strings.Contains(out.String(), "FAIL") {
			t.Fatalf("child failed before the kill:\n%s", out.String())
		}
		got := writePak(t, Config{Root: src, CacheDir: cache})
		if !bytes.Equal(got, clean) {
			t.Fatalf("kill %d (%d rounds done): the pak differs from a clean bake", kill, strings.Count(out.String(), "round "))
		}
		t.Logf("kill %d after %d whole rounds", kill, strings.Count(out.String(), "round "))
	}
}

// TestRebakeOneTexture: after one texture of a project of 96 changes,
// re-baking and re-writing the pak takes at most 10 s (M6.1 proposal),
// and imports only that texture.
func TestRebakeOneTexture(t *testing.T) {
	if testing.Short() {
		t.Skip("bakes 96 textures")
	}
	root := t.TempDir()
	files := map[string]string{}
	for i := range 96 {
		files[fmt.Sprintf("tex/t%02d.png", i)] = string(pngBytes(t, 256, 256, func(x, y int) color.NRGBA {
			return color.NRGBA{uint8(x + i), uint8(y * i), uint8(x ^ y), 255}
		}))
		files[fmt.Sprintf("mat/m%02d.material", i)] = fmt.Sprintf(`{"schema_version": 1, "roughness": 0.%02d}`, i)
	}
	writeFiles(t, root, files)
	rec := &recorder{}
	imps := packImporters(func(imp Importer) Importer { return recording{imp, rec} })
	b, err := Open(Config{Root: root, Importers: imps, Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	start := time.Now()
	if _, err := b.Objects(t.Context()); err != nil {
		t.Fatal(err)
	}
	full := time.Since(start)
	rec.take()
	writeFiles(t, root, map[string]string{"tex/t42.png": string(pngBytes(t, 256, 256, func(x, y int) color.NRGBA { return color.NRGBA{1, 2, 3, 255} }))})
	start = time.Now()
	if _, err := b.Changed(t.Context(), []string{"tex/t42.png"}); err != nil {
		t.Fatal(err)
	}
	outs, err := b.Objects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	again := time.Since(start)
	size := 0
	for _, o := range outs {
		size += len(o.Data)
	}
	if got := rec.take(); len(got) != 1 || got[0] != "tex/t42.png" {
		t.Errorf("re-bake imported %q", got)
	}
	t.Logf("full bake %v; one texture changed, re-bake %v (%d bytes of outputs; writing the pak is a copy)", full, again, size)
	if again > 10*time.Second {
		t.Errorf("re-bake took %v, over 10 s", again)
	}
}
