package studio

import (
	"image"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/internal/gamepreview"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/authoring/editor/preview/control"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// numberTyper clicks and types numbers in a window of the smallest size.
type numberTyper struct {
	t    *testing.T
	e    *studio
	size image.Point
}

func (n numberTyper) spot(field string) button {
	n.t.Helper()
	n.e.paint(n.size)
	var all []string
	for _, s := range n.e.numbers.spots {
		if s.id == "/value" || slices.Contains(all, s.id) {
			n.t.Fatal("two numbers with one ID", s.id, all)
		}
		all = append(all, s.id)
	}
	for _, b := range n.e.buttons {
		if b.field == field+"/value" {
			if !b.bounds.In(image.Rectangle{Max: n.size}) || b.role != "textbox" || b.name == "" {
				n.t.Fatal("bad field", b.field, b.bounds, b.role, b.name)
			}
			return b
		}
	}
	n.t.Fatal("missing number ", field, all, n.e.status)
	return button{}
}

func (n numberTyper) open(field, text string) {
	n.t.Helper()
	n.e.hit(center(n.spot(field).bounds), n.size, false)
	if t := n.e.numbers.edit; t == nil || t.id != field+"/value" || !t.line.all {
		n.t.Fatal("did not open", field, t, n.e.status)
	}
	for _, r := range text {
		n.e.numberText(r)
	}
	n.e.paint(n.size)
	if n.e.numbers.edit == nil {
		n.t.Fatal("closed while typing", field)
	}
}

func (n numberTyper) key(k platform.Key) {
	n.e.execute(k, false)
	n.e.paint(n.size)
}

// set types a number and expects it to be taken.
func (n numberTyper) set(field, text string) {
	n.t.Helper()
	n.open(field, text)
	n.key(platform.KeyEnter)
	if t := n.e.numbers.edit; t != nil {
		n.t.Fatal(field, text, "refused", t.err)
	}
}

// refuse types a number, expects a refusal with a reason and cancels.
func (n numberTyper) refuse(field, text, why string) {
	n.t.Helper()
	n.open(field, text)
	n.key(platform.KeyEnter)
	t := n.e.numbers.edit
	if t == nil || t.err == nil || !strings.Contains(t.err.Error(), why) || t.line.text != text {
		n.t.Fatal(field, text, "not refused", t)
	}
	saveLayer(n.t, n.e, "number-"+strings.ReplaceAll(field, "/", "-")+".png")
	n.key(platform.KeyEscape)
	if n.e.numbers.edit != nil {
		n.t.Fatal("Esc left the field open")
	}
}

func TestNumberParse(t *testing.T) {
	free := number{lo: -endless, hi: endless}
	part := number{hi: 1, unit: "%"}
	whole := number{lo: 1, hi: 8, whole: true}
	for _, c := range []struct {
		n    number
		text string
		want float64
		err  string
	}{
		{free, "1.5*2", 3, ""}, {free, " -4 ", -4, ""}, {free, "", 0, "Type a number"}, {free, "abc", 0, "Type a number"},
		{free, "1/0", 0, "Type a number"}, {free, "1e39", 0, "too big"},
		{part, ".5%", .5, ""}, {part, "2", 0, "from 0 to 1"}, {part, "-1", 0, "from 0 to 1"},
		{part, "1.00000001", 1, ""},
		{whole, "2.5", 0, "whole number"}, {whole, "2*4", 8, ""}, {whole, "9", 0, "from 1 to 8"},
		{number{lo: 5, hi: endless}, "4", 0, "Type 5 or more"}, {number{lo: -endless, hi: 5}, "6", 0, "Type 5 or less"},
		{number{lo: 0, hi: endless, whole: true}, "2*1e16", 0, "too big"},
	} {
		v, err := c.n.parse(c.text)
		if (err != nil) != (c.err != "") || err != nil && !strings.Contains(err.Error(), c.err) || err == nil && v != c.want {
			t.Error(c.text, v, err)
		}
	}
}

func TestNumberIsOneUndoStep(t *testing.T) {
	a := openPlatform(t, platformMap(t))
	n := numberTyper{t, a.s, a.size}
	doc := a.s.scene.Document
	speed := func() float32 { return currentMovement(t, a).Speed }
	a.nudge("movement/open", 0, 1)
	was, revision := speed(), doc.Revision()

	// Opened and left alone, or given the same number, nothing changes.
	n.open("movement/speed", "")
	n.key(platform.KeyEnter)
	n.set("movement/speed", shortNumber(float64(was)))
	n.open("movement/speed", "3")
	n.key(platform.KeyEscape)
	if doc.Revision() != revision || doc.Dirty() {
		t.Fatal("no change made a step", a.s.status)
	}
	n.set("movement/speed", "1.5*2")
	if speed() != 3 {
		t.Fatal(speed(), a.s.status)
	}
	n.refuse("movement/speed", "1e9", "Type a number from")
	n.refuse("movement/speed", "fast", "Type a number or a sum")
	if speed() != 3 {
		t.Fatal("refused number was set")
	}
	a.key(platform.KeyZ, true, 1)
	if speed() != was || doc.Dirty() {
		t.Fatal("not one step", speed(), was)
	}
	a.key(platform.KeyY, true, 1)
	if speed() != 3 {
		t.Fatal("redo", speed())
	}
}

func currentMovement(t *testing.T, a author) map2d.Movement {
	t.Helper()
	st := a.s.store()
	obj, ok := st.Lookup(a.s.current().id)
	if !ok {
		t.Fatal("no player")
	}
	return map2d.GetMovement(st, obj)
}

func TestNumberClicksAndTab(t *testing.T) {
	a := openPlatform(t, platformMap(t))
	n := numberTyper{t, a.s, a.size}
	a.nudge("movement/open", 0, 1)
	first := n.spot("movement/speed").field
	n.open("movement/speed", "2")
	n.key(platform.KeyTab)
	if currentMovement(t, a).Speed != 2 {
		t.Fatal("Tab did not apply", a.s.status)
	}
	next := a.s.numbers.edit
	if next == nil || next.id == first || !next.line.all {
		t.Fatal("Tab did not go on", next)
	}
	a.s.access.shift = true
	n.key(platform.KeyTab)
	a.s.access.shift = false
	if a.s.numbers.edit == nil || a.s.numbers.edit.id != first {
		t.Fatal("Shift+Tab did not go back", a.s.numbers.edit)
	}
	// A click in the field moves the caret and one elsewhere applies.
	for _, r := range "44" {
		a.s.numberText(r)
	}
	n.e.paint(n.size)
	box := a.s.numbers.edit.text
	n.e.hit(image.Pt(box.Min.X, center(box).Y), n.size, false)
	if e := a.s.numbers.edit; e == nil || e.line.caret != 0 {
		t.Fatal("caret", e)
	}
	n.key(platform.KeyDelete)
	n.e.hit(center(n.spot("movement/jump_speed").bounds), n.size, false)
	if e := a.s.numbers.edit; e == nil || e.id != "movement/jump_speed/value" || currentMovement(t, a).Speed != 4 {
		t.Fatal("click elsewhere", e, currentMovement(t, a).Speed)
	}
	// With a bad number the click only says why.
	a.s.numberText('x')
	n.e.hit(center(n.spot("movement/speed").bounds), n.size, false)
	if e := a.s.numbers.edit; e == nil || e.id != "movement/jump_speed/value" || e.err == nil {
		t.Fatal("bad number left", e)
	}
	n.key(platform.KeyEscape)
}

// Nothing typed may reach a shortcut, whatever would have handled the event.
func TestNumberTakesEveryKey(t *testing.T) {
	a := openPlatform(t, platformMap(t))
	e := a.s
	a.nudge("movement/open", 0, 1)
	n := numberTyper{t, e, a.size}
	n.open("movement/speed", "")
	revision := e.scene.Document.Revision()
	reached := 0
	now := func(fn func()) { fn() }
	for key := platform.Key(1); key < 400; key++ {
		if modifiers[key] != 0 || key == platform.KeyEnter || key == platform.KeyNumpadEnter || key == platform.KeyTab || key == platform.KeyEscape {
			continue
		}
		for _, ctrl := range []bool{false, true} {
			e.ctrl = ctrl
			if ctrl && key == platform.KeyV {
				continue // the clipboard
			}
			e.numberFirst(now, core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: key})(func() { reached++ })
		}
	}
	e.ctrl = false
	for r := rune(' '); r < 127; r++ {
		e.numberFirst(now, core.InputEvent{Kind: core.InputText, X: float32(r)})(func() { reached++ })
	}
	if reached != 0 || e.numbers.edit == nil || e.scene.Document.Revision() != revision || e.play != nil || e.keysFree(false) || !e.busy() {
		t.Fatal("keys got out", reached, e.numbers.edit)
	}
	// Losing the window drops what was typed, and the rest still hears of it.
	e.numberFirst(now, core.InputEvent{Kind: core.InputFocus})(func() { reached++ })
	if reached != 1 || e.numbers.edit != nil {
		t.Fatal("focus", reached, e.numbers.edit)
	}
	e.numberFirst(now, core.InputEvent{Kind: core.InputText, X: 'p'})(func() { reached++ })
	if reached != 2 {
		t.Fatal("closed field took a key")
	}
}

