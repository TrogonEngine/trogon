package studio

import (
	"bytes"
	"image"
	"os"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

var half = vec{.5, .5, .5}

// familyStudio has box 1 with 2 under it, 3 under 2, and 4 and 5 alone. The
// IDs of the tests sort 4 before 1.
func familyStudio(t *testing.T) *studio {
	return cubeStudio(t, cubeAt{at: vec{-3, 0, 0}, half: half}, cubeAt{at: vec{0, 2, 0}, half: half, parent: 1}, cubeAt{at: vec{0, 2, 0}, half: half, parent: 2},
		cubeAt{half: half}, cubeAt{at: vec{3, 0, 0}, half: half})
}

// rowNames are the rows on the screen, with a dot for each level.
func rowNames(s *studio) string {
	s.paint(testSize)
	var out []string
	rows := s.treeRows()
	for i := range s.tree.hits {
		r := rows[s.tree.top+i]
		out = append(out, strings.Repeat(".", r.depth)+strings.TrimPrefix(s.nodes[r.index].name, "Box "))
	}
	return strings.Join(out, " ")
}

func wantRows(t *testing.T, s *studio, want string) {
	t.Helper()
	if got := rowNames(s); got != want {
		t.Fatalf("rows %q, want %q (%s)", got, want, s.status)
	}
}

func rowOf(t *testing.T, s *studio, id int) image.Point {
	t.Helper()
	s.paint(testSize)
	for _, b := range s.buttons {
		if b.role == "listitem" && b.field == "" && b.index < len(s.nodes) && s.nodes[b.index].id == worldtest.ID(id) {
			return image.Pt(b.bounds.Min.X+30, center(b.bounds).Y)
		}
	}
	t.Fatalf("no row of %d", id)
	return image.Point{}
}

func treeField(kind string, id int) string { return "tree/" + kind + "/" + worldtest.ID(id).String() }

// dragRow drags the row of id to pt and leaves the button down.
func dragRow(t *testing.T, s *studio, id int, pt image.Point) {
	t.Helper()
	from := rowOf(t, s, id)
	s.hit(from, testSize, false)
	s.liftRow(from.Add(image.Pt(0, 2)))
	if s.drag != nil {
		t.Fatal("a click became a drag")
	}
	s.liftRow(from.Add(image.Pt(0, 9)))
	if s.drag == nil {
		t.Fatal("no drag", s.status)
	}
	s.dragTo(pt, testSize)
	s.paint(testSize)
}

func TestHierarchyFolds(t *testing.T) {
	s := familyStudio(t)
	before := snapshotOf(t, s)
	wantRows(t, s, "4 1 .2 ..3 5")
	pressField(t, s, treeField("fold", 2), 0)
	wantRows(t, s, "4 1 .2 5")
	pressField(t, s, treeField("fold", 1), 0)
	wantRows(t, s, "4 1 5")
	// Box 3 is at 4 m: 2 m over box 2, which is 2 m over box 1.
	clickAt(s, at(s, vec{-3, 4, 0}), false)
	isCurrent(t, s, 3)
	wantRows(t, s, "4 1 .2 ..3 5")
	pressField(t, s, treeField("fold", 1), 0)
	wantRows(t, s, "4 1 5") // it stays folded while the selection is the same
	if !bytes.Equal(before, snapshotOf(t, s)) {
		t.Fatal("folding changed the scene")
	}
}

func TestHierarchyScroll(t *testing.T) {
	var cubes []cubeAt
	for i := range 60 {
		cubes = append(cubes, cubeAt{at: vec{float32(i%10) - 5, 0, float32(-i / 10)}, half: vec{.2, .2, .2}})
	}
	s := cubeStudio(t, cubes...)
	list := center(s.tree.area)
	fits := s.tree.shown
	zoom := s.view.distance
	s.scrollView(list, 1)
	s.paint(testSize)
	if s.tree.top != wheelRows || s.view.distance != zoom {
		t.Fatal("wheel", s.tree.top, s.view.distance)
	}
	for range 7 {
		s.scrollView(list, .125) // a touchpad
	}
	if s.tree.top != wheelRows+2 {
		t.Fatal("small steps", s.tree.top)
	}
	s.scrollView(list, 100)
	s.paint(testSize)
	if s.tree.top != 60-fits || s.tree.hits[fits-1].id != s.nodes[59].id {
		t.Fatal("end", s.tree.top, fits)
	}
	s.scrollView(list, -100)
	s.pick(39, false)
	s.paint(testSize)
	if !slices.ContainsFunc(s.tree.hits, func(h rowHit) bool { return h.id == s.nodes[39].id }) {
		t.Fatal("the selection is out of sight", s.tree.top)
	}
	// The bar goes to the end, and past it stays there.
	s.scrollTo(0)
	s.paint(testSize)
	i := slices.IndexFunc(s.buttons, func(b button) bool { return b.field == "tree/scroll" })
	bar := s.buttons[i]
	from := image.Pt(center(bar.bounds).X, bar.bounds.Min.Y+4)
	s.hit(from, testSize, false)
	s.dragTo(image.Pt(from.X, 799), testSize)
	if s.tree.top != 60-fits {
		t.Fatal("bar", s.tree.top)
	}
	s.release()
	if s.drag != nil {
		t.Fatal("the bar is still held")
	}
}

func TestHierarchyFind(t *testing.T) {
	s := familyStudio(t)
	treeMust(t, s.scene.Document.Edit("Name", core.SetField(worldtest.ID(3), world.NameComponentID, 1, core.TextValue(core.MustText("Oak door")))))
	s.refresh(worldtest.ID(4))
	s.redraw()
	pressField(t, s, treeField("fold", 1), 0)
	before := snapshotOf(t, s)
	s.execute(keyFind, true)
	for _, r := range "oak gd" {
		s.treeText(r)
	}
	s.execute(platform.KeyG, false) // not the Move tool
	s.execute(platform.KeyDelete, false)
	s.execute(platform.KeyBackspace, false)
	s.execute(platform.KeyBackspace, false)
	wantRows(t, s, "1 .2 ..Oak door") // the parents of a hit show, although folded
	rows := s.treeRows()
	if !rows[0].faint || !rows[1].faint || rows[2].faint {
		t.Fatal("dimmed", rows)
	}
	s.execute(platform.KeyEnter, false)
	isCurrent(t, s, 3)
	if s.tree.typing || !bytes.Equal(before, snapshotOf(t, s)) {
		t.Fatal("search changed the scene", s.status)
	}
	s.tree.query = "mesh instance" // a component
	wantRows(t, s, "4 1 .2 ..Oak door 5")
	s.tree.query = "zebra"
	wantRows(t, s, "")
	pressField(t, s, "tree/clear", 0)
	wantRows(t, s, "4 1 .2 ..Oak door 5")
	s.execute(keyFind, true)
	s.treeText('b')
	s.execute(platform.KeyEscape, false)
	if s.tree.query != "" || s.tree.typing {
		t.Fatal("Esc", s.tree.query)
	}
}

func TestHierarchyRange(t *testing.T) {
	s := familyStudio(t)
	pressField(t, s, treeField("fold", 2), 0)
	clickAt(s, rowOf(t, s, 1), false)
	s.access.shift = true
	clickAt(s, rowOf(t, s, 5), false)
	want := func(ids ...int) {
		t.Helper()
		got := s.selection()
		if len(got) != len(ids) {
			t.Fatal("selected", len(got), s.status)
		}
		for _, id := range ids {
			if !slices.Contains(got, worldtest.ID(id)) {
				t.Fatal("not selected", id)
			}
		}
	}
	want(1, 2, 5) // 3 is folded away
	clickAt(s, rowOf(t, s, 4), false)
	want(1, 4) // up, from the same start
	clickAt(s, rowOf(t, s, 2), false)
	want(1, 2)
	s.access.shift = false
	clickAt(s, rowOf(t, s, 5), true)
	want(1, 2, 5)
	clickAt(s, rowOf(t, s, 2), false) // a click on one of several
	want(2)
}

func TestHierarchyDrop(t *testing.T) {
	s := hierarchyStudio(t)
	s.paint(testSize)
	before, n := snapshotOf(t, s), steps(t, s)
	where := map[int]vec{}
	for id := 1; id <= 4; id++ {
		o, _ := s.find(worldtest.ID(id))
		where[id] = o.pose.Position
	}
	same := func(id int, parent uuid.UUID, step int) {
		t.Helper()
		o, _ := s.find(worldtest.ID(id))
		if o.parent != parent || steps(t, s) != n+step {
			t.Fatal("parent", o.parent, steps(t, s)-n, s.status)
		}
		for id, p := range where {
			checkPosition(t, s, id, p)
		}
	}
	dragRow(t, s, 4, rowOf(t, s, 2))
	if d := s.treeDrag(); d == nil || d.into != worldtest.ID(2) || d.err != nil {
		t.Fatal("target", s.status)
	}
	s.release()
	same(4, worldtest.ID(2), 1)
	s.execute(platform.KeyZ, true)
	if !bytes.Equal(before, snapshotOf(t, s)) {
		t.Fatal("undo")
	}
	n = steps(t, s)

	// To the top level.
	dragRow(t, s, 3, image.Pt(100, s.tree.area.Max.Y-4))
	s.release()
	same(3, uuid.UUID{}, 1)
	s.execute(platform.KeyZ, true)
	n, before = steps(t, s), snapshotOf(t, s)

	// Refused: under what it holds, on itself, outside, and with Esc.
	for _, to := range []image.Point{rowOf(t, s, 3), rowOf(t, s, 1), {700, 400}} {
		dragRow(t, s, 1, to)
		s.release()
	}
	dragRow(t, s, 4, rowOf(t, s, 2))
	s.execute(platform.KeyEscape, false)
	s.release()
	pressField(t, s, treeField("lock", 2), 0)
	n, before = steps(t, s), snapshotOf(t, s)
	for _, ids := range [][2]int{{4, 2}, {4, 3}, {3, 4}} {
		dragRow(t, s, ids[0], rowOf(t, s, ids[1]))
		if d := s.treeDrag(); d == nil || d.err == nil {
			t.Fatal("not refused", ids, s.status)
		}
		s.release()
		if !strings.Contains(s.status, "locked") {
			t.Fatal(s.status)
		}
	}
	if s.drag != nil || steps(t, s) != n || !bytes.Equal(before, snapshotOf(t, s)) {
		t.Fatal("a refused drop changed the scene", s.status)
	}
}

func TestHierarchyHide(t *testing.T) {
	s := familyStudio(t)
	before, n := snapshotOf(t, s), steps(t, s)
	if box, _ := s.find(worldtest.ID(2)); box.hidden {
		t.Fatal("hidden from the start")
	}
	pressField(t, s, treeField("hide", 1), 0)
	if steps(t, s) != n+1 {
		t.Fatal("steps", s.status)
	}
	for id := 1; id <= 5; id++ {
		if o, _ := s.find(worldtest.ID(id)); o.hidden != (id <= 3) || o.ownHide != (id == 1) {
			t.Fatal("hidden", id, o.hidden)
		}
	}
	s.pick(4, false)
	clickAt(s, at(s, vec{-3, 2, 0}), false) // where box 2 is
	if !s.none() {
		t.Fatal("picked a hidden object", s.current().name)
	}
	pressField(t, s, treeField("hide", 2), 0)
	if steps(t, s) != n+1 || !strings.Contains(s.status, "Box 1") {
		t.Fatal("shown under a hidden parent", s.status)
	}
	s.execute(platform.KeyZ, true)
	if o, _ := s.find(worldtest.ID(1)); o.hidden || !bytes.Equal(before, snapshotOf(t, s)) {
		t.Fatal("undo")
	}
	// On and off again uses the component that is there.
	pressField(t, s, treeField("hide", 4), 0)
	pressField(t, s, treeField("hide", 4), 0)
	if o, _ := s.find(worldtest.ID(4)); o.hidden {
		t.Fatal("still hidden")
	}
	// A game shows what the editor hides.
	pressField(t, s, treeField("hide", 1), 0)
	s.execute(keyPlay, false)
	if o, _ := s.find(worldtest.ID(1)); s.play == nil || o.hidden {
		t.Fatal("hidden in Play", s.status)
	}
	s.execute(keyPlay, false)
	if o, _ := s.find(worldtest.ID(1)); s.play != nil || !o.hidden {
		t.Fatal("shown after Play", s.status)
	}
	// The eye of one of several is for all.
	selectObjects(t, s, 4, 5)
	n = steps(t, s)
	pressField(t, s, treeField("hide", 5), 0)
	a, _ := s.find(worldtest.ID(4))
	if b, _ := s.find(worldtest.ID(5)); !a.hidden || !b.hidden || steps(t, s) != n+1 {
		t.Fatal("not both", s.status)
	}
}

func TestHierarchyLock(t *testing.T) {
	s := familyStudio(t)
	pressField(t, s, treeField("lock", 4), 0)
	pressField(t, s, treeField("lock", 1), 0)
	before, n := snapshotOf(t, s), steps(t, s)
	clickAt(s, at(s, vec{}), false)
	if !s.none() {
		t.Fatal("picked a locked object")
	}
	for _, id := range []int{4, 2} { // itself, and through its parent
		clickAt(s, rowOf(t, s, id), false) // the hierarchy still selects it
		isCurrent(t, s, id)
		s.execute(platform.KeyDelete, false)
		s.execute(platform.KeyRight, false)
		s.execute(keyDrop, false)
		if _, ok := s.gizmoFrame(testSize); ok {
			t.Fatal("handles on a locked object")
		}
	}
	if steps(t, s) != n || !bytes.Equal(before, snapshotOf(t, s)) {
		t.Fatal("a locked object changed", s.status)
	}
	// A parent cannot take a locked child with it.
	pressField(t, s, treeField("lock", 1), 0)
	pressField(t, s, treeField("lock", 3), 0)
	clickAt(s, rowOf(t, s, 1), false)
	s.execute(platform.KeyDelete, false)
	if len(s.nodes) != 5 {
		t.Fatal("deleted a locked child", s.status)
	}
	// A copy is free.
	clickAt(s, rowOf(t, s, 4), false)
	s.execute(platform.KeyD, true)
	if len(s.nodes) != 6 || s.current().locked {
		t.Fatal("copy", len(s.nodes), s.status)
	}
}

func TestHierarchyGroup(t *testing.T) {
	s := hierarchyStudio(t)
	before, n := snapshotOf(t, s), steps(t, s)
	where := map[int]vec{}
	for id := 1; id <= 4; id++ {
		o, _ := s.find(worldtest.ID(id))
		where[id] = o.pose.Position
	}
	stay := func() {
		t.Helper()
		for id, p := range where {
			checkPosition(t, s, id, p)
		}
	}
	selectObjects(t, s, 3, 2, 4) // 3 hangs from 2 and stays there
	s.execute(platform.KeyG, true)
	group := s.current()
	if group.name != "Group" || len(s.nodes) != 5 || steps(t, s) != n+1 {
		t.Fatal("group", group.name, len(s.nodes), s.status)
	}
	for id, want := range map[int]uuid.UUID{2: group.id, 3: worldtest.ID(2), 4: group.id} {
		if o, _ := s.find(worldtest.ID(id)); o.parent != want {
			t.Fatal("parent of", id)
		}
	}
	stay()
	s.access.shift = true
	s.execute(platform.KeyG, true)
	s.access.shift = false
	if len(s.nodes) != 4 || steps(t, s) != n+2 || len(s.selection()) != 2 {
		t.Fatal("ungroup", len(s.nodes), s.status)
	}
	stay()
	s.execute(platform.KeyZ, true)
	s.execute(platform.KeyZ, true)
	if !bytes.Equal(before, snapshotOf(t, s)) {
		t.Fatal("undo")
	}

	// From the menu, and refused for one that is locked.
	rightClick(s, rowOf(t, s, 4))
	menuPress(t, s, "Group")
	if s.current().name != "Group" {
		t.Fatal("menu", s.status)
	}
	rightClick(s, rowOf(t, s, 4))
	menuPress(t, s, "Move to the top level")
	if o, _ := s.find(worldtest.ID(4)); o.parent != (uuid.UUID{}) {
		t.Fatal("still in the group", s.status)
	}
	rightClick(s, rowOf(t, s, 4))
	menuPress(t, s, "Lock")
	n = steps(t, s)
	s.execute(platform.KeyG, true)
	if steps(t, s) != n || !strings.Contains(s.status, "locked") {
		t.Fatal("grouped a locked object", s.status)
	}
}

// Ctrl+G still adds a goal in 2D.
func TestHierarchyGroupFlat(t *testing.T) {
	s := familyStudio(t)
	s.execute(keyFlat, false)
	selectObjects(t, s, 4, 5)
	s.execute(platform.KeyG, true)
	if len(s.nodes) != 6 || s.current().name == "Group" {
		t.Fatal("goal", s.current().name, s.status)
	}
	s.execute(platform.KeyZ, true)
	selectObjects(t, s, 4, 5)
	_, err := s.groupObjects()
	treeMust(t, err)
}

// What a prefab places cannot be moved or locked, but it can be hidden.
func TestHierarchyPrefab(t *testing.T) {
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	treeMust(t, a.Start())
	defer func() { treeMust(t, a.Shutdown()) }()
	s := &studio{root: t.TempDir(), path: "lamps.scene"}
	treeMust(t, os.CopyFS(s.root, os.DirFS("../examples/prefabs")))
	treeMust(t, s.Init(a))
	s.paint(testSize)
	part := slices.IndexFunc(s.nodes, func(n node) bool { return s.scene.Document.IsInstance(n.id) })
	if part < 0 {
		t.Fatal("no prefab part")
	}
	id, before := s.nodes[part].id, snapshotOf(t, s)
	if err := s.hang([]uuid.UUID{id}, uuid.UUID{}); err == nil {
		t.Fatal("moved")
	}
	s.lockObjects(id, true)
	s.hideObjects(id, true)
	if n, _ := s.find(id); !n.hidden || n.locked || !bytes.Equal(before, snapshotOf(t, s)) {
		t.Fatal("marks", n.hidden, n.locked)
	}
	s.hideObjects(id, false)
	if n, _ := s.find(id); n.hidden {
		t.Fatal("still hidden")
	}
}

// Every part of a row is a button with a name, none covers another, and all
// of them fit in the smallest window.
func TestHierarchyControls(t *testing.T) {
	s := familyStudio(t)
	for _, size := range []image.Point{testSize, {960, 600}} {
		s.tree.query = "box"
		s.paint(size)
		var in []button
		for _, b := range s.buttons {
			if strings.HasPrefix(b.field, "tree/") || b.role == "listitem" && b.field == "" {
				if b.name == "" || b.bounds.Empty() || !b.bounds.In(image.Rectangle{Max: size}) {
					t.Fatal("button", b.field, b.name, b.bounds)
				}
				for _, o := range in {
					if o.bounds.Overlaps(b.bounds) {
						t.Fatal("overlap", o.name, b.name)
					}
				}
				in = append(in, b)
			}
		}
		if len(in) < 8 {
			t.Fatal("too few controls", size, len(in))
		}
	}
}

func treeMust(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Moving an object without changing the number of nodes must invalidate a
// previously computed order. Only direct matches count in the heading.
func TestHierarchyFindAfterReparent(t *testing.T) {
	s := familyStudio(t)
	treeMust(t, s.scene.Document.Edit("Name", core.SetField(worldtest.ID(3), world.NameComponentID, 1, core.TextValue(core.MustText("Lâmpada AZUL")))))
	s.refresh(worldtest.ID(4))
	s.tree.query = "LAMpada azul"
	check := func(want ...int) {
		t.Helper()
		rows, count := s.hierarchyRows()
		if count != 1 || len(rows) != len(want) {
			t.Fatalf("got %d direct matches, rows %v, want %v", count, rows, want)
		}
		for i, r := range rows {
			if s.nodes[r.index].id != worldtest.ID(want[i]) || r.depth != i || r.faint != (i != len(want)-1) {
				t.Fatalf("rows %v, want %v", rows, want)
			}
		}
	}
	check(1, 2, 3)
	st := s.store()
	child, _ := st.Lookup(worldtest.ID(3))
	st.Get(child, world.ParentComponentID).(*world.Parent).Entity = worldtest.ID(5)
	st.HierarchyChanged()
	check(5, 3)
	s.tree.query = "unrelated"
	if rows, count := s.hierarchyRows(); count != 0 || len(rows) != 0 {
		t.Fatalf("empty result: %v, count %d", rows, count)
	}
}

func TestHierarchyFindRefine(t *testing.T) {
	s := familyStudio(t)
	s.tree.query = "Box"
	if _, n := s.hierarchyRows(); n != 5 {
		t.Fatalf("initial matches %d", n)
	}
	s.tree.query += " 3"
	want, n := s.hierarchyRows()
	if n != 1 || len(want) != 3 || !want[0].faint || !want[1].faint || want[2].faint {
		t.Fatalf("narrowed to %d matches, rows %+v", n, want)
	}
	// Stepping discards the ancestor rows in place. A repaint still needs them.
	s.stepFound(1)
	isCurrent(t, s, 3)
	if rows, n := s.hierarchyRows(); n != 1 || !slices.Equal(rows, want) {
		t.Fatalf("after stepping got %d matches, rows %+v", n, rows)
	}
	for _, tc := range []struct {
		query   string
		matches int
	}{
		{"Box 30", 0}, {"Box", 5}, {"gfx.mesh", 5}, {"gfx.mesh_instance", 5}, {"  ", -1},
	} {
		s.tree.query = tc.query
		if _, n := s.hierarchyRows(); n != tc.matches {
			t.Fatalf("%q got %d matches, want %d", tc.query, n, tc.matches)
		}
	}
}

func TestHierarchyFindLabels(t *testing.T) {
	s := familyStudio(t)
	opts := DefaultSettings()
	s.scoped = &opts
	opts.Language = langEnglish
	s.tree.query = "cubo"
	if _, n := s.hierarchyRows(); n != 0 {
		t.Fatalf("matches in English %d", n)
	}
	opts.Language = langPortuguese
	if _, n := s.hierarchyRows(); n != 5 {
		t.Fatalf("matches in Portuguese %d", n)
	}
	s.nodes[0].mesh.Mesh = uuid.UUID{}
	s.nodes[0].role = map2d.Goal
	s.tree.query = "Goal"
	if _, n := s.hierarchyRows(); n != 0 {
		t.Fatalf("matches in 3D %d", n)
	}
	s.flat = true
	if _, n := s.hierarchyRows(); n != 1 {
		t.Fatalf("matches in 2D %d", n)
	}
	mesh := worldtest.ID(42)
	s.nodes[0].mesh.Mesh = mesh
	s.library = &library{sourceNames: map[uuid.UUID]string{mesh: "tree.glb"}}
	s.tree.query = "folha"
	if _, n := s.hierarchyRows(); n != 0 {
		t.Fatalf("matches before asset rename %d", n)
	}
	s.library.sourceNames[mesh] = "folha.glb"
	s.out.reports++
	if _, n := s.hierarchyRows(); n != 1 {
		t.Fatalf("matches after asset rename %d", n)
	}
}

func TestHierarchyFindDuringPlay(t *testing.T) {
	s := familyStudio(t)
	s.execute(keyPlay, false)
	if s.play == nil {
		t.Fatal(s.status)
	}
	defer s.endSim()
	defer s.execute(keyPlay, false)
	s.tree.query = "gfx.mesh_instance"
	if _, n := s.hierarchyRows(); n != 5 {
		t.Fatalf("matches at start of Play %d", n)
	}
	// The running world can change while the panel keeps the same order.
	st := s.store()
	obj, _ := st.Lookup(worldtest.ID(3))
	treeMust(t, st.Remove(obj, gfx.MeshInstanceComponentID))
	if _, n := s.hierarchyRows(); n != 4 {
		t.Fatalf("matches after removing a component in Play %d", n)
	}
}

// Exercise backspace, replacing a suffix and pasting a long Unicode query.
// A fresh search must produce the same matches and the same ancestor rows.
func TestHierarchyFindPrefixChanges(t *testing.T) {
	s := familyStudio(t)
	long := strings.Repeat("鳥", 90)
	s.nodes[s.at(worldtest.ID(2))].name = "Lâmpada"
	s.nodes[s.at(worldtest.ID(3))].name = "Lâmpada azul"
	s.nodes[s.at(worldtest.ID(4))].name = long + "azul"
	for _, q := range []string{
		"la", "lampada", "lampada azul", "lampada a", "lampada b", "lampada", "lâmp", "lãmp",
		"lâmpada", "Box 5", "Box 1", "Box", "gfx.mesh", "gfx.mesh_instance", "gfx.mesh_i", "gfx.",
		long + "verde", long + "azul", long, long + "a", long[:126], long[:129], long + "z", "鳥",
	} {
		s.tree.query = q
		rows, n := s.hierarchyRows()
		saved := s.tree.kept.find
		s.tree.kept.find = keptFind{}
		fresh, want := s.hierarchyRows()
		s.tree.kept.find = saved
		if n != want || !slices.Equal(rows, fresh) {
			t.Fatalf("query %q got %d matches %v, fresh search got %d matches %v", q, n, rows, want, fresh)
		}
	}
}
