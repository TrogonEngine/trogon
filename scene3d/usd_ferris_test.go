//go:build !js

package scene3d

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestUSDFerrisMaterials(t *testing.T) {
	type match struct {
		Path, Material string
		Color          Vec3
	}
	var expected map[string][]match
	data, err := os.ReadFile("testdata/ferris.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &expected); err != nil {
		t.Fatal(err)
	}
	var loader Loader
	defer loader.Close()
	for _, purpose := range []string{"all", "preview", "full"} {
		value := purpose
		if purpose == "all" {
			value = ""
		}
		loader.SetUSDOptions(USDOptions{MaterialPurpose: value, SubdivisionLevel: 2})
		want := expected[purpose]
		if len(want) != 18 {
			t.Fatal("missing material references")
		}
		for _, ext := range []string{"usda", "usdc", "usdz"} {
			t.Run(purpose+"/"+ext, func(t *testing.T) {
				result := <-loader.Load(t.Context(), "testdata/ferris."+ext, "")
				if result.Err != nil {
					t.Fatal(result.Err)
				}
				if got := result.Model.USDMaterialPurposes; !slices.Equal(got, []string{"full", "preview"}) {
					t.Fatalf("material purposes %v", got)
				}
				check := func(model *Object, label string) {
					t.Helper()
					count := 0
					geometry := map[*Geometry]bool{}
					model.Visit(func(o *Object) {
						if o.Geometry == nil {
							return
						}
						if count >= len(want) {
							t.Fatalf("%s extra mesh", label)
						}
						w := want[count]
						if c := o.Material.Base.Vec3(); c.Sub(w.Color).Len() > .00001 {
							t.Errorf("%s mesh %d, %s got %v want %s %v", label, count, w.Path, c, w.Material, w.Color)
						}
						geometry[o.Geometry] = true
						count++
					})
					if count != len(want) || label == ext && len(geometry) != 4 {
						t.Fatal(label, count, "meshes", len(geometry), "different source meshes")
					}
					t.Logf("%s matched %d OpenUSD assignments, %d distinct meshes", label, count, len(geometry))
				}
				check(result.Model, ext)
				if ext != "usdz" {
					return
				}
				for _, format := range []string{"glb", "gltf", "usda", "usdz"} {
					var out bytes.Buffer
					if err := loader.Export(result.Model, format, &out); err != nil {
						t.Fatal(err)
					}
					reloaded, err := loader.codec(format, nil).Decode(t.Context(), out.Bytes())
					if err != nil {
						t.Fatal(err)
					}
					check(reloaded, "export "+format)
				}
			})
		}
	}
}