func TestNumberDropsWithItsRow(t *testing.T) {
	a := openPlatform(t, platformMap(t))
	n := numberTyper{t, a.s, a.size}
	a.nudge("movement/open", 0, 1)
	n.open("movement/speed", "3")
	a.s.movementFor = [16]byte{}
	a.s.paint(a.size)
	if a.s.numbers.edit != nil || a.s.status == numberHint {
		t.Fatal("still typing", a.s.status)
	}
	// A change from elsewhere, such as the agent's, also drops the text.
	a.nudge("movement/open", 0, 1)
	n.open("movement/speed", "3")
	m := currentMovement(t, a)
	m.JumpSpeed = 9
	if err := map2d.SetMovement(a.s.scene.Document, a.s.current().id, m); err != nil {
		t.Fatal(err)
	}
	n.key(platform.KeyEnter)
	if got := currentMovement(t, a); got != m || a.s.numbers.edit != nil {
		t.Fatal(got, a.s.numbers.edit)
	}
}

func TestNumberByKeyboard(t *testing.T) {
	a := openPlatform(t, platformMap(t))
	a.nudge("movement/open", 0, 1)
	s := accessSnapshot(t, a.s)
	found := false
	for _, c := range s.Controls {
		found = found || c.ID == "movement/speed/value" && c.Role == "textbox"
	}
	if !found {
		t.Fatal("no text field in the access tree")
	}
	a.s.execute(platform.KeyEnter, true)
	for range 200 {
		if a.s.access.focus == "movement/speed/value" {
			break
		}
		a.key(platform.KeyTab, false, 1)
	}
	a.key(platform.KeyEnter, false, 1)
	if a.s.numbers.edit == nil {
		t.Fatal("Enter did not open", a.s.access.focus)
	}
	a.s.numberText('2')
	a.key(platform.KeyEnter, false, 1)
	if currentMovement(t, a).Speed != 2 || a.s.access.focus != "movement/speed/value" {
		t.Fatal(currentMovement(t, a).Speed, a.s.access.focus)
	}
}

