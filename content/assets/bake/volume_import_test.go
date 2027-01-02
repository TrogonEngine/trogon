package bake

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestVDBImporter(t *testing.T) {
	half, err := os.ReadFile("vdb/testdata/half_0003.vdb")
	if err != nil {
		t.Fatal(err)
	}
	float, err := os.ReadFile("vdb/testdata/float_0003.vdb")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"fx/fire_0010.vdb": float, "fx/fire_0011.vdb": half}
	run := func(name, settings string, limit int64) (*gfx.VolumeClip, []byte, error) {
		t.Helper()
		lim := assets.DefaultLimits()
		if limit > 0 {
			lim.MaxFileBytes = limit
		}
		in := NewImportContext(name, assets.GUID{1}, half, []byte(settings), lim, func(p string) ([]byte, error) {
			if b, ok := files[p]; ok {
				return b, nil
			}
			return nil, assets.ErrNotFound
		})
		if err := (VDBImporter{}).Import(t.Context(), in); err != nil {
			if len(in.Outputs()) != 0 {
				t.Fatal("output of a failed import")
			}
			return nil, nil, err
		}
		if len(in.Outputs()) == 0 {
			return nil, nil, nil
		}
		_, a, err := assets.Decode(in.Outputs()[0].Data, lim)
		if err != nil {
			t.Fatal(err)
		}
		c, err := gfx.OpenVolumeClip(a.(*assets.Blob).Data)
		if err != nil {
			t.Fatal(err)
		}
		if n := c.Frames() - 1; len(in.Deps()) != n {
			t.Fatal("dependencies", in.Deps())
		}
		return c, in.Outputs()[0].Data, nil
	}
	one, data, err := run("fx/fire_0009.vdb", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, again, _ := run("fx/fire_0009.vdb", "", 0); !bytes.Equal(data, again) {
		t.Fatal("two bakes differ")
	}
	three, _, err := run("fx/fire_0009.vdb", `{"frames":3,"fps":12,"up":"z"}`, 0)
	if err != nil || three.Frames() != 3 || three.Rate() != 12 {
		t.Fatal(three, err)
	}
	still, err := one.Frame(0, nil)
	if err != nil {
		t.Fatal(err)
	}
	turned, err := three.Frame(2, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The Z of this file points up, and turns into Y.
	// The file's voxels go from 1 to 8 in X and Y and from 1 to 7 in Z.
	if still.Temperature < 1 || still.Emission <= 0 || still.Density <= 0 {
		t.Fatalf("%+v", still)
	}
	if h := turned.Min; h[1] < -.01 || h[1] > .3 || still.Min[2] != h[1] || h[2] > -1.7 {
		t.Fatal(turned.Min, turned.Max, still.Min)
	}
	if none, _, err := run("fx/fire_0009.vdb", `{"frames":0}`, 0); none != nil || err != nil {
		t.Fatal(none, err)
	}
	for _, c := range []struct{ name, settings, says string }{
		{"fx/fire_0009.vdb", `{"frames":4}`, "fire_0012"},
		{"fx/fire.vdb", `{"frames":2}`, "number"},
		{"fx/fire_0009.vdb", `{"up":"x"}`, "up"},
		{"fx/fire_0009.vdb", `{"density":"smoke"}`, "smoke"},
		{"fx/fire_0009.vdb", `{"density":"velocity"}`, "Tree_vec3s"},
		{"fx/fire_0009.vdb", `{"max_side":2}`, "max_side"},
		{"fx/fire_0009.vdb", `{"typo":2}`, "typo"},
	} {
		if _, _, err := run(c.name, c.settings, 0); err == nil || !strings.Contains(fmt.Sprint(err), c.says) && !(c.says == "fire_0012" && errors.Is(err, assets.ErrNotFound)) {
			t.Errorf("%s: %v", c.settings, err)
		}
	}
	if _, _, err := run("fx/fire_0009.vdb", "", 4096); !errors.Is(err, assets.ErrLimit) {
		t.Error(err)
	}
}

// A folder with a sequence bakes to one clip.
func TestBakeVDBSequence(t *testing.T) {
	dir := t.TempDir()
	src, err := os.ReadFile("vdb/testdata/half_0003.vdb")
	if err != nil {
		t.Fatal(err)
	}
	open := func() *Baker {
		b, err := Open(Config{Root: dir, CacheDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for i := range 3 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("fire_%d.vdb", i+1)), src, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	open().Close() // writes the .meta files
	for i, settings := range []string{`{"frames":3}`, `{"frames":0}`, `{"frames":0}`} {
		name := fmt.Sprintf("fire_%d.vdb", i+1)
		if err := os.WriteFile(filepath.Join(dir, name+MetaExt), []byte(metaWith(t, dir, name, settings)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b := open()
	defer b.Close()
	if err := b.BakeAll(t.Context()); err != nil || len(b.Problems()) != 0 {
		t.Fatal(err, b.Problems())
	}
	id, _ := b.GUIDOf("fire_1.vdb")
	data, err := b.Open(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	_, a, err := assets.Decode(data, assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if c, err := gfx.OpenVolumeClip(a.(*assets.Blob).Data); err != nil || c.Frames() != 3 {
		t.Fatal(c, err)
	}
}
