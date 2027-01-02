package studio

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestTypedMove(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 4)
	s.paint(testSize)
	start := s.current().pose.Position
	typed := func(keys string) {
		t.Helper()
		for _, r := range keys {
			if !s.dragRune(r) {
				t.Fatal("not taken", string(r), s.status)
			}
		}
	}
	revision := s.scene.Document.Revision()
	s.execute(platform.KeyG, false)
	s.typeAxis(0)
	typed("1.5*2")
	if s.drag == nil || s.drag.note == "" || s.current().pose.Position.Sub(start.Add(vec{3, 0, 0})).Len() > 1e-4 {
		t.Fatal("preview", s.current().pose.Position, s.status)
	}
	s.execute(platform.KeyEscape, false)
	if s.drag != nil || s.scene.Document.Revision() != revision || s.current().pose.Position != start {
		t.Fatal("Esc must cancel", s.current().pose.Position)
	}
	s.typeAxis(0)
	s.execute(platform.KeyZ, false) // another axis
	typed("-2")
	s.execute(platform.Key2, false) // the key of the character does nothing
	s.execute(platform.KeyEnter, false)
	if s.drag != nil || s.scene.Document.Revision() != revision+1 || s.current().pose.Position.Sub(start.Sub(vec{0, 0, 2})).Len() > 1e-4 {
		t.Fatal("typed move", s.current().pose.Position, s.scene.Document.Revision()-revision, s.status)
	}
	s.execute(platform.KeyZ, true)
	if s.current().pose.Position != start {
		t.Fatal("one undo step", s.current().pose.Position)
	}
	// A bad number keeps it open.
	s.handles = scaleHandle
	s.typeAxis(1)
	typed("0")
	s.execute(platform.KeyEnter, false)
	if s.drag == nil || s.drag.transform.err == nil {
		t.Fatal("a scale of 0 was accepted")
	}
	s.execute(platform.KeyBackspace, false)
	typed("3")
	was := s.drag.transform.edit.roots[0].from.Scale[1]
	s.execute(platform.KeyEnter, false)
	if got := s.current().size[1]; math.Abs(float64(got-3*was)) > 1e-4 {
		t.Fatal("typed scale", got, was)
	}
	s.handles = turnHandles
	s.typeAxis(1)
	typed("90")
	s.execute(platform.KeyEnter, false)
	if s.drag != nil || s.status == "" {
		t.Fatal(s.status)
	}
}

func TestStatusFollowsTheSelection(t *testing.T) {
	s := hierarchyStudio(t)
	s.pick(3, false)
	s.status = "Added cube    /    Drag it"
	s.paint(testSize)
	s.paint(testSize)
	if s.status != "Added cube    /    Drag it" {
		t.Fatal("a repaint changed it", s.status)
	}
	s.pick(1, false)
	s.paint(testSize)
	if want := "Selected " + s.current().name; len(s.status) < len(want) || s.status[:len(want)] != want {
		t.Fatal(s.status)
	}
	s.selectNone()
	s.paint(testSize)
	if s.status != "Ready    /    Click an object to select it" {
		t.Fatal(s.status)
	}
	s.pick(2, false)
	s.status = "Something new" // said by what selected it
	s.paint(testSize)
	if s.status != "Something new" {
		t.Fatal(s.status)
	}
}

func TestBareView(t *testing.T) {
	s := hierarchyStudio(t)
	s.paint(testSize)
	before := s.viewRect(testSize)
	s.toggleBare()
	s.paint(testSize)
	if r := s.viewRect(testSize); r.Dx() <= before.Dx()+400 {
		t.Fatal("panels", r, before)
	}
	for _, b := range s.buttons {
		if b.field == "add/open" || b.field == "part/add" {
			t.Fatal("panel control", b.name)
		}
	}
	s.toggleBare()
	if s.viewRect(testSize) != before {
		t.Fatal("not back")
	}
}

func TestIsolate(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 4)
	id, revision := s.current().id, s.scene.Document.Revision()
	s.isolate()
	hidden := 0
	for _, n := range s.nodes {
		if n.hidden {
			hidden++
		}
	}
	if hidden == 0 || s.current().id != id || s.current().hidden || s.scene.Document.Revision() != revision {
		t.Fatal("isolate", hidden, s.current().hidden)
	}
	s.isolate()
	if slices.ContainsFunc(s.nodes, func(n node) bool { return n.hidden }) {
		t.Fatal("still hidden")
	}
}