func TestNumberRouteAndPolygon(t *testing.T) {
	a := openPlatform(t, platformMap(t))
	n := numberTyper{t, a.s, a.size}
	doc := a.s.scene.Document
	n.set("route/ticks", "6*7")
	if r, err := map2d.ReadRoute(doc); err != nil || r[0].Ticks != 42 {
		t.Fatal(r, err)
	}
	n.refuse("route/ticks", "0", "Type a number from 1 to")
	n.refuse("route/ticks", "1e6", "Type a number from 1 to")
	a.key(platform.KeyZ, true, 1)
	if doc.Dirty() {
		t.Fatal("route undo")
	}
	a.pick(7, 1)
	a.nudge("polygon/enabled", 0, 1)
	before := selectedPolygon(t, a)
	n.set("polygon/x", "-0.75 m")
	if got := selectedPolygon(t, a); got.P0[0] != -.75 || got.P0[1] != before.P0[1] {
		t.Fatal(got)
	}
	a.key(platform.KeyZ, true, 1)
	if got := selectedPolygon(t, a); got != before {
		t.Fatal("polygon undo", got)
	}
	// A corner that would fold the shape is refused with a reason.
	n.refuse("polygon/x", "50", "stay convex")
	if got := selectedPolygon(t, a); got != before {
		t.Fatal("refused corner moved", got)
	}
}

