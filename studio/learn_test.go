package studio

import (
	"go/ast"
	"go/parser"
	"go/token"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/editor/project"
)

func TestNewSceneHasFloorCubeAndSun(t *testing.T) {
	e := hierarchyStudio(t)
	if err := project.CreateScene(e.root, "fresh.scene"); err != nil {
		t.Fatal(err)
	}
	e.showScene("fresh.scene")
	var names []string
	for _, n := range e.nodes {
		names = append(names, n.name)
		if n.name == "Floor" && (n.mesh.Color[0] > .3 || n.pose.Position[1] != floorLevel) {
			t.Error("the floor is too light, or not at the height of the grid", n.mesh.Color, n.pose.Position)
		}
	}
	if s := strings.Join(names, " "); len(names) != 3 || !strings.Contains(s, "Floor") || !strings.Contains(s, "Cube") || !strings.Contains(s, "Sun") {
		t.Fatal(names, e.status)
	}
	if e.scene.Document.Dirty() {
		t.Fatal("a new scene has nothing to save")
	}
}

// A line of the grid at the height of a floor would show through it.
func TestGridStaysUnderAFloor(t *testing.T) {
	e := hierarchyStudio(t)
	st, _ := world.StoreOf(e.view.w)
	top := func(i int) float32 {
		tr := st.Get(e.view.grid[i], world.TransformComponentID).(*world.Transform)
		return tr.Position[1] + tr.Scale[1]
	}
	slab := top(0)
	for i := 1; i < len(e.view.grid); i++ {
		if y := top(i); y > floorLevel-.0015 || y < slab+.0015 {
			t.Fatalf("line %d ends at %v, the slab at %v", i, y, slab)
		}
	}
	if d := abs(top(2) - top(1)); d < .0005 {
		t.Fatal("lines that cross end at the same height")
	}
}

func TestAddFloorIsDarkAndOneStep(t *testing.T) {
	e := hierarchyStudio(t)
	n := len(e.nodes)
	addObject(t, e, "Floor")
	if len(e.nodes) != n+1 || e.current().mesh.Color[0] > .3 {
		t.Fatal(len(e.nodes), e.current().mesh.Color)
	}
	e.execute(platform.KeyZ, true)
	if len(e.nodes) != n {
		t.Fatal("more than one step")
	}
}

func TestTourStepsAreDoneByDoing(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	e.greet()
	if !e.tour.on {
		t.Fatal("no tour on the first launch")
	}
	at := func(step int, what string) {
		t.Helper()
		e.stepTour()
		if e.tour.step != step {
			t.Fatalf("%s: step %d, want %d", what, e.tour.step, step)
		}
	}
	at(tourTurn, "nothing done")
	e.view.yaw += .4
	e.look = &lookDrag{}
	at(tourTurn, "still turning")
	e.look = nil
	at(tourAdd, "turned")

	selectObjects(t, e, 4)
	e.execute(platform.KeyLeft, false)
	at(tourAdd, "moved instead of added")
	addObject(t, e, "Cube")
	e.execute(platform.KeyZ, true)
	at(tourAdd, "added and undone")
	addObject(t, e, "Cube")
	at(tourMove, "added")
	e.execute(platform.KeyLeft, false)
	at(tourValue, "moved")
	if err := e.scene.Document.Edit("Set color", core.SetField(e.current().id, gfx.MeshInstanceComponentID, 3, core.Vec4Value([4]float32{1, 0, 0, 1}))); err != nil {
		t.Fatal(err)
	}
	at(tourPlay, "changed a value")
	e.execute(keyPlay, false)
	at(len(tourSteps), "pressed Play")
	e.execute(keyPlay, false)
	clickField(t, e, "tour/next")
	if e.tour.on || !e.prefs.TourDone {
		t.Fatal("the tour did not end", e.tour, e.prefs.TourDone)
	}
	e.greet()
	if e.tour.on {
		t.Fatal("the tour came back by itself")
	}
	e.runCommand(findCommand(commandTable, "help.tour"))
	if !e.tour.on || e.tour.step != 0 {
		t.Fatal("the menu does not start it again")
	}
}

