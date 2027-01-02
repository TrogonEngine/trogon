package bake

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// CheckListing compares what ListOutputs says of in with what its import
// emitted. The helpers of the glTF and MaterialX tests call it, so every
// document they import is compared.
func CheckListing(t testing.TB, imp Importer, in *ImportContext) {
	t.Helper()
	again := NewImportContext(in.Path, in.GUID, in.Source, in.Settings, in.Limits, in.read)
	again.Target = in.Target
	got, err := ListOutputs(t.Context(), imp, again)
	if err != nil {
		t.Fatalf("the source imports but is not listed: %v", err)
	}
	if len(again.Outputs()) != 0 {
		t.Error("listing baked something")
	}
	var want []assets.GUID
	for _, o := range in.Outputs() {
		want = append(want, o.GUID)
		if !slices.Contains(got.Sure, o.GUID) && !slices.Contains(got.Maybe, o.GUID) {
			t.Errorf("%s %q is not listed", o.Kind, o.Name)
		}
	}
	for _, g := range got.Sure {
		if !slices.Contains(want, g) {
			t.Errorf("%s is listed but not baked", g)
		}
	}
}

// The first request for a part of a model must not bake the rest of the
// project.
func TestOpenPartBakesOnlyItsSource(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{"z.glb": string(glbtest.Cube()), "look.mtlx": `<materialx version="1.39">
		<standard_surface name="S" type="surfaceshader"/>
		<surfacematerial name="Brass" type="material"><input name="surfaceshader" type="surfaceshader" nodename="S"/></surfacematerial>
		<surfacematerial name="Steel" type="material"><input name="surfaceshader" type="surfaceshader" nodename="S"/></surfacematerial>
	</materialx>`, "a.wgsl": "fn a() {}\n"}
	for i := range 6 {
		files[fmt.Sprintf("m%d.gltf", i)] = `{"asset":{"version":"2.0"},"nodes":[{}],"materials":[{},{}]}`
	}
	writeFiles(t, root, files)
	rec := &recorder{}
	counted := DefaultImporters()
	for i, imp := range counted {
		switch imp := imp.(type) {
		case GLTFImporter:
			counted[i] = countedLister{recording{imp, rec}, imp}
		case MaterialXImporter:
			counted[i] = countedLister{recording{imp, rec}, imp}
		default:
			counted[i] = recording{imp, rec}
		}
	}
	b := openBaker(t, root, counted...)
	open := func(p string, kind assets.Kind, name string) {
		t.Helper()
		g, _ := b.GUIDOf(p)
		data, err := b.Open(t.Context(), assets.DeriveGUID(g, kind, name))
		if err != nil {
			t.Fatal(err)
		}
		if _, a, err := assets.Decode(data, assets.DefaultLimits()); err != nil || a.Kind() != kind {
			t.Fatalf("%s %s: %v, %v", p, name, a, err)
		}
	}
	open("z.glb", assets.KindMesh, "mesh/0")
	if got := rec.take(); !slices.Equal(got, []string{"z.glb"}) {
		t.Errorf("the mesh of z.glb baked %v", got)
	}
	open("look.mtlx", assets.KindMaterial, "Steel")
	if got := rec.take(); !slices.Equal(got, []string{"look.mtlx"}) {
		t.Errorf("the second material of look.mtlx baked %v", got)
	}

	// A part that comes with a change, before anything reported it.
	before, err := os.ReadFile(root + "/m3.gltf")
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, root, map[string]string{"m3.gltf": string(before[:len(before)-2]) + `,{"name":"new"}]}`})
	open("m3.gltf", assets.KindMaterial, "material/2")
	rec.take()
	if _, err := b.Open(t.Context(), assets.NewGUID()); err == nil {
		t.Error("opened an asset that no source has")
	}
}

// countedLister records the imports of an importer that can list.
type countedLister struct {
	recording
	lister
}