// Play shows the position too, and changes only the copy.
func TestNumberPosition(t *testing.T) {
	e := exampleStudio(t)
	n := numberTyper{t, e, image.Pt(960, 600)}
	e.paint(n.size)
	was := e.current().local
	if err := e.positionNumber(e.current(), 1).set(2.5); err != nil || e.current().local[1] != 2.5 {
		t.Fatal(e.current().local, err)
	}
	e.execute(platform.KeyZ, true)
	if e.current().local != was {
		t.Fatal("undo", e.current().local, was)
	}
	n.key(keyPlay)
	if e.play == nil {
		t.Fatal(e.status)
	}
	for _, b := range e.buttons {
		if b.field == slotID(positionX) {
			e.hit(center(b.bounds), n.size, false)
			e.release()
			break
		}
	}
	typeText(e, "-4")
	e.execute(platform.KeyEnter, false)
	if e.current().local[0] != -4 {
		t.Fatal(e.current().local, e.status)
	}
	n.key(keyPlay)
	if e.current().local != was || e.scene.Document.Dirty() {
		t.Fatal("Play changed the scene", e.current().local)
	}
}

func TestNumberGameplay(t *testing.T) {
	e, click, _ := logicStudio(t, false)
	click("open", 0)
	click("switch", 0)
	click("node/4", 0)
	click("mode", 0)
	n := numberTyper{t, e, image.Pt(960, 600)}
	e.paint(n.size)
	before, _ := e.logicGraph()
	var fields []string
	for _, s := range e.numbers.spots {
		fields = append(fields, s.id)
	}
	if len(fields) == 0 {
		t.Fatal("no number in the graph")
	}
	field := strings.TrimSuffix(fields[0], "/value")
	n.set(field, "2+1")
	after, _ := e.logicGraph()
	if after.Nodes == before.Nodes {
		t.Fatal(field, "unchanged", e.status)
	}
	e.execute(platform.KeyZ, true)
	if got, _ := e.logicGraph(); got.Nodes != before.Nodes {
		t.Fatal("undo", got)
	}
}

func TestNumberPreviews(t *testing.T) {
	e, click := projectPanel(t)
	n := numberTyper{t, e, image.Pt(960, 600)}
	e.openCamera()
	click("preview/add")
	n.set("preview/priority", "-3")
	n.set("preview/shutter", "125")
	n.set("preview/ev", "0.5+0.25")
	if !e.previewDoc.dirty {
		t.Fatal("not marked as changed")
	}
	n.refuse("preview/shutter", "0", "Type 1 or more")
	n.refuse("preview/priority", "1.5", "whole")
	click("preview/save")
	click("preview/close")
	e.openEffects()
	click("preview/copy")
	click("preview/source")
	for field, text := range map[string]string{"delay": "30", "tick": "12", "lifetime": "1.5 s", "lift": "-2", "gravity": "-9.8", "trail": "40", "count": "3*4", "distance": "80 m", "weight": "50%", "key": "2"} {
		n.set("preview/"+field, text)
	}
	n.refuse("preview/count", "257", "from 1 to 256")
	n.refuse("preview/weight", "4", "from 5 to 100")
	click("preview/save")
	if e.previewDoc.dirty {
		t.Fatal(e.previewDoc.message)
	}
}

