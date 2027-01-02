package bake

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// meeting is an importer whose first imports wait until n of them run at once.
type meeting struct {
	Importer
	n        int
	mu       *sync.Mutex
	inside   *int
	together chan struct{}
}

func (m meeting) Import(ctx context.Context, in *ImportContext) error {
	m.mu.Lock()
	*m.inside++
	if *m.inside == m.n {
		close(m.together)
	}
	m.mu.Unlock()
	select {
	case <-m.together:
		return m.Importer.Import(ctx, in)
	case <-time.After(10 * time.Second):
		return fmt.Errorf("%s was baked alone", in.Path)
	}
}

func TestBakeAllBakesSourcesTogether(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(3))
	bakes := map[string]func(b *Baker) error{
		"BakeAll": func(b *Baker) error { return b.BakeAll(t.Context()) },
		"BakePaths": func(b *Baker) error {
			return b.BakePaths(t.Context(), []string{"a.wgsl", "b.wgsl", "c.wgsl"})
		},
	}
	for name, bake := range bakes {
		root := t.TempDir()
		writeFiles(t, root, map[string]string{"a.wgsl": "fn a() {}\n", "b.wgsl": "fn b() {}\n", "c.wgsl": "fn c() {}\n"})
		b := openBaker(t, root, meeting{ShaderImporter{}, 3, new(sync.Mutex), new(int), make(chan struct{})})
		if err := bake(b); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Errors come in source order, however the bakes end.
func TestBakeAllErrorOrder(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{}
	for i := range 12 {
		files[fmt.Sprintf("m%02d.material", i)] = `{"schema_version":1,"roughness":"no"}`
	}
	writeFiles(t, root, files)
	b := openBaker(t, root)
	err := b.BakeAll(t.Context())
	if err == nil {
		t.Fatal("bad materials baked")
	}
	last := -1
	for i := range 12 {
		at := strings.Index(err.Error(), fmt.Sprintf("m%02d.material", i))
		if at <= last {
			t.Fatalf("m%02d.material at %d, after %d:\n%v", i, at, last, err)
		}
		last = at
	}
	if err := b.BakePaths(t.Context(), []string{"none.material"}); err == nil || !strings.Contains(err.Error(), "none.material") {
		t.Errorf("a source that is not there: %v", err)
	}
}

// Two sources that bake one GUID are a problem. The first path keeps it,
// whichever is baked first, so an export does not depend on timing.
func TestSharedOutputGoesToFirstPath(t *testing.T) {
	root := t.TempDir()
	whole := assets.NewGUID()
	part := assets.DeriveGUID(whole, assets.KindBlob, "0")
	meta := func(g assets.GUID) string { return fmt.Sprintf(`{"schema_version":1,"guid":"%s"}`, g) }
	writeFiles(t, root, map[string]string{"a.parts": "a", "a.parts.meta": meta(whole), "b.raw": "b", "b.raw.meta": meta(part)})
	for _, order := range [][]string{{"a.parts", "b.raw"}, {"b.raw", "a.parts"}} {
		b := openBaker(t, root, splitBlobImporter{}, RawImporter{Exts: []string{".raw"}})
		for _, p := range order {
			if _, err := b.Bake(t.Context(), p); err != nil {
				t.Fatal(err)
			}
		}
		if ps := b.Problems(); len(ps) != 1 || ps[0].Path != "b.raw" || !strings.Contains(ps[0].Msg, "a.parts") {
			t.Errorf("%v: problems %v", order, ps)
		}
		objects, err := b.Objects(t.Context())
		if err != nil || len(objects) != 1 {
			t.Fatalf("%v: %d objects, %v", order, len(objects), err)
		}
		if _, a, err := assets.Decode(objects[0].Data, assets.DefaultLimits()); err != nil || string(a.(*assets.Blob).Data) != "a" {
			t.Errorf("%v: %v, %v", order, a, err)
		}
	}
}
