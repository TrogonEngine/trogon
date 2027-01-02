package studio

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func stopAfterRemoving(t *testing.T, s *studio, numbers ...int) {
	t.Helper()
	s.execute(keyPlay, false)
	st := s.play.Store()
	for _, i := range numbers {
		obj, ok := st.Lookup(worldtest.ID(i))
		if !ok {
			t.Fatalf("missing %d", i)
		}
		if err := st.Destroy(obj); err != nil {
			t.Fatal(err)
		}
	}
	s.execute(keyPlay, false)
	if s.kept == nil {
		t.Fatal("no changes")
	}
}

func chooseRemoval(t *testing.T, s *studio, id uuid.UUID) {
	t.Helper()
	for i, c := range s.kept.list {
		if c.removed == id {
			s.kept.choose(i, true)
			if !s.kept.list[i].on {
				t.Fatalf("cannot select removal: %s", c.off)
			}
			return
		}
	}
	t.Fatalf("no removal for %s", id)
}

func TestKeepChangesRequiresExplicitRemovals(t *testing.T) {
	s := hierarchyStudio(t)
	before := docBytes(t, s)
	// 1 -> 2 -> 3. Delete the branch in Play, then select only 2.
	stopAfterRemoving(t, s, 3, 2)
	s.changesSheet()
	chooseRemoval(t, s, worldtest.ID(2))
	for _, c := range s.kept.list {
		if c.removed == worldtest.ID(3) && c.on {
			t.Fatal("choosing the parent also selected the child")
		}
	}
	s.keepChanges()
	st, _ := world.StoreOf(s.scene.Document.World())
	_, child := st.Lookup(worldtest.ID(3))
	if !child || !bytes.Equal(before, docBytes(t, s)) || s.sheet == nil || s.sheet.problem == "" {
		t.Fatalf("partial removal: child exists=%t, rows left=%d, message=%q", child, st.Len(), s.status)
	}
	chooseRemoval(t, s, worldtest.ID(3))
	s.keepChanges()
	if st.Len() != 2 || s.kept != nil || s.sheet != nil {
		t.Fatalf("full removal failed, len=%d status=%q", st.Len(), s.status)
	}
	if err := s.scene.Document.Undo(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, docBytes(t, s)) {
		t.Fatal("one undo did not restore the branch")
	}
}

func TestKeepChangesRechecksRemoval(t *testing.T) {
	s := hierarchyStudio(t)
	stopAfterRemoving(t, s, 3, 4)
	s.changesSheet()
	chooseRemoval(t, s, worldtest.ID(4))
	chooseRemoval(t, s, worldtest.ID(3))
	// A document edit arrives while the user is reviewing the deletion.
	d := s.scene.Document
	st, _ := world.StoreOf(d.World())
	if err := d.Edit("move after stop", core.SetField(worldtest.ID(4), world.TransformComponentID, 1, core.Vec3Value([3]float32{5, 2, 1}))); err != nil {
		t.Fatal(err)
	}
	before := docBytes(t, s)
	rev := d.Revision()
	s.keepChanges()
	_, exists := st.Lookup(worldtest.ID(4))
	if !exists || rev != d.Revision() || !bytes.Equal(before, docBytes(t, s)) {
		t.Fatalf("edited object exists=%t, revision %d -> %d, message=%q", exists, rev, d.Revision(), s.status)
	}
	if s.kept == nil {
		t.Fatal("review lost")
	}
	for _, c := range s.kept.list {
		if c.removed == worldtest.ID(4) && (c.on || c.off == "") {
			t.Fatal("stale removal still available")
		}
	}
	if s.sheet == nil || s.sheet.problem == "" {
		t.Fatal("missing review message")
	}
	// The unaffected row can be committed after review.
	s.keepChanges()
	if _, ok := st.Lookup(worldtest.ID(4)); !ok {
		t.Fatal("lost edited object on retry")
	}
	if _, ok := st.Lookup(worldtest.ID(3)); ok {
		t.Fatal("retry did not remove unchanged object")
	}
	if err := d.Undo(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, docBytes(t, s)) {
		t.Fatal("undo lost intervening edit")
	}
}