func TestNumberSurface(t *testing.T) {
	e, click, _ := surfacePanel(t)
	n := numberTyper{t, e, image.Pt(960, 600)}
	click("film")
	n.set("surface/film-strength", "35%")
	n.set("surface/film-thickness", "1234")
	n.set("surface/film-ior", "1.77")
	o := e.surfaceEditor.doc.Values().Optics
	if o.Film != .35 || o.FilmThickness != 1234 || o.FilmIOR != 1.77 {
		t.Fatalf("%+v", o)
	}
	n.refuse("surface/film-ior", "4", "from 1 to 3")
	click("undo")
	if got := e.surfaceEditor.doc.Values().Optics; got.FilmIOR == 1.77 || got.FilmThickness != 1234 {
		t.Fatalf("undo %+v", got)
	}
	click("add")
	n.set("surface/value", "0.5*0.75")
	if g := e.surfaceEditor.doc.Graph(); len(g.Nodes) != 1 || g.Nodes[0].Value != .375 {
		t.Fatalf("%+v", g)
	}
	click("undo")
	if g := e.surfaceEditor.doc.Graph(); len(g.Nodes) != 1 || g.Nodes[0].Value == .375 {
		t.Fatalf("undo %+v", g)
	}
	n.refuse("surface/value", "x", "Type a number")
}

func TestNumberCharacter(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	n := numberTyper{t, a.s, a.size}
	c := &a.s.char
	a.key(platform.KeyO, false, 1)
	n.set("camera/yaw", "-90")
	n.set("camera/pitch", "12")
	n.set("camera/distance", "100*2")
	if cam := c.mesh.camera; cam.yaw != 270 || cam.pitch != 12 || cam.distance != 4 {
		t.Fatalf("%+v", cam)
	}
	n.refuse("camera/distance", "500", "from 12.5 to 400")
	a.key(platform.KeyO, false, 1)
	a.key(platform.KeyH, false, 1)
	n.set("light/pitch", "-12.5")
	if l := c.mesh.lighting.settings(); l.pitch != -12.5 {
		t.Fatal(l)
	}
	n.set("light/yaw", "270")
	if l := c.mesh.lighting.settings(); l.yaw != -90 {
		t.Fatal(l)
	}
	n.refuse("light/ambient", "120", "from 0 to 100")
	a.key(platform.KeyH, false, 1)

	a.key(platform.KeyI, false, 1)
	a.key(platform.KeyEnter, false, 1)
	a.key(platform.KeyF, false, 1)
	a.key(platform.KeyPageDown, false, 2)
	before := c.ed.Records()
	n.set("pose/weight", "0.4/2")
	if k := c.pose.cue(); math.Abs(k.Weight-.2) > 1e-9 || c.ed.Records() != before+1 {
		t.Fatal(k, a.s.status)
	}
	n.set("pose/blend", "65 ms")
	if b := c.pose.sample.Line().Script.Speech.Blend; b.Milliseconds() != 65 {
		t.Fatal(b)
	}
	n.refuse("pose/weight", "1.5", "from 0 to 1")
	n.set("pose/frame", "5")
	if got := nearestFrame(c.pose.sample.Cursor(), c.pose.sample.Line().FPS); got != 5 {
		t.Fatal("frame", got)
	}
}

func TestNumberClipKey(t *testing.T) {
	a := hopTimeline(t)
	n := numberTyper{t, a.s, a.size}
	c := &a.s.char
	a.key(platform.KeyR, false, 1)
	a.key(platform.KeyPageDown, false, 1)
	_, pitch, roll := c.pose.clipKey().RotationDegrees()
	records := c.ed.Records()
	n.set("pose/rotation/yaw", "15*2")
	y, p, r := c.pose.clipKey().RotationDegrees()
	if math.Abs(y-30) > 1e-3 || math.Abs(p-pitch) > 1e-3 || math.Abs(r-roll) > 1e-3 || c.ed.Records() != records+1 {
		t.Fatal(y, p, r)
	}
	n.refuse("pose/rotation/pitch", "91", "from -90 to 90")
}

func TestNumberSkeleton(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	n := numberTyper{t, a.s, a.size}
	c := &a.s.char
	a.key(platform.KeyI, false, 1)
	a.key(platform.KeyEnter, false, 1)
	a.key(platform.KeyR, false, 1)
	n.set("rig/length", "110")
	records := c.ed.Records()
	n.refuse("rig/length", "0", "above 0")
	n.refuse("rig/length", "-5", "above 0")
	a.nudge("rig/hierarchy", 0, 1)
	n.set("rig/rest/Yaw", "40")
	n.set("rig/rest/Pitch", "-25")
	n.set("rig/rest/Roll", "12")
	n.set("rig/rest/X", "0.25")
	node, ok := c.ed.Assembly().Skeletons["mesh/guide.gltf"].Joint(c.rig.joint)
	if !ok {
		t.Fatal(c.rig.joint)
	}
	got, ok := restAngles(node)
	for i, want := range []float64{40, -25, 12} {
		if !ok || math.Abs(got[i]-want) > .01 {
			t.Fatal(got, a.s.status)
		}
	}
	if node.Bind[12] != .25 || c.ed.Records() != records+4 {
		t.Fatal(node.Bind, c.ed.Records()-records)
	}
}