func TestViewMenuTicks(t *testing.T) {
	s := hierarchyStudio(t)
	marked := func(label string) bool {
		t.Helper()
		s.openViewMenu()
		s.paint(testSize)
		i := slices.IndexFunc(s.menu.items, func(it popupItem) bool { return it.label == label })
		if i < 0 {
			t.Fatal("no", label)
		}
		on := s.menu.items[i].mark
		if j := slices.IndexFunc(s.buttons, func(b button) bool { return b.field == "menu/"+label }); j < 0 || !s.menu.items[i].off && s.buttons[j].selected != on {
			t.Fatal("the access tree does not say so", label)
		}
		s.closeMenu()
		return on
	}
	if !marked("Perspective") || marked("Colliders") || !marked(shadeNames[shadeLit]) {
		t.Fatal("ticks at the start")
	}
	s.toggleOrtho()
	s.toggleColliders()
	s.setShading(shadeLines)
	if marked("Perspective") || !marked("Colliders") || marked(shadeNames[shadeLit]) || !marked(shadeNames[shadeLines]) {
		t.Fatal("ticks after the changes")
	}
	// The whole menu fits into the smallest window.
	s.openViewMenu()
	s.paint(image.Pt(960, 600))
	s.openViewMenu()
	s.paint(image.Pt(960, 600))
	for _, b := range s.buttons {
		if b.bounds.Max.Y > 600 {
			t.Fatal("cut off", b.name, b.bounds)
		}
	}
}

func TestRuler(t *testing.T) {
	s, _ := libraryStudio(t, nil)
	s.selectNone()
	s.toggleRuler()
	s.paint(testSize)
	r := s.viewRect(testSize)
	a, b := screenOf(&s.view, r, vec{0, floorLevel, 0}), screenOf(&s.view, r, vec{2, floorLevel, 0})
	s.hit(a, testSize, false)
	s.release()
	s.rulerMove(b)
	s.paint(testSize)
	s.hit(b, testSize, false)
	s.release()
	if d := s.ruler.b.Sub(s.ruler.a).Len(); s.ruler.points != 2 || math.Abs(float64(d-2)) > .03 {
		t.Fatal("distance", d, s.ruler)
	}
	if s.drag != nil || !s.none() {
		t.Fatal("the ruler selected something")
	}
	s.execute(platform.KeyEscape, false)
	if s.ruler.on {
		t.Fatal("Esc must end it")
	}
}

func TestLongPressListsWhatIsUnderIt(t *testing.T) {
	s, _ := libraryStudio(t, nil)
	addObject(t, s, "Cube")
	s.paint(testSize)
	at := s.viewFrame(s.viewRect(testSize)).project(s.current().pose.Position)
	s.hit(at, testSize, false)
	now := time.Now()
	s.stepPress(now)
	s.stepPress(now.Add(longPress / 2))
	if s.menu != nil {
		t.Fatal("too early")
	}
	s.stepPress(now.Add(longPress))
	if s.menu == nil || s.menu.title != "Under the pointer" || len(s.menu.items) == 0 || s.drag != nil {
		t.Fatal("no list", s.menu, s.status)
	}
}

func TestSnapSteps(t *testing.T) {
	s := hierarchyStudio(t)
	opts := s.options()
	s.prefs, s.apply = &opts, func(Settings) (Feeds, error) { return Feeds{}, nil }
	s.paint(image.Pt(960, 600))
	s.snapMenu(image.Pt(400, 100))
	s.paint(image.Pt(960, 600))
	i := slices.IndexFunc(s.menu.items, func(it popupItem) bool { return it.label == "Turn by 45°" })
	s.runMenu(i)
	if s.options().TurnDegrees != 45 || math.Abs(s.turnStep()-math.Pi/4) > 1e-9 {
		t.Fatal(s.options().TurnDegrees)
	}
}

