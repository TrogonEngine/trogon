package bake

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// refImporter is a contract importer, as another plugin writes one: its
// source is the GUID of another source, and it bakes that source's bytes.
type refImporter struct{}

func (refImporter) Name() string         { return "test.ref" }
func (refImporter) Version() int         { return 1 }
func (refImporter) Extensions() []string { return []string{".ref"} }
func (refImporter) Import(_ context.Context, in assets.ImportInput) error {
	g, err := assets.ParseGUID(strings.TrimSpace(string(in.Source())))
	if err != nil {
		return err
	}
	p, data, err := in.ReadSource(g)
	if err != nil {
		return err
	}
	if len(in.Settings()) != 0 {
		in.Warn("settings %s", in.Settings())
	}
	in.Emit("", &assets.Blob{Data: append([]byte(in.Path()+" -> "+p+": "), data...)})
	return nil
}

// TestAdaptedImporter: an importer written against contracts/assets runs
// in the baker, reads another source by GUID, and re-bakes when that
// source or its .meta changes.
func TestAdaptedImporter(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.wgsl": "fn a() {}\n"})
	b := openBaker(t, root, ShaderImporter{}, Adapt(refImporter{}))
	target, _ := b.GUIDOf("a.wgsl")
	writeFiles(t, root, map[string]string{"x.ref": target.String()})
	if _, err := b.Changed(context.Background(), []string{"x.ref"}); err != nil {
		t.Fatal(err)
	}
	ref, ok := b.GUIDOf("x.ref")
	if !ok {
		t.Fatal("no GUID for x.ref")
	}
	blob := func() string {
		t.Helper()
		data, err := b.Open(context.Background(), ref)
		if err != nil {
			t.Fatal(err)
		}
		_, a, err := assets.Decode(data, assets.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		return string(a.(*assets.Blob).Data)
	}
	if got := blob(); got != "x.ref -> a.wgsl: fn a() {}\n" {
		t.Fatalf("baked %q", got)
	}
	// Both the file and its .meta are dependencies.
	b.mu.Lock()
	deps := []bool{b.dependents["a.wgsl"]["x.ref"], b.dependents["a.wgsl.meta"]["x.ref"]}
	b.mu.Unlock()
	if !deps[0] || !deps[1] {
		t.Fatalf("x.ref depends on a.wgsl %v, on its .meta %v", deps[0], deps[1])
	}
	writeFiles(t, root, map[string]string{"a.wgsl": "fn b() {}\n"})
	changed, err := b.Changed(context.Background(), []string{"a.wgsl"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(changed, ref) {
		t.Fatalf("editing the source it reads did not re-bake x.ref: %v", changed)
	}
	if got := blob(); got != "x.ref -> a.wgsl: fn b() {}\n" {
		t.Fatalf("after the edit, baked %q", got)
	}
	// A failed bake, then a fix back to the last good bytes: the output
	// is reported again, so its failed reload is retried and cleared.
	writeFiles(t, root, map[string]string{"x.ref": "not a GUID"})
	if _, err := b.Changed(context.Background(), []string{"x.ref"}); err == nil {
		t.Fatal("a bad source baked")
	}
	writeFiles(t, root, map[string]string{"x.ref": target.String()})
	if changed, err = b.Changed(context.Background(), []string{"x.ref"}); err != nil || !slices.Contains(changed, ref) {
		t.Fatalf("fixing a failed source reported %v, %v", changed, err)
	}
	// A GUID no source has.
	writeFiles(t, root, map[string]string{"y.ref": assets.NewGUID().String()})
	if _, err := b.Changed(context.Background(), []string{"y.ref"}); !errors.Is(err, assets.ErrNotFound) {
		t.Fatalf("unknown GUID: %v", err)
	}
}
