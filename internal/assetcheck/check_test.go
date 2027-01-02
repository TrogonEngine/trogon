package assetcheck

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func put(t *testing.T, root, name, value string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func meta(id assets.GUID) string {
	return fmt.Sprintf(`{"schema_version":1,"guid":"%s"}`, id)
}

func level(field string, id assets.GUID) string {
	return fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"gfx.mesh_instance":{"%s":"%s"},"world.name":{"text":"%s"}}}]}`, assets.NewGUID(), field, id, assets.NewGUID())
}

func clean(t *testing.T, root string) {
	t.Helper()
	if problems, err := Check(root); err != nil || len(problems) != 0 {
		t.Fatalf("%v %v", problems, err)
	}
}

func TestMoveAndBrokenReferences(t *testing.T) {
	root := t.TempDir()
	texture, material := assets.NewGUID(), assets.NewGUID()
	put(t, root, "rock.png", "pixels")
	put(t, root, "rock.png.meta", meta(texture))
	put(t, root, "stone.material", fmt.Sprintf(`{"schema_version":1,"textures":{"base_color":{"texture":"%s"}}}`, texture))
	put(t, root, "stone.material.meta", meta(material))
	put(t, root, "level.scene", level("material", material))
	clean(t, root)
	for _, suffix := range []string{"", ".meta"} {
		if err := os.Rename(filepath.Join(root, "rock.png"+suffix), filepath.Join(root, "moved.png"+suffix)); err != nil {
			t.Fatal(err)
		}
	}
	clean(t, root)
	put(t, root, "copy.png", "copy")
	put(t, root, "copy.png.meta", meta(texture))
	put(t, root, "orphan.png.meta", meta(assets.NewGUID()))
	put(t, root, "Rock.txt", "")
	put(t, root, "rock.txt", "")
	put(t, root, "missing.scene", level("mesh", assets.NewGUID()))
	read := func() map[string]string {
		before := map[string]string{}
		files, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			b, err := os.ReadFile(filepath.Join(root, f.Name()))
			if err != nil {
				t.Fatal(err)
			}
			before[f.Name()] = string(b)
		}
		return before
	}
	before := read()
	ps, err := Check(root)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Check(root); err != nil || !reflect.DeepEqual(ps, again) || !reflect.DeepEqual(before, read()) {
		t.Fatal("changed diagnostics or source bytes", err)
	}
	for file, reason := range map[string]string{
		"moved.png.meta": "duplicate GUID", "rock.txt": "only in case", "orphan.png.meta": "orphaned",
		"missing.scene": "mesh refers to missing asset", "stone.material": "ambiguous asset",
		"level.scene": "depends on invalid stone.material",
	} {
		found := false
		for _, p := range ps {
			if p.Path == file && strings.Contains(p.Msg, reason) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s missing %s: %v", file, reason, ps)
		}
	}
}

func TestPlanFollowsCyclicSceneLinksOnce(t *testing.T) {
	root := t.TempDir()
	a, b := assets.NewGUID(), assets.NewGUID()
	for _, scene := range []struct {
		name     string
		id, link assets.GUID
	}{
		{"a.scene", a, b},
		{"b.scene", b, a},
		{"outside.scene", assets.NewGUID(), a},
	} {
		put(t, root, scene.name+".meta", meta(scene.id))
		put(t, root, scene.name, fmt.Sprintf(`{"schema_version":1,"entities":[],"links":{"%s":"%s"}}`, assets.NewGUID(), scene.link))
	}
	sel, problems, err := Plan(root, nil, []string{"b.scene"})
	if err != nil || len(problems) != 0 || !reflect.DeepEqual(sel.Sources, []string{"a.scene", "b.scene"}) {
		t.Fatal(sel, problems, err)
	}
	if !reflect.DeepEqual(sel.Required, map[string][]assets.GUID{"a.scene": {a}, "b.scene": {b}}) {
		t.Fatal(sel.Required)
	}
}

func TestSubassetsAndPrefabOverrides(t *testing.T) {
	root := t.TempDir()
	model := assets.NewGUID()
	src := glbtest.Cube()
	put(t, root, "cube.glb", string(src))
	put(t, root, "cube.glb.meta", meta(model))
	in := bake.NewImportContext("cube.glb", model, src, nil, assets.DefaultLimits(), nil)
	if err := (bake.GLTFImporter{}).Import(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	var mesh assets.GUID
	for _, o := range in.Outputs() {
		if strings.HasPrefix(o.Name, "mesh/") {
			mesh = o.GUID
		}
	}
	if mesh.IsZero() {
		t.Fatal("no imported mesh")
	}
	put(t, root, "model.scene", level("mesh", mesh))
	clean(t, root)
	prefab, missing, added := assets.NewGUID(), assets.NewGUID(), assets.NewGUID()
	put(t, root, "override.scene", fmt.Sprintf(`{"schema_version":1,"entities":[],"instances":[{"id":"%s","prefab":"%s","added":[{"id":"%s","components":{"gfx.mesh_instance":{"material":"%s"}}}],"overrides":[{"entity":"%s","component":"gfx.mesh_instance","field":"mesh","value":"%s"}]}]}`, assets.NewGUID(), prefab, assets.NewGUID(), added, assets.NewGUID(), missing))
	ps, err := Check(root)
	if err != nil || len(ps) != 3 {
		t.Fatal(ps, err)
	}
	for _, id := range []assets.GUID{prefab, missing, added} {
		if !strings.Contains(fmt.Sprint(ps), id.String()) {
			t.Error("missing diagnostic", id, ps)
		}
	}
}

// Every material of a MaterialX document is an asset, not only the first.
func TestMaterialXMaterials(t *testing.T) {
	const src = `<materialx version="1.39">
  <standard_surface name="S1" type="surfaceshader"/>
  <surfacematerial name="Brass" type="material"><input name="surfaceshader" type="surfaceshader" nodename="S1"/></surfacematerial>
  <standard_surface name="S2" type="surfaceshader"/>
  <surfacematerial name="Steel" type="material"><input name="surfaceshader" type="surfaceshader" nodename="S2"/></surfacematerial>
