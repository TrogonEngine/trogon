package studio

import (
	"bytes"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// seen is where the picture shows p, also without perspective.
func seen(v *viewport, r image.Rectangle, p vec) image.Point {
	angle, _ := v.optics()
	q := v.rotation().Conjugate().Rotate(p.Sub(v.eye()))
	k := float32(r.Dy()) / 2 / float32(math.Tan(float64(angle)/2)) / -q[2]
	mid := r.Min.Add(r.Max)
	return image.Pt(int(math.Round(float64(float32(mid.X)/2+q[0]*k))), int(math.Round(float64(float32(mid.Y)/2-q[1]*k))))
}

func within(a, b image.Point, by int) bool {
	d := a.Sub(b)
	return max(d.X, -d.X) <= by && max(d.Y, -d.Y) <= by
}

func TestZoomTowardsPointer(t *testing.T) {
	s := hierarchyStudio(t)
	r := s.viewRect(testSize)
	revision := s.scene.Document.Revision()
	for _, ortho := range []bool{false, true} {
		s.view.focus, s.view.distance, s.view.ortho = vec{}, 9, ortho
		n, _ := s.find(worldtest.ID(4))
		at := seen(&s.view, r, n.pose.Position)
		for _, dy := range []float32{-1, -1, -1, 1, 1, -1} {
			s.scrollView(at, dy)
			if now := seen(&s.view, r, n.pose.Position); !within(now, at, 1) {
				t.Fatal("what is under the pointer moved", ortho, at, now)
			}
		}
		if s.view.distance >= 9 || s.view.focus.Sub(n.pose.Position).Len() >= n.pose.Position.Len() {
			t.Fatal("did not come closer", s.view.distance, s.view.focus)
		}
		// A touchpad turns by a part of a notch in each event.
		far := s.view.distance
		if s.scrollView(at, -.5); s.view.distance != far {
			t.Fatal("half a notch moved the camera")
		}
		if s.scrollView(at, -.5); s.view.distance >= far {
			t.Fatal("two halves did not come closer")
		}
		// The empty sky or far floor does not make it leap.
		s.view.focus, s.view.distance = vec{}, 9
		s.scrollView(r.Min.Add(image.Pt(3, 3)), -1)
		if s.view.focus.Len() > 9 {
			t.Fatal("leapt to", s.view.focus)
		}
	}
	s.view.ortho = false

	s.execute(keyFlat, false)
	s.paint(testSize)
	at := r.Min.Add(image.Pt(40, 50))
	want := s.plane(r, at)
	for _, dy := range []float32{-1, -1, 1} {
		s.scrollView(at, dy)
		if got := s.plane(r, at); got.Sub(want).Len() > .001 {
			t.Fatal("2D zoom", got, want)
		}
	}
	if s.scene.Document.Revision() != revision {
		t.Fatal("zoom edited the scene")
	}
}

func TestFlyMode(t *testing.T) {
	s := hierarchyStudio(t)
	at := center(s.viewRect(testSize))
	now := time.Now()
	step := func() {
		now = now.Add(50 * time.Millisecond)
		s.stepFly(now)
	}

	// Without the button the keys are what they always were.
	s.execute(platform.KeyS, false)
	if s.handles != scaleHandle || s.view.focus != (vec{}) {
		t.Fatal("S without the button")
	}
	s.execute(platform.KeyG, false)

	s.beginLook(at, testSize, platform.MouseRight)
	s.paint(testSize)
	step()
	if s.painted == (image.Point{}) {
		t.Fatal("a held button alone asks for frames")
	}
	before := s.view.eye()
	s.execute(platform.KeyW, false)
	step()
	step()
	if by := s.view.eye().Sub(before); by.Dot(s.view.forward()) < .5 || by.Cross(s.view.forward()).Len() > .001 {
		t.Fatal("W goes ahead", by)
	}
	if s.painted != (image.Point{}) {
		t.Fatal("a flight must draw")
	}
	s.flyRelease(platform.KeyW)
	s.paint(testSize)
	was := s.view.focus
	step()
	if s.view.focus != was || s.painted == (image.Point{}) {
		t.Fatal("moves without a key")
	}

	// The mouse turns the head, not the eye. Shift does not pan.
	s.access.shift = true
	eye := s.view.eye()
	s.lookTo(at.Add(image.Pt(80, 20)), testSize)
	if s.view.eye().Sub(eye).Len() > .001 || s.view.yaw == .52 {
		t.Fatal("turning moved the eye", s.view.eye().Sub(eye))
	}
	travel := func(key platform.Key) vec {
		s.execute(key, false)
		from := s.view.eye()
		step()
		s.flyRelease(key)
		return s.view.eye().Sub(from)
	}
	fast := travel(platform.KeyD)
	s.access.shift = false
	slow := travel(platform.KeyA)
	if fast.Dot(slow) >= 0 || fast.Len() < 3*slow.Len() {
		t.Fatal("Shift, A and D", fast, slow)
	}
	if up, down := travel(platform.KeyE), travel(platform.KeyQ); up[1] <= 0 || down[1] >= 0 {
		t.Fatal("E and Q", up, down)
	}

	// Let go of the button first: S must not pick a tool afterwards.
	s.execute(platform.KeyS, false)
	s.endLook(at, testSize, at, platform.MouseRight)
	s.execute(platform.KeyS, false)
	was = s.view.focus
	step()
	if s.look != nil || s.menu != nil || s.handles != moveHandles || s.view.focus != was {
		t.Fatal("the flight did not end")
	}
	s.flyRelease(platform.KeyS)
	s.execute(platform.KeyS, false)
	if s.handles != scaleHandle {
		t.Fatal("S is lost")
	}

	for name, end := range map[string]func(){
		"esc":   func() { s.execute(platform.KeyEscape, false) },
		"focus": s.lostFocus,
	} {
		s.beginLook(at, testSize, platform.MouseRight)
		s.execute(platform.KeyW, false)
		end()
		was := s.view.focus
		step()
		s.endLook(at, testSize, at, platform.MouseRight)
		if s.look != nil || s.menu != nil || s.view.focus != was {
			t.Fatal(name, "did not end the flight")
		}
		s.flyRelease(platform.KeyW)
	}
	if s.scene.Document.Revision() != 0 && s.scene.Document.Dirty() {
		t.Fatal("flying edited the scene")
	}
	rightClick(s, at)
	if s.menu == nil {
		t.Fatal("a plain right click opens the menu")
	}
}

func TestAxesWidget(t *testing.T) {
	s := hierarchyStudio(t)
	press := func(name string) {
		t.Helper()
		s.paint(testSize)
		i := slices.IndexFunc(s.buttons, func(b button) bool { return b.field == "axes/"+name })
		if i < 0 {
			t.Fatal("no control", name)
		}
		s.hit(center(s.buttons[i].bounds), testSize, false)
	}
	for _, want := range []struct {
		press string
		from  vec
	}{
		{"Top", vec{0, 1, 0}}, {"Front", vec{0, 0, 1}}, {"Right", vec{1, 0, 0}},
		{"Right", vec{-1, 0, 0}}, // again: the other side
		{"Top", vec{0, 1, 0}}, {"Top", vec{0, -1, 0}}, {"Front", vec{0, 0, 1}}, {"Front", vec{0, 0, -1}},
	} {
		press(want.press)
		if got := s.view.forward().Mul(-1); got.Sub(want.from).Len() > .001 {
			t.Fatal(want.press, got, want.from, s.status)
		}
	}
	s.view.yaw, s.view.pitch = .5, .4
	for _, name := range []string{"Bottom", "Left", "Back"} {
		i := slices.IndexFunc(sides[:], func(v struct {
			name       string
			axis       int
			sign       float32
			yaw, pitch float32
		}) bool {
			return v.name == name
		})
		s.lookFrom(i)
		if s.status[:len(name)] != name {
			t.Fatal(name, s.status)
		}
	}
	press("perspective")
	if !s.view.ortho {
		t.Fatal("perspective button")
	}
	s.execute(keyOrtho, false)
	if s.view.ortho {
		t.Fatal("perspective key")
	}

	s.view.yaw, s.view.pitch = .5, .4
	for _, size := range []image.Point{{1280, 800}, {960, 600}} {
		s.paint(size)
		r, found := s.viewRect(size), 0
		for _, b := range s.buttons {
			if strings.HasPrefix(b.field, "axes/") {
				if found++; !b.bounds.In(r) || b.name == "" {
					t.Fatal("outside the view", size, b.name, b.bounds)
				}
			}
		}
		if found != 7 {
			t.Fatal(size, found, "controls")
		}
	}
	// From any side no two ends share a place, so each press has one meaning.
	for yaw := float32(-3); yaw < 3; yaw += .37 {
		for pitch := float32(-1.5); pitch < 1.6; pitch += .31 {
			s.view.yaw, s.view.pitch = yaw, pitch
			s.paint(testSize)
			for i, b := range s.buttons {
				for _, o := range s.buttons[:i] {
					if (strings.HasPrefix(b.field, "axes/") || b.field == "view/cube") && b.bounds.Overlaps(o.bounds) {
						t.Fatal("overlap", yaw, pitch, b.name, o.name)
					}
				}
			}
		}
	}
	opts := s.options()
	opts.Axes3D = false
	s.prefs = &opts
	s.paint(testSize)
	if slices.ContainsFunc(s.buttons, func(b button) bool { return strings.HasPrefix(b.field, "axes/") }) {
		t.Fatal("turned off, still there")
	}
	opts.Axes3D = true
	s.execute(keyFlat, false)
	s.paint(testSize)
	if slices.ContainsFunc(s.buttons, func(b button) bool { return strings.HasPrefix(b.field, "axes/") }) {
		t.Fatal("3D axes in the 2D view")
	}
}

// The picture, picking and the handles agree without perspective, and equal
// things have equal sizes at any depth.
func TestOrthographicView(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 4)
	r := s.viewRect(testSize)
	n, _ := s.find(worldtest.ID(4))
	before := seen(&s.view, r, s.view.focus.Add(vec{0, 1, 0}))
	s.execute(keyOrtho, false)
	if now := seen(&s.view, r, s.view.focus.Add(vec{0, 1, 0})); !within(before, now, 12) {
		t.Fatal("the size at the focus jumped", before, now)
	}
	for _, turn := range [][2]float32{{.52, .48}, {0, math.Pi / 2}, {0, 1e-4}, {math.Pi / 2, 1e-4}} {
		s.view.yaw, s.view.pitch = turn[0], turn[1]
		s.redraw()
		s.paint(testSize)
		g, ok := s.gizmoFrame(testSize)
		if !ok {
			t.Fatal("no handles", turn)
		}
		if got := g.project(n.pose.Position); !within(got, seen(&s.view, r, n.pose.Position), 1) || turn[0] != math.Pi/2 && s.view.pick(s.nodes, r, got) != s.selected {
			t.Fatal("picking disagrees with the handles", turn, got)
		}
		right := s.view.rotation().Rotate(vec{1, 0, 0})
		width := func(deep float32) int {
			p := s.view.focus.Add(s.view.forward().Mul(deep))
			return g.project(p.Add(right)).X - g.project(p).X
		}
		if a, b := width(-8), width(8); a-b > 2 || b-a > 2 {
			t.Fatal("still perspective", a, b)
		}

		// The renderer gets the same picture.
		p := gfx.FramePacket{Views: []gfx.View{{Target: gfx.TargetPanel, Width: uint32(r.Dx()), Height: uint32(r.Dy())}}}
		s.view.bend(&p)
		clip := p.Views[0].Proj.Mul4(p.Views[0].View).Mul4x1(n.pose.Position.Vec4(1))
		pixel := image.Pt(r.Min.X+int((clip[0]/clip[3]+1)/2*float32(r.Dx())+.5), r.Min.Y+int((1-clip[1]/clip[3])/2*float32(r.Dy())+.5))
		if depth := clip[2] / clip[3]; !within(pixel, g.project(n.pose.Position), 1) || depth <= 0 || depth >= 1 {
			t.Fatal("the picture disagrees", turn, pixel, g.project(n.pose.Position), depth)
		}
	}

	// From the front an object moves up and sideways, and undo brings it back.
	s.view.yaw, s.view.pitch = 0, 1e-4
	s.redraw()
	from := seen(&s.view, r, n.pose.Position)
	s.hit(from, testSize, false)
	s.dragTo(from.Add(image.Pt(70, -70)), testSize)
	s.release()
	moved, _ := s.find(n.id)
	by := moved.pose.Position.Sub(n.pose.Position)
	if by[0] < .25 || by[1] < .25 || by[0] > 3 || by[1] > 3 || by[2] != 0 {
		t.Fatal("front drag", by, s.status)
	}
	s.execute(platform.KeyZ, true)
	if back, _ := s.find(n.id); back.pose.Position != n.pose.Position || s.scene.Document.Dirty() {
		t.Fatal("undo", back.pose.Position)
	}

	// New things stand on the floor where the pointer is, in every view.
	at := center(r).Add(image.Pt(90, 40))
	if p, ok := s.floorAt(r, at); !ok || p[1] != floorLevel || p[0] < .3 || p[0] > 3 || p[2] != s.view.focus[2] && math.Abs(float64(p[2]-s.view.focus[2])) > .01 {
		t.Fatal("front floor", p, ok)
	}
	s.view.pitch = math.Pi / 2
	p, ok := s.floorAt(r, at)
	if !ok || !within(seen(&s.view, r, p), at, 1) {
		t.Fatal("top floor", p, ok)
	}
}