func TestTourSkipAndClose(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	e.greet()
	clickField(t, e, "tour/next")
	if e.tour.step != tourAdd {
		t.Fatal("not skipped")
	}
	// A press on the card must not reach the scene behind it.
	selectObjects(t, e, 4)
	e.paint(testSize)
	for _, b := range e.buttons {
		if b.field == "tour/card" {
			e.hit(b.bounds.Min.Add(image.Pt(5, 45)), testSize, false)
			if e.drag != nil || e.pendingPick != nil || e.none() {
				t.Fatal("the card let the press through")
			}
		}
	}
	clickField(t, e, "tour/close")
	if e.tour.on || !e.prefs.TourDone {
		t.Fatal("not closed")
	}
	e.execute(keyPlay, false)
	if e.play == nil || e.canTour() == nil {
		t.Fatal("a tour cannot start during Play")
	}
	e.execute(keyPlay, false)
}

func TestTourFitsTheSmallestWindow(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	small := image.Pt(960, 600)
	for step := range len(tourSteps) + 1 {
		e.tour = tour{on: true, step: step, from: e.tourMark()}
		e.paint(small)
		found := false
		for _, b := range e.buttons {
			if strings.HasPrefix(b.field, "tour/") {
				found = true
				if !b.bounds.In(e.viewRect(small)) {
					t.Error("outside the view", step, b.field, b.bounds)
				}
			}
		}
		if !found {
			t.Error("no card in step", step)
		}
	}
	e.tour.step = tourAdd
	e.execute(keyFlat, false)
	if s := e.tourText(); !strings.Contains(s, "Choose 3D") {
		t.Error(s)
	}
}

func TestDisabledControlsSayWhy(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	e.paint(testSize)
	seen := 0
	for _, b := range e.buttons {
		if !b.disabled || b.role == "progressbar" {
			continue
		}
		seen++
		if b.unavailable == nil || !strings.Contains(b.tip, "\n") {
			t.Errorf("%s (%s) does not say why it is off", b.name, b.field)
		}
	}
	if seen == 0 {
		t.Fatal("nothing is off")
	}
	for _, field := range []string{"view/Character", "view/Screen"} {
		clickField(t, e, field)
		if e.status != e.failed || !strings.Contains(e.status, "Project settings") || !e.tips.shown {
			t.Error(field, e.status, e.tips.shown)
		}
		e.tips.hide(e)
	}
	if len(e.out.events) != 0 {
		t.Error("a refusal is no problem of the project", e.out.events)
	}
}

func TestMenuRowsSayWhy(t *testing.T) {
	e := hierarchyStudio(t)
	n := len(e.nodes)
	selectObjects(t, e, 1, 4)
	open := map[string]func(){
		"object": func() { e.openMenu(e.selected, image.Pt(500, 300)) },
		"place":  func() { e.openMenu(-1, image.Pt(500, 300)) },
		"views":  func() { e.savedViews(image.Pt(500, 300)) },
		"add":    func() { e.addMenu(image.Pt(300, 300)) },
	}
	for name, fn := range open {
		fn()
		e.paint(testSize)
		if e.menu == nil {
			t.Fatal("no menu", name)
		}
		for _, b := range e.buttons {
			if b.disabled && b.unavailable == nil {
				t.Errorf("%s: %q does not say why it is off", name, b.name)
			}
		}
		e.closeMenu()
	}
	e.openMenu(e.selected, image.Pt(500, 300))
	e.paint(testSize)
	found := false
	for _, b := range e.buttons {
		if b.name != "Paste here" {
			continue
		}
		found = true
		e.hit(center(b.bounds), testSize, false)
		if !b.disabled || e.menu == nil || !e.tips.shown || !strings.Contains(e.status, "Copy an object") {
			t.Fatal(b.disabled, e.menu == nil, e.tips.shown, e.status)
		}
		e.mouse = center(b.bounds)
		e.paint(testSize)
		e.stepTip(time.Now(), false)
		if !e.tips.shown || e.tips.at.r != b.bounds {
			t.Fatal("the tip of the row went away")
		}
		break
	}
	if !found || len(e.nodes) != n || e.scene.Document.Dirty() {
		t.Fatal("no Rename, or a row that is off changed the scene")
	}
}

// effective is the key each command has with a preset.
func effective(p keyPreset, c *command) chord {
	if key, ok := p.keys[c.id]; ok {
		return key
	}
	return c.key
}

