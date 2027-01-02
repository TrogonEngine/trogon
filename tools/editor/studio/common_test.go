package studio

import (
	"errors"
	"image"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func part[T any](t *testing.T, s *studio, id uuid.UUID) T {
	t.Helper()
	obj, ok := s.store().Lookup(id)
	if !ok {
		t.Fatal("the object is gone")
	}
	for i := range s.store().Types().Len() {
		if c, ok := s.store().Get(obj, s.store().Types().At(i).ID()).(T); ok {
			return c
		}
	}
	t.Fatalf("no such component, %s", s.status)
	panic("")
}

func undoOnce(t *testing.T, s *studio) {
	t.Helper()
	s.execute(platform.KeyZ, true)
	s.paint(testSize)
}

func TestSolidAndFalling(t *testing.T) {
	s := partStudio(t)
	addObject(t, s, "Floor")
	floor := s.current().id
	s.runByID("object.solid")
	if c := part[*physics.Collider](t, s, floor); c.Shape != physics.ShapeBox || c.HalfExtents[1] <= 0 || c.HalfExtents[0] < .9 {
		t.Fatal(*c, s.status)
	}
	addObject(t, s, "Sphere")
	ball := s.current().id
	n := s.scene.Document.Revision()
	s.runByID("object.fall")
	if c := part[*physics.Collider](t, s, ball); c.Shape != physics.ShapeSphere || c.Radius != 1 {
		t.Fatal(*c)
	}
	part[*physics.RigidBody](t, s, ball)
	undoOnce(t, s)
	obj, _ := s.store().Lookup(ball)
	if s.store().Has(obj, physics.ColliderComponentID) || s.store().Has(obj, physics.RigidBodyComponentID) || s.scene.Document.Revision() == n {
		t.Fatal("one undo must take both away")
	}
	s.runByID("object.fall")
	if err := s.scene.Document.Edit("up", moveTo(ball, vec{0, 3, 0})...); err != nil {
		t.Fatal(err)
	}
	s.refresh(ball)
	s.execute(keyPlay, false)
	if s.play == nil {
		t.Fatal(s.status)
	}
	s.advance(120)
	at, _ := s.find(ball)
	if at.pose.Position[1] < .4 || at.pose.Position[1] > .6 {
		t.Fatal("the ball must lie on the floor", at.pose.Position, s.status)
	}
	s.execute(keyPlay, false)
	s.endSim()
	if at, _ = s.find(ball); at.pose.Position[1] != 3 || s.sim != nil {
		t.Fatal("Play changed the scene", at.pose.Position)
	}
}

func TestPlayer3D(t *testing.T) {
	s := partStudio(t)
	addObject(t, s, "Floor")
	floor := s.current().id
	addObject(t, s, "Player")
	id := s.current().id
	part[*physics.CharacterBody](t, s, id)
	part[*physics.Collider](t, s, floor)
	if s.hasPlayer3D(); !strings.Contains(s.status, "solid") {
		t.Fatal(s.status)
	}
	view := s.view
	s.execute(keyPlay, false)
	s.advance(30)
	from, _ := s.find(id)
	if !s.walking() || !s.walkKey(platform.KeyW, false) {
		t.Fatal("the player does not take the keys", s.status)
	}
	s.advance(30)
	s.walkRelease(platform.KeyW)
	to, _ := s.find(id)
	by := to.pose.Position.Sub(from.pose.Position)
	ahead := s.view.forward()
	if by.Len() < 1 || by.Dot(vec{ahead[0], 0, ahead[2]}) < .9*by.Len() || to.pose.Position[1] < -.05 {
		t.Fatal("W must walk ahead on the floor", by, to.pose.Position)
	}
	if eye := s.view.farEye(); eye.Sub(to.pose.Position).Len() > 2 {
		t.Fatal("the view must be at the eyes", eye, to.pose.Position)
	}
	s.walkKey(platform.KeySpace, false)
	s.advance(10)
	s.walkRelease(platform.KeySpace)
	if up, _ := s.find(id); up.pose.Position[1] < .2 {
		t.Fatal("Space must jump", up.pose.Position)
	}
	s.walkKey(platform.KeyTab, false)
	if s.walking() || s.walkKey(platform.KeyW, false) {
		t.Fatal("Tab must let go")
	}
	s.execute(keyPlay, false)
	s.endSim()
	if s.view.focus != view.focus || s.view.yaw != view.yaw {
		t.Fatal("the view must come back")
	}
	if _, err := s.addPlayer3D(nil); err == nil {
		t.Fatal("two players")
	}
}

func TestReplaceKeepsPlaces(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 3, 4)
	three, _ := s.find(worldtest.ID(3))
	s.replaceWithShape(1)
	n, ok := s.find(worldtest.ID(3))
	if !ok || n.mesh.Mesh != basicShapes[1].mesh || n.pose.Position != three.pose.Position || n.parent != three.parent {
		t.Fatal(n, s.status)
	}
	// With a model, the objects under it go, and links to it stay.
	selectObjects(t, s, 2)
	two := s.current()
	err := s.replaceWith([]uuid.UUID{two.id}, "Tree", func() []world.SceneEntity {
		a, b := uuid.NewV7(), uuid.NewV7()
		return []world.SceneEntity{
			{ID: a, Components: []world.SceneComponent{{Name: "world.transform"}}},
			{ID: b, Components: []world.SceneComponent{{Name: "world.transform"}, entityParent(a)}},
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	s.refresh(two.id)
	if n, ok = s.find(two.id); !ok || n.local != two.local || !n.parenting || n.parent != two.parent {
		t.Fatal(n)
	}
	if _, ok := s.find(worldtest.ID(3)); ok {
		t.Fatal("what was under it is still there")
	}
}

func TestRepeatAndArray(t *testing.T) {
	s := hierarchyStudio(t)
	if s.canRepeat() == nil {
		t.Fatal("there is nothing to repeat yet")
	}
	before := len(s.nodes)
	addObject(t, s, "Cube")
	s.runByID("object.repeat")
	s.runByID("object.repeat")
	if len(s.nodes) != before+3 {
		t.Fatal(len(s.nodes), s.status)
	}
	id, from := s.current().id, s.current().pose.Position
	s.arrayMenu(image.Pt(400, 200))
	s.paint(testSize)
	for _, r := range "2" {
		s.bodyText(r)
	}
	s.bodyKey(platform.KeyTab, false)
	s.bodyText('4')
	s.bodyKey(platform.KeyTab, false)
	s.bodyKey(platform.KeyRight, false) // two along Y
	s.bodyKey(platform.KeyEnter, false)
	if s.menu != nil || len(s.nodes) != before+6 || len(s.group) != 4 {
		t.Fatal(len(s.nodes), len(s.group), s.status)
	}
	far := from
	for _, g := range s.group {
		n, _ := s.find(g)
		for k := range 3 {
			far[k] = max(far[k], n.pose.Position[k])
		}
	}
	if d := far.Sub(from); d[0] != 4 || d[1] != s.common.array.step[1] || d[2] != 0 {
		t.Fatal("wrong distances", d)
	}
	undoOnce(t, s)
	if len(s.nodes) != before+3 || s.at(id) < 0 {
		t.Fatal("one undo must take the copies away")
	}
	s.common.array.typed = "0"
	s.common.array.at = 0
	if s.common.array.take() {
		t.Fatal("no copies at all")
	}
}

// An object and one under it can be selected together: both get the value,
// though the one above moves the other one along.
func TestPasteOnlyOnParentAndChild(t *testing.T) {
	for _, what := range []string{"position", "rotation", "scale"} {
		for _, ids := range [][]int{{1, 2}, {3, 1}, {2, 3, 1}} { // 3 is under 2, and 2 under 1
			s := familyStudio(t)
			turn := mgl32.QuatRotate(.7, vec{0, 1, 0})
			for _, cmd := range []core.Command{
				core.SetField(worldtest.ID(1), world.TransformComponentID, 2, core.QuatValue(vec{0, .6, 0}.Vec4(.8))),
				core.SetField(worldtest.ID(4), world.TransformComponentID, 2, core.QuatValue(turn.V.Vec4(turn.W))),
				core.SetField(worldtest.ID(4), world.TransformComponentID, 1, core.Vec3Value(vec{4, .5, 2})),
				core.SetField(worldtest.ID(4), world.TransformComponentID, 3, core.Vec3Value(vec{2, 2, 2})),
			} {
				if err := s.scene.Document.Edit("Move", cmd); err != nil {
					t.Fatal(err)
				}
			}
			s.refresh(worldtest.ID(4))
			s.pick(s.at(worldtest.ID(4)), false)
			if err := s.copyObjects(); err != nil {
				t.Fatal(err)
			}
			want := s.current().pose
			selectObjects(t, s, ids...)
			s.pastePose(what)
			for _, id := range ids {
				n, _ := s.find(worldtest.ID(id))
				far := map[string]float32{
					"position": n.pose.Position.Sub(want.Position).Len(),
					"rotation": n.pose.Rotation.Sub(want.Rotation).Len(),
					"scale":    n.pose.Scale.Sub(want.Scale).Len(),
				}
				if far[what] > 1e-3 {
					t.Error(what, ids, "object", id, n.pose, "want", want, s.status)
				}
			}
		}
	}
}

func TestPasteOnlyAndRename(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 4)
	if err := s.copyObjects(); err != nil {
		t.Fatal(err)
	}
	selectObjects(t, s, 2)
	turn := s.current().pose.Rotation
	s.pastePose("position")
	checkPosition(t, s, 2, vec{-2, 1, 0})
	if s.current().pose.Rotation.Sub(turn).Len() > 1e-3 {
		t.Fatal("it turned")
	}
	selectObjects(t, s, 1, 2, 4)
	s.execute(platform.KeyF1+1, false)
	s.runByID("edit.rename")
	d := s.char.draft
	if d == nil {
		t.Fatal(s.status)
	}
	if err := d.rename("Lamp"); err != nil {
		t.Fatal(err)
	}
	s.char.draft = nil
	var names []string
	for _, r := range s.treeRows() {
		names = append(names, s.nodes[r.index].name)
	}
	if strings.Join(names[:2], ",") != "Lamp 1,Lamp 2" || !slices.Contains(names, "Lamp 3") {
		t.Fatal(names)
	}
}

func TestSelectTheSameAndNames(t *testing.T) {
	s := hierarchyStudio(t)
	addObject(t, s, "Cube")
	addObject(t, s, "Cube")
	addObject(t, s, "Sphere")
	s.pick(s.at(s.nodes[len(s.nodes)-2].id), false)
	for i, n := range s.nodes {
		if n.mesh.Mesh == basicShapes[0].mesh && n.name != "" && strings.HasPrefix(n.name, "Cube") {
			s.pick(i, false)
		}
	}
	s.sameMenu(image.Pt(300, 200))
	menuPress(t, s, "Same mesh")
	if len(s.group) != 2 {
		t.Fatal(len(s.group), s.status)
	}
	want := s.selection()
	s.nameSet()
	if err := s.char.draft.rename("Boxes"); err != nil {
		t.Fatal(err)
	}
	s.char.draft = nil
	selectObjects(t, s, 1)
	s.setsMenu(image.Pt(300, 200))
	menuPress(t, s, "Boxes")
	if !slices.Equal(s.selection(), want) {
		t.Fatal(s.selection(), want)
	}
}

func TestAddByDragging(t *testing.T) {
	s := hierarchyStudio(t)
	before := len(s.nodes)
	pressField(t, s, "add/open", 0)
	s.paint(testSize)
	i := slices.IndexFunc(s.buttons, func(b button) bool { return b.field == "menu/item/Cube" })
	s.hit(center(s.buttons[i].bounds), testSize, false)
	if len(s.nodes) != before {
		t.Fatal("a press alone adds nothing")
	}
	to := center(s.viewRect(testSize)).Add(image.Pt(-120, 60))
	s.dragTo(to, testSize)
	s.paint(testSize)
	want, err := s.placeFor(&to, .5)
	if err != nil || s.menu != nil {
		t.Fatal(err, "the menu must close")
	}
	s.release()
	if len(s.nodes) != before+1 || s.current().pose.Position != want {
		t.Fatal(len(s.nodes), s.current().pose.Position, want, s.status)
	}
}

func TestClipBetweenWindows(t *testing.T) {
	a, b := hierarchyStudio(t), hierarchyStudio(t)
	b.log = slog.New(slog.DiscardHandler)
	selectObjects(t, a, 2)
	if err := a.copyObjects(); err != nil {
		t.Fatal(err)
	}
	text, err := a.clip.encode(a.store().Types())
	if err != nil {
		t.Fatal(err)
	}
	b.takeClip("something else")
	b.takeClip(clipHead + `{"roots":[{}],"scene":{}}`)
	if b.clip != nil {
		t.Fatal("took what is no copy")
	}
	b.takeClip(text)
	before := len(b.nodes)
	id, err := b.pasteObjects(nil)
	if err != nil {
		t.Fatal(err)
	}
	b.refresh(id)
	n, m := b.current(), a.current()
	if len(b.nodes) != before+2 || n.pose.Scale.Sub(m.pose.Scale).Len() > 1e-3 || !n.parenting {
		t.Fatal(len(b.nodes), n, m)
	}
}

// fakeClip is a clipboard of the desktop that may refuse what it is given.
type fakeClip struct {
	text string
	full bool
}

func (c *fakeClip) ClipboardRead() (string, error) { return c.text, nil }

func (c *fakeClip) ClipboardWrite(text string) error {
	if c.full {
		return errors.New("full")
	}
	c.text = text
	return nil
}

// A copy that the desktop does not take is still newer than what is there.
func TestClipThatStaysHere(t *testing.T) {
	a, b := hierarchyStudio(t), hierarchyStudio(t)
	a.log, b.log = slog.New(slog.DiscardHandler), slog.New(slog.DiscardHandler)
	desk := &fakeClip{}
	copied := func(s *studio, id int, shared bool) *objectClip {
		t.Helper()
		selectObjects(t, s, id)
		if err := s.copyObjects(); err != nil {
			t.Fatal(err)
		}
		if s.putClip(desk, s.clip) != shared {
			t.Fatal("shared", !shared)
		}
		return s.clip
	}
	for i, from := range []*studio{a, b} { // the older copy is of this window, or of another one
		desk.full = false
		copied(from, 3-i, true) // the scenes are the same, so another object
		desk.full = true
		c := copied(a, 4, false)
		if a.fetchClip(desk); a.clip != c {
			t.Fatal("would paste", a.clip.label(), "instead of", c.label())
		}
	}
	// A newer one of another window comes first again.
	desk.full = false
	copied(b, 3, true)
	if a.fetchClip(desk); a.clip.label() != b.clip.label() {
		t.Fatal("would paste", a.clip.label())
	}
}

func boundsOfRow(t *testing.T, s *studio, id uuid.UUID) image.Rectangle {
	t.Helper()
	s.paint(testSize)
	for _, h := range s.tree.hits {
		if h.id == id {
			return h.bounds
		}
	}
	t.Fatal("no row")
	return image.Rectangle{}
}

func TestReorderRows(t *testing.T) {
	s := hierarchyStudio(t)
	names := func() (ids []uuid.UUID) {
		for _, r := range s.treeRows() {
			ids = append(ids, s.nodes[r.index].id)
		}
		return ids
	}
	id := worldtest.ID
	if got := names(); !slices.Equal(got, []uuid.UUID{id(4), id(1), id(2), id(3)}) {
		t.Fatal(got)
	}
	drag := func(what uuid.UUID, to image.Point) {
		s.hit(center(boundsOfRow(t, s, what)), testSize, false)
		s.liftRow(to)
		s.dragTo(to, testSize)
		s.paint(testSize)
		s.release()
		s.paint(testSize)
	}
	four, _ := s.find(id(4))
	top := boundsOfRow(t, s, id(4))
	drag(id(1), image.Pt(top.Min.X+60, top.Min.Y+1))
	if got := names(); !slices.Equal(got, []uuid.UUID{id(1), id(2), id(3), id(4)}) {
		t.Fatal(got, s.status)
	}
	// Below an open parent is before its first child, in the same place.
	one := boundsOfRow(t, s, id(1))
	drag(id(4), image.Pt(one.Min.X+60, one.Max.Y-1))
	if got := names(); !slices.Equal(got, []uuid.UUID{id(1), id(4), id(2), id(3)}) {
		t.Fatal(got, s.status)
	}
	if n, _ := s.find(id(4)); n.parent != id(1) || n.pose.Position.Sub(four.pose.Position).Len() > 1e-3 {
		t.Fatal(n.parent, n.pose.Position)
	}
	order := names()
	s.execute(keyPlay, false)
	if got := names(); s.play == nil || !slices.Equal(got, order) {
		t.Fatal("Play changed the order", got)
	}
	s.execute(keyPlay, false)
	undoOnce(t, s)
	undoOnce(t, s)
	if got := names(); !slices.Equal(got, []uuid.UUID{id(4), id(1), id(2), id(3)}) {
		t.Fatal("undo", got)
	}
	// Nothing goes under itself.
	two := boundsOfRow(t, s, id(2))
	drag(id(1), image.Pt(two.Min.X+60, two.Max.Y-1))
	if got := names(); !slices.Equal(got, []uuid.UUID{id(4), id(1), id(2), id(3)}) {
		t.Fatal(got)
	}
}

func TestRowExtras(t *testing.T) {
	s := hierarchyStudio(t)
	// A double click goes to the object.
	at := center(boundsOfRow(t, s, worldtest.ID(4)))
	for range 2 {
		s.hit(at, testSize, false)
		s.release()
	}
	if s.view.focus.Sub(vec{-2, 1, 0}).Len() > .6 {
		t.Fatal("not there", s.view.focus)
	}
	pressField(t, s, "tree/foldall", 0)
	if len(s.treeRows()) != 2 {
		t.Fatal(len(s.treeRows()))
	}
	pressField(t, s, "tree/foldall", 0)
	if len(s.treeRows()) != 4 {
		t.Fatal(len(s.treeRows()))
	}
	s.setColour(3)
	if n, _ := s.find(worldtest.ID(4)); n.label != 3 || n.markInk() == 0 {
		t.Fatal(n.label, s.status)
	}
	s.out.live = []problem{{key: worldtest.ID(2).String() + "/x", text: "Something is wrong."}}
	pressField(t, s, "tree/problem/"+worldtest.ID(2).String(), 0)
}

func moveTo(id uuid.UUID, p vec) []core.Command {
	return []core.Command{core.SetField(id, world.TransformComponentID, 1, core.Vec3Value(p))}
}

func entityParent(id uuid.UUID) world.SceneComponent {
	return world.SceneComponent{Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(id)}}}
}