// Both the original and Play trees are valid. Keeping only one edited
// link must not create a cycle or leave a link into the discarded world.
func TestKeepChangesValidatesParentLinks(t *testing.T) {
	for _, spawn := range []bool{false, true} {
		name := "cycle"
		if spawn {
			name = "discarded parent"
		}
		t.Run(name, func(t *testing.T) {
			s := hierarchyStudio(t)
			id := worldtest.ID
			before := docBytes(t, s)
			s.execute(keyPlay, false)
			st := s.play.Store()
			setParent := func(child, parent uuid.UUID) {
				obj, ok := st.Lookup(child)
				if !ok {
					t.Fatal(child)
				}
				st.Get(obj, world.ParentComponentID).(*world.Parent).Entity = parent
			}
			target := id(3)
			if spawn {
				target = id(20)
				obj, err := st.Spawn(target)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := st.Add(obj, world.TransformComponentID); err != nil {
					t.Fatal(err)
				}
			} else {
				setParent(id(3), id(1))
			}
			setParent(id(2), target)
			s.execute(keyPlay, false)
			s.changesSheet()
			if s.kept == nil || len(s.kept.list) != 2 {
				t.Fatalf("changes: %+v", s.kept)
			}
			for i, c := range s.kept.list {
				if c.field != nil && c.field.Field.Entity == id(2) {
					s.kept.list[i].on = true // without what it needs
				}
			}
			s.keepChanges()
			edit, _ := world.StoreOf(s.scene.Document.World())
			parent := func(child uuid.UUID) uuid.UUID {
				obj, ok := edit.Lookup(child)
				if !ok {
					t.Fatal(child)
				}
				return edit.Get(obj, world.ParentComponentID).(*world.Parent).Entity
			}
			if !bytes.Equal(before, docBytes(t, s)) || s.sheet == nil || s.sheet.problem == "" {
				_, live := edit.Lookup(parent(id(2)))
				t.Fatalf("accepted partial tree: 2 points to 3=%t, 3 points to 2=%t, 2 has live parent=%t, message=%q", parent(id(2)) == id(3), parent(id(3)) == id(2), live, s.status)
			}
			s.kept.chooseAll("", true)
			s.keepChanges()
			if s.kept != nil || s.sheet != nil {
				t.Fatalf("complete selection failed: %q", s.status)
			}
			if spawn {
				if _, ok := edit.Lookup(parent(id(2))); !ok || parent(id(2)) == target || parent(id(2)) == id(1) {
					t.Fatal("new parent was not reminted")
				}
			} else if parent(id(2)) != id(3) || parent(id(3)) != id(1) {
				t.Fatal("expected 1 -> 3 -> 2")
			}
			if err := s.scene.Document.Undo(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, docBytes(t, s)) {
				t.Fatal("undo lost original tree")
			}
		})
	}
}

type portalTypes struct{ core.BasePlugin }

func (portalTypes) ID() string                  { return "test.portals" }
func (portalTypes) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (portalTypes) Build(a *core.App) error {
	return world.Register(a, world.Define(gfx.DefaultScenePortal()))
}

