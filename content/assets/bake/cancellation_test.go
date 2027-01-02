package bake

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A decoder may observe cancellation only after emitting its last output,
// or return success without polling the context at all.
type cancelledMaterial struct {
	MaterialImporter
	cancel      context.CancelFunc
	returnError bool
}

func (imp *cancelledMaterial) Import(ctx context.Context, in *ImportContext) error {
	if err := imp.MaterialImporter.Import(ctx, in); err != nil {
		return err
	}
	file := "old.input"
	if bytes.Contains(in.Source, []byte(`"new"`)) {
		file = "new.input"
	}
	if _, err := in.ReadFile(file); err != nil {
		return err
	}
	if imp.cancel != nil {
		imp.cancel()
		if imp.returnError {
			return ctx.Err()
		}
	}
	return nil
}

func TestCancelledMaterialBake(t *testing.T) {
	for _, report := range []bool{false, true} {
		name := "returns-success"
		if report {
			name = "returns-cancelled"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			const path = "m.material"
			const source = `{"schema_version":1}`
			writeFiles(t, root, map[string]string{path: source, "old.input": "first", "new.input": "second"})
			imp := &cancelledMaterial{returnError: report}
			b := openBaker(t, root, imp)
			if _, err := b.Bake(t.Context(), path); err != nil {
				t.Fatal(err)
			}
			writeFiles(t, root, map[string]string{path: `{"schema_version":1,"name":"new"}`})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			imp.cancel = cancel
			if _, err := b.Changed(ctx, []string{path}); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled bake returned %v", err)
			}
			if !slices.Equal(b.Dependants("old.input"), []string{path}) || len(b.Dependants("new.input")) != 0 {
				t.Fatal("cancelled bake replaced live dependency edges")
			}
			manifests, err := os.ReadDir(filepath.Join(b.cfg.CacheDir, "manifests"))
			if err != nil || len(manifests) != 1 {
				t.Fatalf("manifests after cancellation: %v %v", manifests, err)
			}
			imp.cancel = nil
			result, err := b.Bake(t.Context(), path)
			if err != nil || result.Cached || !slices.Equal(b.Dependants("new.input"), []string{path}) || len(b.Dependants("old.input")) != 0 {
				t.Fatalf("retry failed: %+v, %v", result, err)
			}
		})
	}
}