func TestUprightGrid(t *testing.T) {
	s := hierarchyStudio(t)
	st, _ := world.StoreOf(s.view.w)
	bar := func(i int) (world.Transform, mgl32.Vec4, bool) {
		m := st.Get(s.view.grid[i], gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
		return *st.Get(s.view.grid[i], world.TransformComponentID).(*world.Transform), m.Color, m.Mesh == cubeMesh
	}
	floor, _, shown := bar(0)
	if !shown || floor.Scale[1] > floor.Scale[0] {
		t.Fatal("floor", floor)
	}
	s.view.ortho = true
	for i, side := range sides {
		s.lookFrom(i)
		s.redraw()
		slab, _, shown := bar(0)
		thin := 1
		if side.axis != 1 {
			thin = side.axis
		}
		for k := range 3 {
			if (slab.Scale[k] < .1) != (k == thin) {
				t.Fatal(side.name, "grid stands wrong", slab.Scale)
			}
		}
		if shown != (side.name != "Bottom") {
			t.Fatal(side.name, "slab shown", shown)
		}
		if side.axis != 1 && slab.Position.Dot(s.view.forward()) < 100 {
			t.Fatal(side.name, "the grid is in front", slab.Position)
		}
	}
	s.view.ortho = false
	s.view.yaw, s.view.pitch = .5, .5
	s.redraw()
	if again, _, _ := bar(0); again != floor {
		t.Fatal("the floor did not come back", again)
	}
}

func TestFrameEverything(t *testing.T) {
	s := hierarchyStudio(t)
	r := s.viewRect(testSize)
	inView := func(what string) {
		t.Helper()
		for _, n := range s.nodes {
			if !seen(&s.view, r, n.pose.Position).In(r) {
				t.Fatal(what, "leaves out", n.pose.Position)
			}
		}
	}
	for what, do := range map[string]func(){
		"home":    func() { s.execute(platform.KeyHome, false) },
		"shift+F": func() { s.access.shift = true; s.execute(platform.KeyF, false); s.access.shift = false },
		"menu": func() {
			s.menu = nil
			s.openMenu(-1, center(r))
			menuPress(t, s, "Frame everything")
		},
	} {
		for _, ortho := range []bool{false, true} {
			s.view.focus, s.view.distance, s.view.ortho = vec{400, 20, -90}, 3, ortho
			do()
			inView(what)
		}
	}
	// It reaches farther than the zoom does, and the zoom goes on from there.
	s.view.ortho = false
	s.nodes[0].pose.Position = vec{600, 0, 0}
	s.frameAll()
	inView("far")
	far := s.view.distance
	if s.zoom(false); far <= 100 || s.view.distance != far {
		t.Fatal("zoom out from afar", far, s.view.distance)
	}
	s.refresh(s.current().id)
	s.execute(keyFlat, false)
	s.view.focus = vec{500, 0, 0}
	s.execute(platform.KeyHome, false)
	if s.view.focus.Len() > 10 {
		t.Fatal("2D", s.view.focus)
	}
}

// F shows all of the selection, however large it is and also in a view that is
// taller than it is wide.
func TestFrameFarSelection(t *testing.T) {
	for _, size := range []image.Point{testSize, {X: 900, Y: 1600}} {
		s := cubeStudio(t, cubeAt{at: vec{-250, 0, 0}, half: half}, cubeAt{at: vec{250, 0, 0}, half: half})
		s.size = size
		r := s.viewRect(size)
		s.selectAll()
		s.view.focus, s.view.distance = vec{}, 3
		for _, yaw := range []float32{0, .7, 1.5} {
			s.view.yaw = yaw
			s.frame()
			for _, n := range s.nodes {
				ahead := s.view.forward().Dot(n.pose.Position.Sub(s.view.eye()))
				if at := seen(&s.view, r, n.pose.Position); ahead <= 0 || !at.In(r) {
					t.Fatal(size, yaw, "leaves out", n.pose.Position, "at", at, "of", r, "from", s.view.distance)
				}
			}
		}
	}
}

func openViews(t *testing.T, root, scenes string) (*studio, *core.App) {
	t.Helper()
	s := &studio{root: root, path: scenes}
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	if err := s.Init(a); err != nil {
		t.Fatal(err)
	}
	s.paint(testSize)
	return s, a
}

func TestCamerasBetweenSessions(t *testing.T) {
	first := hierarchyStudio(t)
	root := first.root
	file := filepath.Join(root, "marker.scene")
	scene, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(root, "other.scene")
	if err := os.WriteFile(other, scene, 0600); err != nil {
		t.Fatal(err)
	}
	copyFile(t, file+".meta", other+".meta")

	s, a := openViews(t, root, "marker.scene,other.scene")
	if err := s.storeCameras(true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(project.CamerasPath(root, "marker.scene")); err == nil {
		t.Fatal("wrote a camera that nobody moved")
	}
	s.setCamera(project.Camera{Focus: vec{1, 2, 3}, Distance: 21, Yaw: .7, Pitch: -.2, Ortho: true})
	want := s.view.camera3D()
	s.execute(platform.KeyTab, true)
	s.setCamera(project.Camera{Focus: vec{4, 0, 0}, Distance: 5, Yaw: 1, Pitch: .3})
	second := s.view.camera3D()

	// 2D and back keeps the place too.
	s.execute(keyFlat, false)
	s.view.focus = vec{-7, 0, 0}
	s.execute(keyFlat, false)
	if s.view.camera3D() != second {
		t.Fatal("2D lost the 3D camera", s.view.camera3D())
	}
	s.execute(platform.KeyTab, true)
	if s.view.camera3D() != want {
		t.Fatal("switching scenes", s.view.camera3D(), want)
	}
	if err := s.Shutdown(a); err != nil {
		t.Fatal(err)
	}

	s, a = openViews(t, root, "other.scene,marker.scene")
	if s.view.camera3D() != second {
		t.Fatal("not remembered", s.view.camera3D(), second)
	}
	s.execute(platform.KeyTab, true)
	if s.view.camera3D() != want {
		t.Fatal("not remembered", s.view.camera3D(), want)
	}
	if err := s.Shutdown(a); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(file); !bytes.Equal(now, scene) {
		t.Fatal("the camera went into the scene")
	}

	// A damaged file never stops Studio, and is left for the user to look at.
	path := project.CamerasPath(root, "marker.scene")
	if err := os.WriteFile(path, []byte(`{"schema_version":1,"scene":{"distance":-1}}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, a = openViews(t, root, "marker.scene")
	s.view.distance = 33
	if err := s.Shutdown(a); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "-1") {
		t.Fatal("overwrote", string(data))
	}
}

func TestSavedViews(t *testing.T) {
	s := hierarchyStudio(t)
	revision := s.scene.Document.Revision()
	press := func(label string) {
		t.Helper()
		if s.menu == nil {
			s.savedViews(image.Pt(400, 200))
		}
		menuPress(t, s, label)
	}
	name := func(text string) {
		for _, r := range text {
			s.dialogueText(r)
		}
		s.execute(platform.KeyEnter, false)
	}
	s.setCamera(project.Camera{Focus: vec{1, 1, 1}, Distance: 12, Yaw: .3, Pitch: .2, Ortho: true})
	want := s.view.camera3D()
	press("Save this view")
	if s.char.draft == nil || s.char.draft.title() != "Save this view" || s.char.draft.values[0] != "View 1" {
		t.Fatal("asks for a name", s.char.draft)
	}
	name("")
	press("Save this view")
	name("View 1") // taken
	if s.char.draft == nil || s.char.draft.problem == "" {
		t.Fatal("accepted a name twice")
	}
	s.char.draft.focus(0)
	name("Door")
	s.setCamera(project.Camera{Focus: vec{9, 9, 9}, Distance: 40, Yaw: 2, Pitch: 1})
	press("View 1")
	if s.view.camera3D() != want {
		t.Fatal("go to", s.view.camera3D())
	}
	saved, err := project.ReadCameras(s.root, s.scene.Path)
	if err != nil || len(saved.Saved) != 2 {
		t.Fatal("not on disk", saved, err)
	}
	press("Delete a view")
	press("Door")
	if saved, err = project.ReadCameras(s.root, s.scene.Path); err != nil || len(saved.Saved) != 1 || saved.Saved[0].Name != "View 1" {
		t.Fatal("delete", saved, err)
	}

	// The 2D view has its own.
	s.execute(keyFlat, false)
	s.openMenu(-1, center(s.viewRect(testSize)))
	menuPress(t, s, "Saved views")
	if len(s.menu.items) != 1 {
		t.Fatal("3D positions in 2D", s.menu.items)
	}
	menuPress(t, s, "Save this view")
	name("")
	s.execute(keyFlat, false)

	// A full list still fits the smallest window.
	for len(s.cameras().Saved) < maxSavedViews {
		s.saveView()
		s.execute(platform.KeyEnter, false)
	}
	small := image.Pt(960, 600)
	s.paint(small)
	s.savedViews(image.Pt(800, 500))
	s.paint(small)
	for _, b := range s.buttons {
		if !b.bounds.In(image.Rectangle{Max: small}) {
			t.Fatal("cut off", b.name, b.bounds)
		}
	}
	if !s.menu.items[0].off {
		t.Fatal("no limit")
	}
	if s.scene.Document.Revision() != revision || s.scene.Document.Dirty() {
		t.Fatal("saved views edited the scene")
	}
}