// A change that names a new object is chosen together with it.
func TestKeepChangesSelectsNamedObjects(t *testing.T) {
	root, id := t.TempDir(), worldtest.ID
	scene := fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"world.transform":{},"gfx.portal":{}}}]}`, id(1))
	if err := os.WriteFile(filepath.Join(root, "marker.scene"), []byte(scene), 0600); err != nil {
		t.Fatal(err)
	}
	copyFile(t, "../examples/minimal/scenes/marker.scene.meta", filepath.Join(root, "marker.scene.meta"))
	app := core.NewApp(store.NewPlugin(), previewTypes{}, portalTypes{})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	s := &studio{root: root, path: "marker.scene"}
	if err := s.Init(app); err != nil {
		t.Fatal(err)
	}
	s.paint(testSize)
	s.execute(keyPlay, false)
	st := s.play.Store()
	portal := func(e world.Entity) *gfx.ScenePortal { return st.Get(e, gfx.ScenePortalComponentID).(*gfx.ScenePortal) }
	for _, n := range []int{20, 21} {
		obj, err := st.Spawn(id(n))
		if err != nil {
			t.Fatal(err)
		}
		st.Add(obj, world.TransformComponentID)
		if n == 21 {
			st.Add(obj, gfx.ScenePortalComponentID)
			portal(obj).Exit = id(20)
		}
	}
	first, _ := st.Lookup(id(1))
	portal(first).Exit = id(21)
	s.notePlay(id(1), gfx.ScenePortalComponentID, 3)
	s.execute(keyPlay, false)
	if s.kept == nil || len(s.kept.list) != 3 {
		t.Fatalf("changes %+v", s.kept)
	}
	on := func() (n int) {
		for _, c := range s.kept.list {
			if c.on {
				n++
			}
		}
		return n
	}
	// The user's own change is chosen from the start, so is what it needs.
	if on() != 3 {
		t.Fatalf("chosen %d of %+v", on(), s.kept.list)
	}
	for i, c := range s.kept.list {
		if c.spawned == id(20) {
			if s.kept.choose(i, false); on() != 0 {
				t.Fatal("changes stay chosen without the object they name")
			}
		}
	}
	s.kept.choose(0, true)
	s.changesSheet()
	s.keepChanges()
	edit, _ := world.StoreOf(s.scene.Document.World())
	if s.kept != nil || edit.Len() != 3 {
		t.Fatalf("%d objects, %q", edit.Len(), s.status)
	}
	at := id(1)
	for range 2 {
		obj, _ := edit.Lookup(at)
		at = edit.Get(obj, gfx.ScenePortalComponentID).(*gfx.ScenePortal).Exit
		if _, ok := edit.Lookup(at); !ok {
			t.Fatal("a portal without its exit")
		}
	}
}

// Closing a scene asks about what the user did in Play, and forgets it with
// the scene.
func TestCloseSceneWithPlayChanges(t *testing.T) {
	s := hierarchyStudio(t)
	if err := errors.Join(project.CreateScene(s.root, "other.scene"), s.openScene("other.scene"), s.openScene("marker.scene")); err != nil {
		t.Fatal(err)
	}
	play := func() {
		t.Helper()
		selectObjects(t, s, 4)
		s.execute(keyPlay, false)
		s.execute(platform.KeyRight, false)
		s.execute(keyPlay, false)
		if s.kept == nil || s.kept.yours != 1 || s.scene.Document.Dirty() {
			t.Fatal("no change to keep", s.status)
		}
	}
	answer := func(label string) {
		t.Helper()
		if s.sheet == nil || s.sheet.name != "close" {
			t.Fatal("no question", s.status)
		}
		for _, r := range s.sheet.rows("") {
			if r.label == label {
				r.do()
				return
			}
		}
		t.Fatal("no answer ", label)
	}
	play()
	if err := s.openScene("other.scene"); err != nil {
		t.Fatal(err)
	}
	s.closeScene("marker.scene")
	answer("Review what Play changed")
	if s.sheet == nil || s.sheet.name != "changes" || s.scene.Path != "marker.scene" {
		t.Fatal(s.status)
	}
	s.closeSheet()
	s.closeScene("marker.scene")
	answer("Close without them")
	if len(s.open) != 1 || s.kept != nil {
		t.Fatal("the changes outlive their scene", s.status)
	}
	if err := s.openScene("marker.scene"); err != nil {
		t.Fatal(err)
	}
	if err := s.canKeepChanges(); err == nil || strings.Contains(err.Error(), "go back") {
		t.Fatal(err)
	}
	// Changes of another scene stay.
	play()
	s.closeScene("other.scene")
	if s.sheet != nil || len(s.open) != 1 || s.canKeepChanges() != nil {
		t.Fatal(s.canKeepChanges())
	}
	// Closing the others asks nothing and leaves it open.
	if err := errors.Join(project.CreateScene(s.root, "third.scene"), s.openScene("third.scene"), s.openScene("other.scene")); err != nil {
		t.Fatal(err)
	}
	s.closeOthers(s.scene)
	if s.sheet != nil || len(s.open) != 2 || s.kept == nil || !strings.HasPrefix(s.status, "Kept open") {
		t.Fatal("closing the others", len(s.open), s.status)
	}
	// Edits and Play changes share one question.
	if err := s.openScene("marker.scene"); err != nil {
		t.Fatal(err)
	}
	s.execute(platform.KeyN, true)
	s.closeScene("marker.scene")
	if s.sheet == nil || s.sheet.note == "" {
		t.Fatal("no word about Play")
	}
	answer("Save and close")
	if len(s.open) != 1 || s.kept != nil {
		t.Fatal(s.status)
	}
}

// What the user changed is listed, no matter how much the game changed.
func TestKeepChangesPastTheLimit(t *testing.T) {
	s := hierarchyStudio(t)
	edit, _ := world.StoreOf(s.scene.Document.World())
	last := uuid.MustParse("ffffffff-ffff-4fff-bfff-ffffffffffff")
	for i := range maxKept/2 + 100 {
		id := last
		if i > 0 {
			id = uuid.NewV4()
		}
		o, err := edit.Spawn(id)
		if err != nil {
			t.Fatal(err)
		}
		edit.Add(o, world.TransformComponentID)
	}
	edit.Touch()
	s.refresh(last)
	s.execute(keyPlay, false)
	st := s.play.Store()
	for i := range st.Len() {
		if o := st.At(i); st.ID(o) != last {
			tr := st.Get(o, world.TransformComponentID).(*world.Transform)
			tr.Position[1] -= 3
			tr.Rotation.V[0] = .5
		}
	}
	s.execute(platform.KeyRight, false)
	s.execute(keyPlay, false)
	if s.kept == nil || s.kept.yours != 1 || !s.kept.list[0].on {
		t.Fatalf("lost the user's change: %+v", s.kept)
	}
	if n := len(s.kept.list); n < maxKept || n > maxKept+100 {
		t.Fatal("bounds", n)
	}
}
