package bake

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestCubeImporter(t *testing.T) {
	const n = 9
	var text strings.Builder
	fmt.Fprintf(&text, "TITLE \"dusk\"\nLUT_3D_SIZE %d\n", n)
	for i := range n * n * n {
		fmt.Fprintf(&text, "%g %g %g\n", float64(i/n/n)/(n-1), float64(i%n)/(n-1), .5)
	}
	run := func(src, settings string) (*gfx.ColorTable, error) {
		t.Helper()
		in := NewImportContext("looks/dusk.cube", assets.GUID{1}, []byte(src), []byte(settings), assets.DefaultLimits(), nil)
		if err := (CubeImporter{}).Import(t.Context(), in); err != nil {
			return nil, err
		}
		_, a, err := assets.Decode(in.Outputs()[0].Data, assets.DefaultLimits())
		if err != nil {
			return nil, err
		}
		return gfx.OpenColorTable(a.(*assets.Blob).Data)
	}
	c := mgl32.Vec3{.2, .4, .8}
	for settings, size := range map[string]int{"": n, `{"max_side": 5}`: 5} {
		table, err := run(text.String(), settings)
		if err != nil {
			t.Fatal(err)
		}
		if got := table.Look(c); table.Title != "dusk" || table.Size != size || got.Sub(mgl32.Vec3{.8, .2, .5}).Len() > .001 {
			t.Errorf("%q: %q, side %d, %v", settings, table.Title, table.Size, got)
		}
	}
	if _, err := run("LUT_3D_SIZE 2\n0 0 0\n", ""); !errors.Is(err, assets.ErrCorrupt) || !strings.Contains(err.Error(), "dusk.cube") {
		t.Error("a short file:", err)
	}
	if _, err := run(text.String(), `{"max_side": 1}`); !errors.Is(err, assets.ErrUnsupported) {
		t.Error("a bad setting:", err)
	}
	found := false
	for _, i := range DefaultImporters() {
		found = found || i.Name() == "cube"
	}
	if !found {
		t.Error("not among the default importers")
	}
}