func TestNumberMachine(t *testing.T) {
	a := hopTimeline(t)
	a.key(platform.KeyEscape, false, 1)
	n := numberTyper{t, a.s, a.size}
	machineClick(a, "open")
	v := a.s.char.machine
	n.set("machine/fade", "4*3")
	if v.Transitions[v.edge].Fade != 12 {
		t.Fatal(v.Transitions[v.edge])
	}
	n.refuse("machine/exit", "65536", "from 0 to 65535")
	if n := len(v.Transitions); n > 1 {
		moved := v.Transitions[v.edge]
		to := "1"
		if v.edge == 0 {
			to = "2"
		}
		numberTyper{t, a.s, a.size}.set("machine/priority", to)
		if len(v.Transitions) != n || v.Transitions[v.edge].To != moved.To || v.Transitions[v.edge].Fade != 12 {
			t.Fatal("order", v.edge, v.Transitions)
		}
	}
	a.s.paint(a.size)
	for _, s := range a.s.numbers.spots {
		t.Log(s.id, s.n.name)
	}
}

func TestNumberImpostor(t *testing.T) {
	e, _ := fieldStudio(t)
	e.execute(platform.KeyI, true)
	n := numberTyper{t, e, image.Pt(960, 600)}
	press := func(field string) {
		t.Helper()
		e.parts.top = 0
		for more := true; more; more = e.rollParts(1) {
			e.paint(n.size)
			for _, b := range e.buttons {
				if b.field == field {
					if field == "impostor/make" {
						e.hit(center(b.bounds), n.size, false)
					}
					return
				}
			}
		}
		t.Fatal("missing", field)
	}
	press("impostor/make")
	press("impostor/distance/value")
	n.set("impostor/distance", "37.5 m")
	if got := e.current().impostor; got != 37.5 {
		t.Fatal(got, e.status)
	}
	n.refuse("impostor/distance", "4", "5 or more")
}

func TestNumberWorkerLimits(t *testing.T) {
	e := exampleStudio(t)
	e.game.host = &gamepreview.Host{}
	defer func() { e.game.host = nil }()
	m := &e.game.workers
	n := numberTyper{t, e, image.Pt(960, 600)}
	m.sync(gamepreview.Status{PID: 1, Workers: []control.Status{{ID: "game.agent", PID: 2, ResidentLimit: 64 << 20, VirtualLimit: 2048 << 20, Sampled: true, CanLimit: true}}})
	e.paint(n.size)
	n.set("worker/game.agent/Resident budget", "100.5 MiB")
	if m.rss != 100<<20+1<<19 {
		t.Fatal(m.rss)
	}
}

func TestRestTurn(t *testing.T) {
	// AdjustRest multiplies the joint by the turn from the right.
	for _, to := range [][3]float64{{30, 0, 0}, {-120, 45, 10}, {0, 0, 170}, {80, -60, -20}} {
		from := [3]float64{25, -35, 50}
		d := restTurn(from, to)
		if same := restTurn(from, from); math.Abs(float64(same.Yaw))+math.Abs(float64(same.Pitch))+math.Abs(float64(same.Roll)) > 1e-5 {
			t.Fatal("same angles turn", same)
		}
		var n character.RigNode
		n.Bind = restMatrix(from).Mul4(restMatrix([3]float64{deg(d.Yaw), deg(d.Pitch), deg(d.Roll)}))
		got, ok := restAngles(n)
		for i := range got {
			if !ok || math.Abs(got[i]-to[i]) > .01 {
				t.Fatal(to, got)
			}
		}
	}
}

func deg(v float32) float64 { return float64(v) * 180 / math.Pi }