func TestMoreMenuSaysWhy(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 4)
	for _, open := range []func(){func() { s.moreObjectMenu(image.Pt(400, 200)) }, func() { s.setsMenu(image.Pt(400, 200)) }} {
		open()
		s.paint(testSize)
		for _, b := range s.buttons {
			if b.disabled && b.unavailable == nil {
				t.Errorf("%q does not say why it is off", b.name)
			}
		}
		s.closeMenu()
	}
	s.colourMenu(image.Pt(400, 200))
	menuFits(t, s)
	s.arrayMenu(image.Pt(940, 590))
	menuFits(t, s)
}

func menuFits(t *testing.T, s *studio) {
	t.Helper()
	small := image.Pt(960, 600)
	s.menu.size = small
	s.paint(small)
	if s.menu == nil {
		t.Fatal("the menu closed")
	}
	for _, b := range s.buttons {
		if !b.bounds.In(image.Rectangle{Max: small}) {
			t.Fatal("cut off", b.name, b.bounds)
		}
	}
	s.closeMenu()
}

// A flat mesh has no height of its own, but things stand on it.
func TestTopOfFlatBox(t *testing.T) {
	b := solidBox{mid: vec{1, 2, 3}, arms: [3]vec{{4, 0, 0}, {}, {0, 0, 4}}}
	if y, ok := b.top(0, 1, 2, 3); !ok || y < 1.99 || y > 2.01 {
		t.Fatal(y, ok)
	}
	if _, ok := b.top(6, 7, 2, 3); ok {
		t.Fatal("found a top beside it")
	}
}

