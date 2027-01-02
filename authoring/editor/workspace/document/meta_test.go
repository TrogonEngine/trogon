package document

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestInspectAddedMeta(t *testing.T) {
	app, dir, original := fixture(t)
	root, err := os.OpenRoot(dir)
	must(t, err)
	defer root.Close()
	room := openRoom(t, app, dir, false)
	a, b := assets.NewGUID(), assets.NewGUID()
	side := func(id assets.GUID) []byte {
		src, err := (&bake.Meta{SchemaVersion: 1, GUID: id, Importer: "texture"}).Marshal()
		must(t, err)
		return src
	}
	left, right := side(a), side(b)
	must(t, root.WriteFile("tile.png.meta", left, 0600))
	disk := []byte(`{"schema_version":1}`)
	must(t, root.WriteFile("tile.material", disk, 0600))
	mat, err := OpenMaterialJournal(app, dir, "tile.material", assets.NewGUID().UUID(), disk, Recovery{})
	must(t, err)
	compare := func(want merge.Side, fail bool) {
		t.Helper()
		for _, pair := range [][2][]byte{{left, right}, {right, left}} {
			result, proposal, err := InspectAddedMeta(t.Context(), root, pair[0], pair[1], room, mat.Document())
			if (fail && !errors.Is(err, merge.ErrMarkers)) || (!fail && err != nil) {
				t.Fatal(err)
			}
			if proposal != want || len(result.Conflicts) != 1 || !bytes.Equal(result.Data, pair[0]) || !bytes.Equal(result.Conflicts[0].Ours, pair[0]) || !bytes.Equal(result.Conflicts[0].Theirs, pair[1]) {
				t.Fatalf("proposal %q, want %q, result %+v", proposal, want, result)
			}
			switch want {
			case merge.Ours:
				want = merge.Theirs
			case merge.Theirs:
				want = merge.Ours
			}
		}
	}
	compare("", false)
	must(t, room.SetOpaque("bind", move(0).Field.Entity, "game.door", fmt.Appendf(nil, `{"texture":"%s"}`, b)))
	compare(merge.Theirs, false)
	must(t, mat.Edit("bind", fmt.Appendf(nil, `{"schema_version":1,"textures":{"base_color":{"texture":"%s"}}}`, a)))
	compare("", false)
	must(t, room.Undo())
	compare(merge.Ours, false)
	must(t, root.WriteFile("other.scene", []byte("<<<<<<< HEAD"), 0600))
	compare("", true)
	changed := bytes.Replace(left, []byte("texture"), []byte("material"), 1)
	r, s, err := InspectAddedMeta(t.Context(), root, left, changed, room)
	must(t, err)
	if len(r.Conflicts) != 1 || s != "" {
		t.Fatal("same GUID needs no reference scan")
	}

	must(t, root.WriteFile("other.scene", fmt.Appendf(nil, `{"schema_version":1,"entities":[{"id":"%s","components":{"game.door":{"texture":"%s"}}}]}`, assets.NewGUID(), b), 0600))
	compare("", false)
	must(t, mat.Document().Undo())
	compare(merge.Theirs, false)
	for name, want := range map[string][]byte{"room.scene": original, "tile.material": disk, "tile.png.meta": left} {
		got, err := root.ReadFile(name)
		must(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("inspection wrote", name)
		}
	}
	must(t, mat.Document().Redo())
	must(t, room.Redo())
	if !room.Dirty() || !mat.Document().Dirty() {
		t.Fatal("lost live history")
	}
	must(t, mat.Document().Close())
	must(t, room.Close())
}

func TestInspectAddedMetaRevisions(t *testing.T) {
	app, dir, original := fixture(t)
	project, err := os.OpenRoot(dir)
	must(t, err)
	defer project.Close()
	room := openRoom(t, app, dir, false)
	const source = "model.glb"
	revision := func(id assets.GUID, model []byte) merge.MetaRevision {
		t.Helper()
		root, err := os.OpenRoot(t.TempDir())
		must(t, err)
		t.Cleanup(func() { root.Close() })
		must(t, root.WriteFile(source, model, 0600))
		// A revision tree is not part of the reference scan.
		must(t, root.WriteFile("ignored.scene", []byte("<<<<<<< HEAD"), 0600))
		data, err := (&bake.Meta{SchemaVersion: 1, GUID: id}).Marshal()
		must(t, err)
		return merge.MetaRevision{Root: root, Data: data}
	}
	a, b := assets.NewGUID(), assets.NewGUID()
	grid, cube := revision(a, glbtest.Grid(2)), revision(b, glbtest.Cube())
	check := func(want merge.Side) {
		t.Helper()
		for _, pair := range [][2]merge.MetaRevision{{grid, cube}, {cube, grid}} {
			r, got, err := InspectAddedMetaRevisions(t.Context(), project, source, pair[0], pair[1], room)
			must(t, err)
			if got != want || len(r.Conflicts) != 1 || !bytes.Equal(r.Data, pair[0].Data) {
				t.Fatalf("got %q want %q", got, want)
			}
			if want == merge.Theirs {
				want = merge.Ours
			} else if want == merge.Ours {
				want = merge.Theirs
			}
		}
	}
	// The project itself has no copy of the model. A stale texture ID
	// for the untextured grid cannot compete with the cube's live one.
	texture := func(id assets.GUID) assets.GUID { return assets.DeriveGUID(id, assets.KindTexture, "image/0/srgb") }
	must(t, room.SetOpaque("bind", move(0).Field.Entity, "game.door", fmt.Appendf(nil, `{"textures":["%s","%s"]}`, texture(a), texture(b))))
	check(merge.Theirs)
	mesh := assets.DeriveGUID(a, assets.KindMesh, "mesh/0")
	disk := fmt.Appendf(nil, `{"schema_version":1,"entities":[{"id":"%s","components":{"game.door":{"mesh":"%s"}}}]}`, assets.NewGUID(), mesh)
	must(t, project.WriteFile("disk.scene", disk, 0600))
	check("")
	must(t, room.Undo())
	check(merge.Ours)
	must(t, room.Redo())
	must(t, project.WriteFile("bad.scene", []byte("<<<<<<< HEAD"), 0600))
	r, got, err := InspectAddedMetaRevisions(t.Context(), project, source, grid, cube, room)
	if !errors.Is(err, merge.ErrMarkers) || got != "" || len(r.Conflicts) != 1 {
		t.Fatal(got, err)
	}
	data, err := project.ReadFile("room.scene")
	must(t, err)
	if !room.Dirty() || !bytes.Equal(data, original) {
		t.Fatal("inspection modified the document")
	}
	must(t, room.Close())
}