</materialx>`
	root := t.TempDir()
	document := assets.NewGUID()
	put(t, root, "metals.mtlx", src)
	put(t, root, "metals.mtlx.meta", meta(document))
	in := bake.NewImportContext("metals.mtlx", document, []byte(src), nil, assets.DefaultLimits(), nil)
	if err := (bake.MaterialXImporter{}).Import(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	out := in.Outputs()
	if len(out) != 2 || out[0].GUID != document {
		t.Fatalf("expected two materials, got %+v", out)
	}
	put(t, root, "level.scene", level("material", out[1].GUID))
	put(t, root, "level.scene.meta", meta(assets.NewGUID()))
	clean(t, root)
	sel, problems, err := Plan(root, nil, []string{"level.scene"})
	if err != nil || len(problems) != 0 || !reflect.DeepEqual(sel.Sources, []string{"level.scene", "metals.mtlx"}) {
		t.Fatal(sel, problems, err)
	}
	missing := assets.NewGUID()
	put(t, root, "level.scene", level("material", missing))
	if problems, err := Check(root); err != nil || len(problems) != 1 || !strings.Contains(problems[0].Msg, missing.String()) {
		t.Fatal(problems, err)
	}
}

// The check needs the names of a model's parts and nothing of their content.
// It must not decode the image, which is as slow as a bake; the bake itself
// reports a damaged one.
func TestModelIsNotBaked(t *testing.T) {
	root := t.TempDir()
	model := assets.NewGUID()
	put(t, root, "sign.gltf", `{"asset":{"version":"2.0"},"nodes":[{}],"images":[{"uri":"data:image/png;base64,AAAA"}],"textures":[{"source":0}],
		"materials":[{"pbrMetallicRoughness":{"baseColorTexture":{"index":0}}}]}`)
	put(t, root, "sign.gltf.meta", meta(model))
	put(t, root, "level.scene", level("material", assets.DeriveGUID(model, assets.KindMaterial, "material/0")))
	put(t, root, "wall.material", fmt.Sprintf(`{"schema_version":1,"textures":{"base_color":{"texture":"%s"}}}`,
		assets.DeriveGUID(model, assets.KindTexture, "image/0/srgb")))
	put(t, root, "wall.material.meta", meta(assets.NewGUID()))
	clean(t, root)
	put(t, root, "sign.gltf", `{"asset":{"version":"2.0"},"nodes":[{"mesh":4}]}`)
	if ps, err := Check(root); err != nil || !strings.Contains(fmt.Sprint(ps), "node 0 uses mesh 4 of 0") {
		t.Fatal("damaged document:", ps, err)
	}
}

// Which textures a MaterialX material bakes depends on its images, so a
// reference to one takes a real import.
func TestMaterialXTextures(t *testing.T) {
	root := t.TempDir()
	document := assets.NewGUID()
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	put(t, root, "wall.png", img.String())
	put(t, root, "wall.png.meta", meta(assets.NewGUID()))
	put(t, root, "wall.mtlx", `<materialx version="1.39">
  <image name="I" type="color3"><input name="file" type="filename" value="wall.png"/></image>
  <standard_surface name="S" type="surfaceshader"><input name="base_color" type="color3" nodename="I"/></standard_surface>
  <surfacematerial name="Wall" type="material"><input name="surfaceshader" type="surfaceshader" nodename="S"/></surfacematerial>
</materialx>`)
	put(t, root, "wall.mtlx.meta", meta(document))
	put(t, root, "copy.material.meta", meta(assets.NewGUID()))
	for slot, found := range map[string]bool{"base_color": true, "normal": false} {
		g := assets.DeriveGUID(document, assets.KindTexture, "Wall/"+slot)
		put(t, root, "copy.material", fmt.Sprintf(`{"schema_version":1,"textures":{"base_color":{"texture":"%s"}}}`, g))
		ps, err := Check(root)
		if err != nil || (len(ps) == 0) != found {
			t.Errorf("%s: %v %v", slot, ps, err)
		}
	}
}

func TestCaseCollisionReachesScene(t *testing.T) {
	root := t.TempDir()
	material := assets.NewGUID()
	for _, dir := range []string{"Rock", "rock"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); os.IsExist(err) {
			t.Skip("case-insensitive filesystem")
		} else if err != nil {
			t.Fatal(err)
		}
	}
	put(t, root, "Rock/a.material", `{"schema_version":1}`)
	put(t, root, "Rock/a.material.meta", meta(material))
	put(t, root, "rock/b.txt", "")
	put(t, root, "level.scene", level("material", material))
	problems, err := Check(root)
	if err != nil || !strings.Contains(fmt.Sprint(problems), "level.scene") || !strings.Contains(fmt.Sprint(problems), "only in case") {
		t.Fatal(problems, err)
	}
}