func TestCornerSnap(t *testing.T) {
	s, _ := libraryStudio(t, nil)
	addObject(t, s, "Cube")
	s.paint(testSize)
	g := s.viewFrame(s.viewRect(testSize))
	c := &cornerSnap{own: []vec{{0, 0, 0}}, others: []vec{{1, 0, 0}, {5, 0, 0}}}
	free := func(v vec) vec { return v }
	if got := c.pull(g, vec{.97, 0, 0}, free); got != (vec{1, 0, 0}) || !c.on {
		t.Fatal("corner", got)
	}
	if got := c.pull(g, vec{.5, 0, 0}, free); got != (vec{.5, 0, 0}) || c.on {
		t.Fatal("too far away", got)
	}
	if n := len((solidBox{arms: [3]vec{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}}).points()); n != 20 {
		t.Fatal("8 corners and 12 middles", n)
	}
}

func TestLightLines(t *testing.T) {
	s := hierarchyStudio(t)
	n := node{light: &gfx.SceneLight{Type: uint8(gfx.LightPoint), Range: 4}}
	n.pose.Rotation.W = 1
	lines := s.viewLines(&n)
	if len(lines) != 3*48 {
		t.Fatal("three circles", len(lines))
	}
	for _, l := range lines {
		if math.Abs(float64(l[0].Len()-4)) > 1e-3 {
			t.Fatal("not at the range", l)
		}
	}
	n.light = &gfx.SceneLight{Type: uint8(gfx.LightSpot), Range: 4, Outer: .5, Inner: .3}
	if got := len(s.viewLines(&n)); got != 2*48+4 {
		t.Fatal("a cone", got)
	}
}

func TestQuarters(t *testing.T) {
	s, _ := libraryStudio(t, nil)
	addObject(t, s, "Cube")
	id := s.current().id
	s.selectNone()
	s.toggleQuarters()
	for _, size := range []image.Point{{1280, 800}, {960, 600}} {
		s.paint(size)
		all, main := s.wholeView(size), s.viewRect(size)
		for _, r := range quarterRects(all) {
			if r.Overlaps(main) || !r.In(all) {
				t.Fatal("quarters overlap", r, main)
			}
		}
	}
	s.paint(testSize)
	left, _, right := s.docks(testSize)
	if left.Dx() > 300 || right.Dx() > 300 || left.Max.X > s.wholeView(testSize).Min.X || left.Min.Y != s.wholeView(testSize).Min.Y {
		t.Fatal("the panels moved", left, right)
	}
	for i, r := range quarterRects(s.wholeView(testSize)) {
		for _, b := range s.buttons {
			if r.Overlaps(b.bounds) && !strings.HasPrefix(b.field, "quarter/") {
				t.Fatal(i, "a control over a picture", b.name)
			}
		}
	}
	v := s.lookAlong(quarterSides[0])
	r := s.quarters.list[0].r
	at := s.viewFrame(r)
	at.eye, at.inverse = v.eye(), v.rotation().Conjugate()
	angle, _ := v.optics()
	at.focal = float32(r.Dy()) / (2 * float32(math.Tan(float64(angle)/2)))
	i := s.at(id)
	s.pickInQuarter(0, at.project(s.nodes[i].pose.Position))
	if s.none() || s.current().id != id {
		t.Fatal("click from the top", s.status)
	}
	k := slices.IndexFunc(s.buttons, func(b button) bool { return b.field == "quarter/0/look" })
	s.hit(center(s.buttons[k].bounds), testSize, false)
	if s.view.forward().Sub(vec{0, -1, 0}).Len() > .001 {
		t.Fatal("the name looks from the top", s.view.forward())
	}
}

func TestSavePicture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "view.png")
	if err := writePicture(path, image.NewRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	if writePicture(path, image.NewRGBA(image.Rect(0, 0, 1, 1))) == nil {
		t.Fatal("it replaced a file")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if img, err := png.Decode(f); err != nil || img.Bounds().Dx() != 8 {
		t.Fatal(err)
	}
}

func TestHoverMarksTheObject(t *testing.T) {
	s, _ := libraryStudio(t, nil)
	addObject(t, s, "Cube")
	id := s.current().id
	at := s.viewFrame(s.viewRect(testSize)).project(s.current().pose.Position)
	s.selectNone()
	s.paint(testSize)
	s.hoverView(at)
	if s.view.hover != id || len(s.view.outlines) != 1 {
		t.Fatal("no line around it", s.view.hover, len(s.view.outlines))
	}
	s.hoverView(image.Pt(5, 5))
	if s.view.hover != (uuid.UUID{}) {
		t.Fatal("still marked")
	}
}
