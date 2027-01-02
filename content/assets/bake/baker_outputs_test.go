package bake

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Each byte becomes a separate sub-asset named by its position.
type splitBlobImporter struct{}

func (splitBlobImporter) Name() string         { return "split-blob" }
func (splitBlobImporter) Version() int         { return 1 }
func (splitBlobImporter) Extensions() []string { return []string{".parts"} }
func (splitBlobImporter) Import(_ context.Context, in *ImportContext) error {
	for i := range in.Source {
		in.Emit(strconv.Itoa(i), &assets.Blob{Data: in.Source[i : i+1]})
	}
	in.Warn("%d parts", len(in.Source))
	return nil
}

func TestBakerOutputSnapshots(t *testing.T) {
	const name = "model.parts"
	root := t.TempDir()
	writeFiles(t, root, map[string]string{name: "abc"})
	b := openBaker(t, root, splitBlobImporter{})
	ctx := t.Context()
	first, err := b.Bake(ctx, name)
	if err != nil || first.Cached || len(first.Outputs) != 3 || len(first.Warnings) != 1 {
		t.Fatalf("first bake: %+v, %v", first, err)
	}
	edited, removed := first.Outputs[1].GUID, first.Outputs[2].GUID
	first.Outputs[1].Name = "changed by caller"
	first.Warnings[0] = "changed by caller"
	again, err := b.Bake(ctx, name)
	if err != nil || !again.Cached || len(again.Outputs) != 3 || again.Outputs[1].Name != "1" ||
		again.Outputs[1].Data != nil || !slices.Equal(again.Warnings, []string{"3 parts"}) {
		t.Fatalf("cached bake: %+v, %v", again, err)
	}

	// The fresh import and the restored manifest must each compare against
	// the previous output map, including the sub-asset that disappeared.
	want := []assets.GUID{edited, removed}
	slices.SortFunc(want, assets.GUID.Compare)
	for _, edit := range []struct {
		data    string
		wantErr error
	}{{"aX", assets.ErrNotFound}, {"abc", nil}} {
		writeFiles(t, root, map[string]string{name: edit.data})
		changed, err := b.Changed(ctx, []string{name})
		if err != nil || !slices.Equal(changed, want) {
			t.Fatalf("%q changed %v, want %v, err %v", edit.data, changed, want, err)
		}
		if _, err := b.Open(ctx, removed); !errors.Is(err, edit.wantErr) {
			t.Fatalf("opening third part after %q: %v, want %v", edit.data, err, edit.wantErr)
		}
		if changed, err := b.Changed(ctx, []string{name}); err != nil || len(changed) != 0 {
			t.Fatalf("unchanged %q reported %v, err %v", edit.data, changed, err)
		}
	}
}

// Readers of an unchanged part must be able to finish while its siblings
// are replaced. Run with -race to check that published maps stay immutable.
func TestBakerOpenDuringRebake(t *testing.T) {
	const name = "model.parts"
	root := t.TempDir()
	writeFiles(t, root, map[string]string{name: "abc"})
	b := openBaker(t, root, splitBlobImporter{})
	ctx := t.Context()
	r, err := b.Bake(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	g := r.Outputs[0].GUID
	want, err := b.Open(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{"aX", "abc", "aY", "abc"} {
		writeFiles(t, root, map[string]string{name: data})
		done := make(chan struct{})
		go func() {
			defer close(done)
			for range 16 {
				got, err := b.Open(ctx, g)
				if err != nil || !bytes.Equal(got, want) {
					t.Errorf("unchanged part during rebake: %v, matching bytes %v", err, bytes.Equal(got, want))
					return
				}
			}
		}()
		_, err := b.Changed(ctx, []string{name})
		<-done
		if err != nil {
			t.Fatal(err)
		}
	}
}

// Warm the disk cache before timing. Only Bake needs a public description
// of every output. Open reads one object and Objects reads all of them.
func BenchmarkBakerManyOutputs(b *testing.B) {
	const name = "model.parts"
	root := b.TempDir()
	if err := os.WriteFile(filepath.Join(root, name), make([]byte, 128), 0o600); err != nil {
		b.Fatal(err)
	}
	baker, err := Open(Config{Root: root, Importers: []Importer{splitBlobImporter{}}, Log: quiet})
	if err != nil {
		b.Fatal(err)
	}
	defer baker.Close()
	ctx := b.Context()
	r, err := baker.Bake(ctx, name)
	if err != nil {
		b.Fatal(err)
	}
	g := r.Outputs[64].GUID
	b.Run("Open", func(b *testing.B) {
		for b.Loop() {
			if _, err := baker.Open(ctx, g); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Objects", func(b *testing.B) {
		for b.Loop() {
			if _, err := baker.Objects(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Changed", func(b *testing.B) {
		for b.Loop() {
			if changed, err := baker.Changed(ctx, []string{name}); err != nil || len(changed) != 0 {
				b.Fatal(changed, err)
			}
		}
	})
}