func TestKeyPresetsHaveNoClash(t *testing.T) {
	names := map[string]bool{}
	for _, p := range keyPresets {
		names[p.name] = true
		for id, key := range p.keys {
			c := findCommand(commandTable, id)
			if c == nil {
				t.Errorf("%s: no command %s", p.name, id)
				continue
			}
			if c.key == key {
				t.Errorf("%s: %s has %s already", p.name, id, key)
			}
			if err := key.free(); err != nil {
				t.Errorf("%s: %s: %v", p.name, id, err)
			}
		}
		for i := range commandTable {
			c := &commandTable[i]
			key := effective(p, c)
			for j := range commandTable[:i] {
				if o := &commandTable[j]; key.key != 0 && o.shares(c) && effective(p, o) == key {
					t.Errorf("%s: %s and %s both have %s", p.name, o.id, c.id, key)
				}
			}
		}
		s := DefaultSettings()
		s.Shortcuts = formatShortcuts(p.keys)
		if err := s.validate(); err != nil {
			t.Error(p.name, err)
		}
		if back, err := parseShortcuts(s.Shortcuts); err != nil || formatShortcuts(back) != s.Shortcuts {
			t.Error(p.name, err, s.Shortcuts)
		}
	}
	if !names["Blender"] || !names["Unity"] {
		t.Error(names)
	}
}

func TestKeyPresetsWork(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	const row = "sheet/key-presets/preset/"
	choose := func(name string) {
		t.Helper()
		e.openKeyPresets()
		clickField(t, e, row+name)
	}
	press := func(key platform.Key, ctrl, shift bool) {
		t.Helper()
		e.access.shift = shift
		if !e.pressKey(key, ctrl) {
			e.execute(key, ctrl)
		}
		e.access.shift = false
	}
	choose("Unity")
	e.closeSheet()
	if e.keyPreset() != 2 {
		t.Fatal(e.prefs.Shortcuts, e.status)
	}
	selectObjects(t, e, 4)
	yaw := e.view.yaw
	press(platform.KeyE, false, false)
	if e.handles != turnHandles || e.view.yaw != yaw {
		t.Fatal("E does not turn", e.handles)
	}
	press(platform.KeyP, true, false)
	if e.play == nil {
		t.Fatal("Ctrl+P does not play", e.status)
	}
	press(platform.KeyP, true, false)

	choose("Blender")
	e.closeSheet()
	n := len(e.nodes)
	selectObjects(t, e, 4)
	press(platform.KeyD, false, true)
	if len(e.nodes) != n+1 {
		t.Fatal("Shift+D does not duplicate", e.status)
	}
	press(platform.KeyX, false, false)
	if len(e.nodes) != n {
		t.Fatal("X does not delete", e.status)
	}
	press(platform.KeyF1+2, false, false)
	if e.sheet == nil || e.sheet.name != "commands" {
		t.Fatal("F3 does not search")
	}
	selectObjects(t, e, 4)
	if e.pressKey(platform.KeyX, false) || len(e.nodes) != n {
		t.Fatal("a preset key worked while a text field had the keyboard")
	}
	e.closeSheet()

	// Keys of the user's own are only replaced after a second press.
	s := e.personal()
	s.Shortcuts = "edit.duplicate Ctrl+K"
	e.change(s)
	choose("Trogon Studio")
	if e.prefs.Shortcuts == "" || e.sheet.problem == "" {
		t.Fatal("replaced the user's keys without a question")
	}
	clickField(t, e, row+"Trogon Studio")
	if e.prefs.Shortcuts != "" {
		t.Fatal("not replaced", e.prefs.Shortcuts)
	}
	e.closeSheet()

	// F3 may have another meaning in the settings.
	s = e.personal()
	s.SaveKey = 3
	e.change(s)
	choose("Blender")
	if e.prefs.Shortcuts != "" || !strings.Contains(e.sheet.problem, "F3") {
		t.Fatal("clash with a function key", e.prefs.Shortcuts, e.sheet.problem)
	}
}

