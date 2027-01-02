package document

import (
	"bytes"
	"fmt"
	"os"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestInspectAddedMetaSubassets(t *testing.T) {
	app, dir, original := fixture(t)
	root, err := os.OpenRoot(dir)
	must(t, err)
	defer root.Close()
	room := openRoom(t, app, dir, false)
	const source = "assets/cube.glb"
	must(t, root.Mkdir("assets", 0755))
	cube := glbtest.Cube()
	must(t, root.WriteFile(source, cube, 0600))
	// Neither branch's sidecar has to be the current working copy.
	markers := []byte("<<<<<<< ours\n=======\n>>>>>>> theirs\n")
	must(t, root.WriteFile(source+".meta", markers, 0600))
	a, b := assets.NewGUID(), assets.NewGUID()
	left, err := (&bake.Meta{SchemaVersion: 1, Importer: "gltf", GUID: a}).Marshal()
	must(t, err)
	right, err := (&bake.Meta{SchemaVersion: 1, GUID: b, Settings: []byte(`{"scale":0.75}`)}).Marshal()
	must(t, err)
	disk := []byte(`{"schema_version":1}`)
	must(t, root.WriteFile("coat.material", disk, 0600))
	mat, err := OpenMaterialJournal(app, dir, "coat.material", assets.NewGUID().UUID(), disk, Recovery{})
	must(t, err)
	check := func(want merge.Side) {
		t.Helper()
		for _, pair := range [][2][]byte{{left, right}, {right, left}} {
			result, got, err := InspectAddedMetaAt(t.Context(), root, source, pair[0], pair[1], room, mat.Document())
			must(t, err)
			if got != want || len(result.Conflicts) != 1 || !bytes.Equal(result.Data, pair[0]) || !bytes.Equal(result.Conflicts[0].Theirs, pair[1]) {
				t.Fatalf("got %q want %q: %+v", got, want, result)
			}
			switch want {
			case merge.Ours:
				want = merge.Theirs
			case merge.Theirs:
				want = merge.Ours
			}
		}
	}
	mesh := assets.DeriveGUID(a, assets.KindMesh, "mesh/0")
	texture := assets.DeriveGUID(b, assets.KindTexture, "image/0/srgb")
	material := assets.DeriveGUID(a, assets.KindMaterial, "material/0")
	// A valid derived ID for a slot the model never emits is not a hit.
	missing := assets.DeriveGUID(b, assets.KindMesh, "mesh/1")
	must(t, room.SetOpaque("unused", move(0).Field.Entity, "game.door", fmt.Appendf(nil, `{"meshes":["%s"]}`, missing)))
	check("")
	must(t, room.SetOpaque("mesh", move(0).Field.Entity, "game.door", fmt.Appendf(nil, `{"meshes":["%s","%s"]}`, mesh, missing)))
	check(merge.Ours)
	must(t, mat.Edit("image", fmt.Appendf(nil, `{"schema_version":1,"textures":{"base_color":{"texture":"%s"}}}`, texture)))
	check("")
	must(t, room.Undo())
	check(merge.Theirs)
	writePrefab := func(id assets.GUID) {
		t.Helper()
		must(t, root.WriteFile("other.prefab", fmt.Appendf(nil, `{"schema_version":1,"entities":[],"instances":[{"id":"%s","prefab":"%s","overrides":[{"entity":"%s","component":"gfx.mesh_instance","field":"material","value":"%s"}]}]}`, assets.NewGUID(), assets.NewGUID(), assets.NewGUID(), id), 0600))
	}
	writePrefab(material)
	check("")
	must(t, mat.Document().Undo())
	check(merge.Ours)
	writePrefab(b)
	check(merge.Theirs)
	must(t, room.Redo())
	check("") // a derived reference on one side and a direct one on the other
	if r, side, err := InspectAddedMeta(t.Context(), root, left, right, room); err == nil || side != "" || len(r.Conflicts) != 1 {
		t.Fatal("pathless inspection guessed a model owner", side, err)
	}
	for name, want := range map[string][]byte{"room.scene": original, "coat.material": disk, source: cube, source + ".meta": markers} {
		got, err := root.ReadFile(name)
		must(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("inspection wrote", name)
		}
	}
	must(t, mat.Document().Redo())
	if !room.Dirty() || !mat.Document().Dirty() {
		t.Fatal("lost edit history")
	}
	must(t, mat.Document().Close())
	must(t, room.Close())
}
