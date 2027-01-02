package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/pak"
)

const childArgs = "ASSETBAKE_CHILD_ARGS"

// TestCommandChild runs the command with the arguments in the environment,
// for the tests that need it in a process of its own.
func TestCommandChild(t *testing.T) {
	var args []string
	if json.Unmarshal([]byte(os.Getenv(childArgs)), &args) != nil {
		t.Skip("child of the tests in this file")
	}
	if err := run(args, io.Discard); err != nil {
		t.Fatal(err)
	}
}

// command returns "assetbake args..." as a process.
func command(t *testing.T, args ...string) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestCommandChild$")
	cmd.Env = append(os.Environ(), childArgs+"="+string(b))
	out := new(bytes.Buffer)
	cmd.Stdout, cmd.Stderr = out, out
	return cmd, out
}

// noisy writes a texture the encoder has to work for.
func noisy(t *testing.T, path string, size int, seed uint64) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	rng := rand.New(rand.NewPCG(seed, 1))
	for y := range size {
		for x := range size {
			n := uint8(rng.Uint32() & 31)
			img.SetNRGBA(x, y, color.NRGBA{uint8(x) ^ n, uint8(y) + n, uint8(x*y>>8) ^ n, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	writeSidecar(t, path, "texture")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// cacheFiles returns the cache's manifests and objects, without the
// temporaries that a killed writer leaves.
func cacheFiles(t *testing.T, dir string) (manifests, objects []string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch {
		case strings.HasSuffix(p, ".json"):
			manifests = append(manifests, p)
		case strings.HasSuffix(p, ".g3b"):
			objects = append(objects, p)
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return manifests, objects
}

// bumped is an importer that claims another version and counts imports.
type bumped struct {
	bake.Importer
	by int
	mu *sync.Mutex
	n  *int
}

func (b bumped) Version() int { return b.Importer.Version() + b.by }
func (b bumped) Import(ctx context.Context, in *bake.ImportContext) error {
	b.mu.Lock()
	*b.n++
	b.mu.Unlock()
	return b.Importer.Import(ctx, in)
}

// bakeBumped bakes root over cache with every importer's version raised,
// and returns the pak and the number of sources imported.
func bakeBumped(t *testing.T, root, cache string, by int) ([]byte, int) {
	t.Helper()
	var mu sync.Mutex
	imports := 0
	importers := bake.DefaultImporters()
	for i, imp := range importers {
		importers[i] = bumped{imp, by, &mu, &imports}
	}
	b, err := bake.Open(bake.Config{Root: root, CacheDir: cache, Importers: importers, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	objects, err := b.Objects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	entries := make([]pak.Entry, len(objects))
	for i, o := range objects {
		entries[i] = pak.Entry{GUID: o.GUID, Data: o.Data}
	}
	var buf bytes.Buffer
	if err := pak.Write(&buf, entries); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), imports
}

// TestSharedCacheIntegrity is M6.11 on the real command, one step after
// another on one cache: two processes race on the same keys and one is
// killed, every cache entry is damaged, and the importers change version.
// After each step the pak equals a clean bake's, byte for byte. The assets
// module tests each case alone, with writers in one process.
func TestSharedCacheIntegrity(t *testing.T) {
	root := t.TempDir()
	writePakTree(t, root)
	for i := range 4 {
		noisy(t, filepath.Join(root, fmt.Sprintf("n%d.png", i)), 128, uint64(i))
	}
	out := t.TempDir()
	file := filepath.Join(out, "clean.pak")
	if err := run([]string{"pak", "-root", root, "-out", file}, io.Discard); err != nil {
		t.Fatal(err)
	}
	clean, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	same := func(step, file string) {
		t.Helper()
		b, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(b, clean) {
			t.Fatalf("%s: the pak differs from a clean bake (%v)", step, err)
		}
	}

	// The race. The kill lands anywhere from before the first write to
	// after the last; partial counts those that left the cache unfinished.
	cache := filepath.Join(t.TempDir(), "cache")
	rng := rand.New(rand.NewPCG(6, 11))
	killed, partial := 0, 0
	for round := range 12 {
		if err := os.RemoveAll(cache); err != nil {
			t.Fatal(err)
		}
		victimFile := filepath.Join(out, fmt.Sprintf("victim%d.pak", round))
		file := filepath.Join(out, fmt.Sprintf("survivor%d.pak", round))
		victim, _ := command(t, "pak", "-root", root, "-cache", cache, "-out", victimFile)
		survivor, text := command(t, "pak", "-root", root, "-cache", cache, "-out", file)
		if err := victim.Start(); err != nil {
			t.Fatal(err)
		}
		if err := survivor.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(rng.IntN(120)) * time.Millisecond)
		_ = victim.Process.Kill()
		if victim.Wait() != nil {
			killed++
			if m, _ := cacheFiles(t, cache); len(m) < 7 { // sources in the tree
				partial++
			}
		}
		if err := survivor.Wait(); err != nil {
			t.Fatalf("round %d: the survivor failed: %v\n%s", round, err, text)
		}
		same(fmt.Sprintf("round %d", round), file)
		// The killed process left no pak or a whole one.
		if _, err := os.Stat(victimFile); err == nil {
			same(fmt.Sprintf("round %d, killed", round), victimFile)
		}
	}
	if killed == 0 || partial == 0 {
		t.Fatalf("%d kills, %d in the middle of the bake: the race proves nothing", killed, partial)
	}

	manifests, objects := cacheFiles(t, cache)
	if len(manifests) < 7 || len(objects) < 7 {
		t.Fatalf("%d manifests, %d objects", len(manifests), len(objects))
	}
	for i, p := range append(manifests, objects...) {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if i%2 == 0 {
			b = b[:len(b)/2]
		} else {
			b[len(b)/2] ^= 0xff
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file = filepath.Join(out, "repaired.pak")
	if err := run([]string{"pak", "-root", root, "-cache", cache, "-out", file}, io.Discard); err != nil {
		t.Fatal(err)
	}
	same("damaged cache", file)

	if _, n := bakeBumped(t, root, cache, 0); n != 0 {
		t.Errorf("the repaired cache still misses %d sources", n)
	}
	b, n := bakeBumped(t, root, cache, 1)
	if !bytes.Equal(b, clean) {
		t.Error("new importer versions: the pak differs from a clean bake")
	}
	if n != 7 {
		t.Errorf("new importer versions baked %d sources again, want all 7", n)
	}
	t.Logf("%d kills, %d in the middle; %d manifests and %d objects damaged; %d sources baked again after the version change",
		killed, partial, len(manifests), len(objects), n)
}

// TestRebakeAfterOneTexture is M6.1's limit on the real command: in a tree
// of 48 textures of 512 pixels and one of 2048, the large one changes, and
// a new process bakes it and writes the pak within 10 s. It bakes nothing
// else.
func TestRebakeAfterOneTexture(t *testing.T) {
	if testing.Short() {
		t.Skip("bakes 49 textures")
	}
	root := t.TempDir()
	writePakTree(t, root)
	for i := range 48 {
		noisy(t, filepath.Join(root, fmt.Sprintf("n%02d.png", i)), 512, uint64(i))
	}
	large := filepath.Join(root, "large.png")
	noisy(t, large, 2048, 100)
	cache, file := t.TempDir(), filepath.Join(t.TempDir(), "game.pak")
	timed := func() time.Duration {
		t.Helper()
		cmd, out := command(t, "pak", "-root", root, "-cache", cache, "-out", file)
		start := time.Now()
		if err := cmd.Run(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return time.Since(start)
	}
	full := timed()
	before, _ := cacheFiles(t, cache)
	first, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	idle := timed()
	noisy(t, large, 2048, 101)
	again := timed()
	after, _ := cacheFiles(t, cache)
	second, err := os.ReadFile(file)
	if err != nil || bytes.Equal(first, second) {
		t.Fatalf("the pak did not change (%v)", err)
	}
	if len(after) != len(before)+1 {
		t.Errorf("%d sources baked again, want 1", len(after)-len(before))
	}
	t.Logf("full %v, nothing changed %v, one 2048 texture changed %v; pak %d bytes", full, idle, again, len(second))
	if again > 10*time.Second {
		t.Errorf("the bake after one texture took %v, over 10 s", again)
	}
}
