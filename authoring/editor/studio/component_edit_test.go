package studio

import (
	"bytes"
	"context"
	"image"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func fieldStudio(t *testing.T) (*studio, *core.App) {
	t.Helper()
	e, a := libraryStudio(t, map[string][]byte{"first.glb": glbtest.Cube(), "second.glb": glbtest.Grid(4),
		"mint.material": []byte(`{"schema_version":1,"base_color":[0.25,0.7,0.4,0.5]}`)})
	until(t, e, a, "reference sources", func() bool { return len(e.library.items) == 3 })
	m, err := e.library.model(t.Context(), "first.glb")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.addModel(e.scene, "First", m, vec{}); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(e.nodes, func(n node) bool { return n.mesh.Mesh != (uuid.UUID{}) })
	if i < 0 {
		t.Fatal("no mesh")
	}
	e.pick(i, false)
	e.redraw()
	e.paint(testSize)
	pressField(t, e, "inspector/more", 0)
	menuPress(t, e, "Asset sources and prop brush")
	e.paint(testSize)
	if !e.componentFields {
		t.Fatal(e.status)
	}
	return e, a
}

func fieldPoint(t *testing.T, e *studio, field string) image.Point {
	t.Helper()
	for _, b := range e.buttons {
		if b.field == field {
			return center(b.bounds)
		}
	}
	t.Fatalf("no %q in %v, %s", field, e.componentFields, e.status)
	return image.Point{}
}

func fieldSnapshot(t *testing.T, e *studio) []byte {
	t.Helper()
	b, err := e.scene.Document.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestComponentFieldGesture(t *testing.T) {
	e, _ := fieldStudio(t)
	original := fieldSnapshot(t, e)
	clean := func() {
		t.Helper()
		if !bytes.Equal(original, fieldSnapshot(t, e)) {
			t.Fatal("document changed", e.status)
		}
	}
	for _, f := range []componentField{positionX, swatch, redChannel, alphaChannel} {
		for _, mode := range []string{"escape", "blur", "resize", "release"} {
			e.paint(testSize)
			r := e.scene.Document.Revision()
			start := fieldPoint(t, e, slotID(f))
			n := e.current()
			e.hit(start, testSize, false)
			for i := range 100 {
				e.dragTo(start.Sub(image.Pt(i+1, 0)), testSize)
			}
			if after := e.current(); after.local == n.local && after.mesh == n.mesh {
				t.Fatalf("%s: missing preview %s", fieldNames[f], e.status)
			}
			clean()
			switch mode {
			case "escape":
				e.execute(platform.KeyEscape, false)
			case "blur":
				e.lostFocus()
			case "resize":
				e.paintAt(testSize, testSize.Mul(2))
			}
			e.release()
			if e.drag != nil {
				t.Fatal("capture", mode)
			}
			if mode == "release" {
				if e.scene.Document.Revision() != r+1 {
					t.Fatal("expected one edit", e.status)
				}
				if f == swatch {
					e.paint(testSize)
					for _, b := range e.buttons {
						if b.key == platform.KeyZ && b.ctrl {
							e.hit(center(b.bounds), testSize, false)
							break
						}
					}
				} else {
					e.execute(platform.KeyZ, true)
				}
			} else if e.scene.Document.Revision() != r {
				t.Fatal("cancel added an edit", mode)
			}
			if e.current().mesh != n.mesh || e.current().local != n.local {
				t.Fatal("stale preview", mode)
			}
			clean()
		}
	}
}

func TestComponentFieldKeys(t *testing.T) {
	e, _ := fieldStudio(t)
	original := fieldSnapshot(t, e)
	edit := func(f componentField, s string) {
		t.Helper()
		e.paint(testSize)
		at := fieldPoint(t, e, slotID(f))
		e.hit(at, testSize, false)
		e.release()
		for _, r := range s {
			if !e.fieldText(r) {
				t.Fatal("text missed")
			}
		}
		e.execute(platform.KeyEnter, false)
	}
	edit(positionX, "-1,25*2")
	if e.current().local[0] != -2.5 {
		t.Fatal("numeric input", e.current().local, e.status)
	}
	e.execute(platform.KeyZ, true)
	edit(swatch, "#00ff00")
	if e.current().mesh.Color != ([4]float32{0, 1, 0, 1}) {
		t.Fatal("colour input", e.current().mesh.Color, e.status)
	}
	e.execute(platform.KeyZ, true)
	edit(swatch, "#bad")
	if e.componentGesture() == nil || e.status != e.failed {
		t.Fatal("accepted invalid hex", e.status)
	}
	e.execute(platform.KeyEscape, false)
	if !bytes.Equal(original, fieldSnapshot(t, e)) {
		t.Fatal("undo")
	}
	e.execute(platform.KeyI, true)
	if e.componentFields {
		t.Fatal("shortcut did not close")
	}
	e.execute(platform.KeyI, true)
	e.paintAt(image.Pt(960, 600), image.Pt(1440, 900))
	for _, b := range e.buttons {
		if strings.HasPrefix(b.field, "component/") && !b.bounds.In(image.Rect(0, topH, 960, 600-footH)) {
			t.Fatalf("clipped %s: %v", b.field, b.bounds)
		}
	}
}

func sourceByPath(t *testing.T, e *studio, name string) browser.Item {
	t.Helper()
	for _, it := range e.library.items {
		if it.Path == name {
			return it
		}
	}
	t.Fatal(name)
	return browser.Item{}
}

func dragSource(t *testing.T, e *studio, it browser.Item, target componentField) {
	t.Helper()
	e.paint(testSize)
	start := fieldPoint(t, e, "source/"+it.ID.String())
	at := fieldPoint(t, e, slotID(target))
	e.hit(start, testSize, false)
	for i := range 100 {
		e.dragTo(start.Add(at.Sub(start).Mul(i+1).Div(100)), testSize)
	}
}

func TestComponentReferences(t *testing.T) {
	e, a := fieldStudio(t)
	old := fieldSnapshot(t, e)
	mat := sourceByPath(t, e, "mint.material")
	mesh := sourceByPath(t, e, "second.glb")
	revision := e.scene.Document.Revision()
	dragSource(t, e, mat, meshSlot)
	e.release()
	if e.status != e.failed || e.drag != nil {
		t.Fatal("wrong kind", e.status)
	}
	dragSource(t, e, mesh, meshSlot)
	e.execute(platform.KeyEscape, false)
	e.release()
	dragSource(t, e, mat, materialSlot)
	e.lostFocus()
	e.release()
	if e.scene.Document.Revision() != revision || !bytes.Equal(old, fieldSnapshot(t, e)) {
		t.Fatal("unexpected edit")
	}
	for _, f := range []componentField{meshSlot, materialSlot} {
		it, want := mat, mat.ID.UUID()
		if f == meshSlot {
			it = mesh
			want = assets.DeriveGUID(mesh.ID, assets.KindMesh, "mesh/0").UUID()
		}
		revision = e.scene.Document.Revision()
		dragSource(t, e, it, f)
		if !e.componentGesture().hover || e.scene.Document.Revision() != revision {
			t.Fatal("no preview")
		}
		e.release()
		until(t, e, a, "reference assigned", func() bool { return e.drag == nil })
		if got := meshReferences(e.current().mesh)[f-meshSlot]; got != want || e.scene.Document.Revision() != revision+1 {
			t.Fatal(got, want, e.status)
		}
		e.execute(platform.KeyZ, true)
		if !bytes.Equal(old, fieldSnapshot(t, e)) {
			t.Fatal("undo failed")
		}
	}
	// A worker result can arrive after focus changes, before the next paint.
	dragSource(t, e, mesh, meshSlot)
	e.release()
	if e.componentGesture() == nil || !e.componentGesture().loading {
		t.Fatal("not loading")
	}
	e.pick((e.selected+1)%len(e.nodes), false)
	until(t, e, a, "stale result", func() bool { return e.drag == nil })
	if !bytes.Equal(old, fieldSnapshot(t, e)) {
		t.Fatal("edited after selection changed")
	}
	fake := mesh
	fake.ID = assets.NewGUID()
	if _, err := e.library.fieldReference(context.Background(), fake, meshSlot); err == nil {
		t.Fatal("stale card accepted")
	}
}

func TestComponentFieldLimits(t *testing.T) {
	e, _ := fieldStudio(t)
	before := e.current().mesh
	st := e.store()
	id := e.current().id
	if err := e.scene.Document.Edit("HDR", core.SetField(id, gfx.MeshInstanceComponentID, 3, core.Vec4Value([4]float32{4, .125, .013, .25}))); err != nil {
		t.Fatal(err)
	}
	e.refresh(id)
	e.beginField(swatch, image.Point{}, browser.Item{}, true)
	for _, r := range "00FF00" {
		e.fieldText(r)
	}
	e.execute(platform.KeyEnter, false)
	if e.current().mesh.Color != ([4]float32{0, 4, 0, .25}) {
		t.Fatal(e.current().mesh.Color)
	}
	e.execute(platform.KeyZ, true)
	e.execute(platform.KeyZ, true)
	if e.current().mesh != before {
		t.Fatal("lost original")
	}
	obj, _ := st.Lookup(id)
	info, err := st.Add(obj, world.EditorInfoComponentID)
	if err != nil {
		t.Fatal(err)
	}
	info.(*world.EditorInfo).Locked = true
	e.beginField(positionX, image.Point{}, browser.Item{}, true)
	if e.drag != nil || !strings.Contains(e.failed, "locked") {
		t.Fatal("locked field", e.status)
	}
}

func TestComponentFieldGroup(t *testing.T) {
	e, a := fieldStudio(t)
	first := e.current().id
	m, err := e.library.model(t.Context(), "first.glb")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.addModel(e.scene, "Second", m, vec{3, 2, 1}); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(e.nodes, func(n node) bool { return n.id != first && n.mesh.Mesh != (uuid.UUID{}) })
	if i < 0 {
		t.Fatal("second mesh")
	}
	second := e.nodes[i].id
	e.pick(i, false)
	e.pick(slices.IndexFunc(e.nodes, func(n node) bool { return n.id == first }), true)
	e.paint(testSize)
	before := fieldSnapshot(t, e)
	initial := map[uuid.UUID]node{}
	for _, id := range []uuid.UUID{first, second} {
		initial[id], _ = e.find(id)
	}
	for _, f := range []componentField{redChannel, positionY, materialSlot} {
		start := fieldPoint(t, e, slotID(f))
		if f == materialSlot {
			it := sourceByPath(t, e, "mint.material")
			for _, b := range e.buttons {
				if b.field == "source/"+it.ID.String() {
					e.invokeControl(b, e.controlID(b))
					break
				}
			}
			until(t, e, a, "keyboard assignment", func() bool { return e.drag == nil })
		} else {
			e.hit(start, testSize, false)
			e.dragTo(start.Sub(image.Pt(50, 0)), testSize)
			e.release()
		}
		for _, id := range []uuid.UUID{first, second} {
			n, _ := e.find(id)
			if f == redChannel && n.mesh.Color[0] != .5 || f == positionY && (n.local[1] != initial[id].local[1]-.5 || n.pose.Position[1] != initial[id].pose.Position[1]-.5) || f == materialSlot && n.mesh.Material == (uuid.UUID{}) {
				t.Fatal(f, n.local, n.mesh, e.status)
			}
		}
		e.execute(platform.KeyZ, true)
		if !bytes.Equal(before, fieldSnapshot(t, e)) {
			t.Fatal("group undo", f)
		}
		e.paint(testSize)
	}
}

func TestComponentFieldReopen(t *testing.T) {
	e, a := fieldStudio(t)
	before := fieldSnapshot(t, e)
	for _, f := range []componentField{positionZ, greenChannel} {
		e.paint(testSize)
		at := fieldPoint(t, e, slotID(f))
		e.hit(at, testSize, false)
		e.dragTo(at.Sub(image.Pt(50, 0)), testSize)
		e.release()
	}
	dragSource(t, e, sourceByPath(t, e, "mint.material"), materialSlot)
	e.release()
	until(t, e, a, "drop", func() bool { return e.drag == nil })
	after := fieldSnapshot(t, e)
	e.execute(platform.KeyS, true)
	if e.scene.Document.Dirty() {
		t.Fatal("save", e.status)
	}
	reopened, err := screenStudio(t, e.root, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, fieldSnapshot(t, reopened)) {
		t.Fatal("different snapshot after save")
	}
	for range 3 {
		reopened.execute(platform.KeyZ, true)
	}
	if !bytes.Equal(before, fieldSnapshot(t, reopened)) {
		t.Fatal("undo after reopen", reopened.status)
	}
	for range 3 {
		reopened.execute(platform.KeyY, true)
	}
	if !bytes.Equal(after, fieldSnapshot(t, reopened)) {
		t.Fatal("redo", reopened.status)
	}
}