// The 2D view during Play must not make the player's eyes the place that the
// 3D view comes back to.
func TestFlatViewDuringPlayKeepsTheCamera(t *testing.T) {
	s := partStudio(t)
	addObject(t, s, "Floor")
	addObject(t, s, "Player")
	s.view.focus, s.view.pitch, s.view.yaw = vec{2, 0, 0}, .7, .3
	was := s.view.camera3D()
	s.execute(keyPlay, false)
	s.advance(10)
	eyes := s.view.camera3D()
	if !s.walking() || eyes == was {
		t.Fatal("the player has no view", s.status)
	}
	s.execute(keyFlat, false)
	s.execute(keyFlat, false)
	if s.view.camera3D() != eyes {
		t.Fatal("back in 3D the player looks elsewhere", s.view.camera3D(), eyes)
	}
	s.execute(keyFlat, false)
	flat := s.view.camera3D()
	s.execute(keyPlay, false)
	s.endSim()
	if now := s.view.camera3D(); now.Focus != flat.Focus || now.Distance != flat.Distance {
		t.Fatal("Stop moved the 2D view", now, flat)
	}
	s.execute(keyFlat, false)
	if now := s.view.camera3D(); now != was {
		t.Fatal("the 3D view is at", now, "and was at", was)
	}
}

// The same when the 2D view comes in front before the first tick of Play.
func TestFlatViewBeforeTheFirstTick(t *testing.T) {
	s := partStudio(t)
	addObject(t, s, "Floor")
	addObject(t, s, "Player")
	s.view.focus, s.view.pitch, s.view.yaw = vec{2, 0, 0}, .7, .3
	was := s.view.camera3D()
	s.execute(keyPlay, false)
	s.execute(keyFlat, false)
	flat := s.view.camera3D()
	s.advance(1)
	if s.sim == nil || s.sim.player == (uuid.UUID{}) || s.view.camera3D() != flat {
		t.Fatal("the player took the 2D view", s.view.camera3D(), flat)
	}
	s.execute(keyFlat, false)
	s.advance(1)
	if s.view.distance != was.Distance || !s.walking() {
		t.Fatal("the player does not see", s.view.camera3D())
	}
	s.execute(keyPlay, false)
	s.endSim()
	if now := s.view.camera3D(); now != was {
		t.Fatal("the 3D view is at", now, "and was at", was)
	}
}