// anchors are the headings of a Markdown file as the docs site names them.
func anchors(t *testing.T, file string) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../docs", file+".md"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{"": true}
	for line := range strings.Lines(string(data)) {
		if title := strings.TrimLeft(line, "#"); title != line && strings.HasPrefix(title, " ") {
			out[strings.Map(func(r rune) rune {
				switch {
				case r == ' ':
					return '-'
				case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
					return unicode.ToLower(r)
				}
				return -1
			}, strings.TrimSpace(title))] = true
		}
	}
	return out
}

func TestHelpPagesExist(t *testing.T) {
	pages := map[string]manualPage{"start": manualStart, "scene camera": (&studio{}).manualFor("Camera")}
	for title, m := range manualPages {
		pages[title] = m
	}
	for title, m := range pages {
		if !anchors(t, m.file)[m.heading] {
			t.Errorf("%s: docs/%s.md has no heading #%s", title, m.file, m.heading)
		}
	}
	if got := manualPages["Inputs"].address(); got != "https://trogonengine.github.io/docs/editor/animation-graph/#author-a-machine" {
		t.Error(got)
	}
}

// Every panel with a fixed title has a page of its own.
func TestEveryPanelHasHelp(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	seen := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 3 {
				return true
			}
			name := ""
			switch fn := call.Fun.(type) {
			case *ast.SelectorExpr:
				name = fn.Sel.Name
			case *ast.Ident:
				name = fn.Name
			}
			lit, ok := call.Args[1].(*ast.BasicLit)
			if name != "panel" || !ok {
				return true
			}
			title, _ := strconv.Unquote(lit.Value)
			seen++
			if _, ok := manualPages[title]; !ok {
				t.Errorf("%s: panel %q has no manual page", file, title)
			}
			return true
		})
	}
	if seen < 25 {
		t.Fatal("found only", seen)
	}
}

func TestHelpOpensOnlyOnAPress(t *testing.T) {
	e := hierarchyStudio(t)
	writable(e)
	var opened []string
	e.browse = func(address string) error { opened = append(opened, address); return nil }
	for _, size := range []image.Point{testSize, {X: 960, Y: 600}} {
		e.paint(size)
		for _, b := range e.buttons {
			if !strings.Contains(b.field, "help/") {
				continue
			}
			for _, o := range e.buttons {
				if o.field != b.field && o.bounds.Overlaps(b.bounds) {
					t.Error(size, b.field, "overlaps", o.field)
				}
			}
		}
	}
	if len(opened) != 0 {
		t.Fatal("opened without a press", opened)
	}
	clickField(t, e, "help/Hierarchy")
	clickField(t, e, "help/Inspector")
	e.openOutput(logTab)
	clickField(t, e, "output/help/Log")
	e.runCommand(findCommand(commandTable, "help.docs"))
	want := manualSite + "getting-started/"
	if s := strings.Join(opened, " "); s != want+"#objects "+want+"#components "+want+"#problems-and-log "+want {
		t.Fatal(s)
	}
	e.browse = func(string) error { return os.ErrNotExist }
	clickField(t, e, "help/Hierarchy")
	if e.status != e.failed || !strings.Contains(e.status, want) {
		t.Fatal("a failure must show the address", e.status)
	}
}

func TestEmptyPanelsSayWhatToDo(t *testing.T) {
	o := output{level: logInfo}
	if s := o.emptyLog(); !strings.Contains(s, "Press Play") {
		t.Error(s)
	}
	o.find.text = "x"
	if s := o.emptyLog(); !strings.Contains(s, "fewer") {
		t.Error(s)
	}
	if s := (&sheet{text: "zz"}).emptySheet(); !strings.Contains(s, "another word") {
		t.Error(s)
	}
}

func TestCharacterControlsSayWhy(t *testing.T) {
	for _, tool := range []platform.Key{0, platform.KeyK, platform.KeyF, platform.KeyR, platform.KeyG, platform.KeyI, platform.KeyO} {
		e := openCharacterForTest(t, "guide.character").s
		if tool != 0 {
			e.execute(tool, false)
		}
		e.paint(testSize)
		for _, b := range e.buttons {
			if b.disabled && b.role != "progressbar" && b.unavailable == nil {
				t.Errorf("tool %s: %q (%s) does not say why it is off", chord{key: tool}, b.name, b.field)
			}
		}
	}
}
