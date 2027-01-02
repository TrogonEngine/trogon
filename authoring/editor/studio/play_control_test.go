package studio

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/internal/gamepreview"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core"
	contract "github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/window"
)

func docBytes(t *testing.T, s *studio) []byte {
	t.Helper()
	data, err := s.scene.Document.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func addTestPart(t *testing.T, s *studio, c core.ComponentID) {
	t.Helper()
	ct, ok := s.store().Types().ByID(c)
	if !ok {
		t.Fatal("no such part", c)
	}
	s.addPart(ct)
	if obj, _ := s.store().Lookup(s.current().id); !s.store().Has(obj, c) {
		t.Fatal(s.status)
	}
}

func TestPauseAndStep(t *testing.T) {
	s := hierarchyStudio(t)
	if s.pressKey(platform.KeySpace, false); s.held || !strings.Contains(s.status, "press Play first") {
		t.Fatal("paused without Play", s.status)
	}
	s.execute(keyPlay, false)
	s.advance(2)
	clickField(t, s, "play/pause")
	s.advance(5)
	if !s.held || s.play.Tick != 2 {
		t.Fatal("pause", s.play.Tick)
	}
	clickField(t, s, "play/step")
	if !s.held || s.play.Tick != 3 {
		t.Fatal("one frame", s.play.Tick)
	}
	if !s.pressKey(platform.KeyPeriod, false) || s.play.Tick != 4 {
		t.Fatal("step key", s.play.Tick)
	}
	s.pressKey(platform.KeySpace, false)
	s.advance(1)
	if s.held || s.play.Tick != 5 {
		t.Fatal("go on")
	}
	if s.pressKey(platform.KeyPeriod, false); s.play.Tick != 5 || !strings.Contains(s.status, "pause first") {
		t.Fatal("step while running", s.status)
	}
	s.hold(true)
	s.execute(keyPlay, false)
	s.execute(keyPlay, false)
	if s.play == nil || s.held {
		t.Fatal("a new Play must run")
	}
}

func TestKeepPlayChanges(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 4)
	before := docBytes(t, s)
	s.execute(keyPlay, false)
	s.execute(platform.KeyRight, false) // by hand
	st := s.play.Store()
	other, _ := st.Lookup(worldtest.ID(2))
	st.Get(other, world.TransformComponentID).(*world.Transform).Scale = vec{3, 3, 3} // the game
	parent, child := uuid.NewV4(), uuid.NewV4()
	for i, id := range []uuid.UUID{parent, child} {
		obj, err := st.Spawn(id)
		if err != nil {
			t.Fatal(err)
		}
		st.Add(obj, world.TransformComponentID)
		if i == 1 {
			c, _ := st.Add(obj, world.ParentComponentID)
			c.(*world.Parent).Entity = parent
		}
	}
	gone, _ := st.Lookup(worldtest.ID(3))
	if err := st.Destroy(gone); err != nil {
		t.Fatal(err)
	}
	s.execute(keyPlay, false)
	if s.play != nil || !bytes.Equal(before, docBytes(t, s)) {
		t.Fatal("Stop changed the scene")
	}
	if s.kept == nil || s.kept.yours != 1 || len(s.kept.list) != 5 {
		t.Fatalf("changes %+v", s.kept)
	}
	clickField(t, s, "play/keep")
	if s.sheet == nil || !bytes.Equal(before, docBytes(t, s)) {
		t.Fatal("the list must only ask")
	}
	at := -1
	for i, c := range s.kept.list {
		if c.on != (c.group == groupYours) {
			t.Fatal("chosen by itself", c)
		}
		if c.spawned == child {
			at = i
		}
	}
	s.kept.choose(at, true)
	if i := slices.IndexFunc(s.kept.list, func(c playChange) bool { return c.spawned == parent }); !s.kept.list[i].on {
		t.Fatal("a child needs its parent")
	}
	s.kept.chooseAll("", true)
	steps := s.scene.Document.Revision()
	s.keepChanges()
	edit, _ := world.StoreOf(s.scene.Document.World())
	place := func(id uuid.UUID) *world.Transform {
		obj, ok := edit.Lookup(id)
		if !ok {
			t.Fatal("lost", id, s.status, s.sheet)
		}
		return edit.Get(obj, world.TransformComponentID).(*world.Transform)
	}
	if place(worldtest.ID(4)).Position != (vec{-1.75, 1, 0}) || place(worldtest.ID(2)).Scale != (vec{3, 3, 3}) || edit.Len() != 5 || s.sheet != nil || s.kept != nil {
		t.Fatal("kept", place(worldtest.ID(4)), edit.Len(), s.status)
	}
	if _, ok := edit.Lookup(parent); ok || s.scene.Document.Revision() == steps {
		t.Fatal("a kept object needs an ID of its own")
	}
	s.execute(platform.KeyZ, true)
	if !bytes.Equal(before, docBytes(t, s)) {
		t.Fatal("one undo must take all of it back")
	}
}

func TestDiscardPlayChanges(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 4)
	before := docBytes(t, s)
	play := func() {
		s.execute(keyPlay, false)
		s.execute(platform.KeyRight, false)
		s.execute(keyPlay, false)
	}
	play()
	s.changesSheet()
	s.paint(testSize)
	i := slices.IndexFunc(s.sheet.foot, func(it popupItem) bool { return it.label == "Discard all" })
	s.sheet.foot[i].do()
	if s.kept != nil || s.sheet != nil || !bytes.Equal(before, docBytes(t, s)) {
		t.Fatal("discard")
	}
	// An edit of the same field after Stop wins.
	play()
	s.execute(platform.KeyUp, false)
	edited := docBytes(t, s)
	s.changesSheet()
	if c := s.kept.list[0]; c.on || c.off == "" {
		t.Fatal("a newer edit must not be replaced", c)
	}
	s.keepChanges()
	if !bytes.Equal(edited, docBytes(t, s)) {
		t.Fatal("kept over a newer edit")
	}
	s.closeSheet()
	s.execute(keyPlay, false)
	if s.kept != nil {
		t.Fatal("the next Play forgets the last one")
	}
	if s.changesSheet(); s.sheet != nil {
		t.Fatal("list while playing")
	}
	// Nothing changed: nothing to ask.
	s.execute(keyPlay, false)
	if s.kept != nil || !strings.Contains(fmt.Sprint(s.canKeepChanges()), "changed nothing") {
		t.Fatal("empty Play", s.kept)
	}
}

func TestPlayFromView(t *testing.T) {
	s := hierarchyStudio(t)
	if s.playHere(); s.play != nil || !strings.Contains(s.status, "add a player") {
		t.Fatal("nothing to start with", s.status)
	}
	selectObjects(t, s, 4)
	addTestPart(t, s, gfx.CameraComponentID)
	s.view.focus, s.view.yaw = vec{5, 0, 5}, 1
	before := docBytes(t, s)
	s.playHere()
	if s.play == nil || s.from != nil {
		t.Fatal(s.status)
	}
	st := s.play.Store()
	obj, _ := st.Lookup(worldtest.ID(4))
	tr := st.Get(obj, world.TransformComponentID).(*world.Transform)
	if tr.Position.Sub(s.view.stand()).Len() > .001 || !tr.Rotation.ApproxEqualThreshold(s.view.rotation(), .001) || !bytes.Equal(before, docBytes(t, s)) {
		t.Fatal("camera", tr, s.view.stand())
	}
	s.execute(keyPlay, false)
	s.execute(keyPlay, false)
	obj, _ = s.play.Store().Lookup(worldtest.ID(4))
	if p := s.play.Store().Get(obj, world.TransformComponentID).(*world.Transform).Position; p != (vec{-2, 1, 0}) {
		t.Fatal("a plain Play starts where the scene says", p)
	}
}

func TestLogStore(t *testing.T) {
	var l logStore
	w := l.writer("Game")
	fmt.Fprint(w, "first\nsec")
	fmt.Fprint(w, "ond\n", strings.Repeat("é", maxLogLine), "\ntime=1 level=WARN msg=\"low fuel\" left=3\n2026/01/02 03:04:05 ERROR bad\npanic: no\n\tstack\n")
	all, _ := l.find(logInfo, "")
	if len(all) != 7 || all[1].text != "second" || len(all[2].text) > maxLogLine+8 || all[3].text != "low fuel left=3" || all[3].level != logWarn || all[4].text != "bad" {
		t.Fatalf("%d %+v", len(all), all)
	}
	if bad, _ := l.find(logError, ""); len(bad) != 3 {
		t.Fatal("a crash and its stack are errors", bad)
	}
	if hit, _ := l.find(logInfo, "FUEL"); len(hit) != 1 {
		t.Fatal("search", hit)
	}
	for i := range 3 * maxLogLines {
		l.add(logInfo, "Game", fmt.Sprint(strings.Repeat("x", 300), i))
	}
	if len(l.lines) > maxLogLines || l.bytes > maxLogBytes || !strings.HasSuffix(l.lines[len(l.lines)-1].text, fmt.Sprint(3*maxLogLines-1)) {
		t.Fatal("bounds", len(l.lines), l.bytes)
	}
	l.clear()
	out := slog.New(l.handler(slog.NewTextHandler(&bytes.Buffer{}, nil))).With("part", 1).WithGroup("g")
	out.Warn("careful", "n", 2)
	out.Debug("hidden")
	if all, _ = l.find(logInfo, ""); len(all) != 1 || all[0].level != logWarn || all[0].text != "careful part: 1 g.n: 2" {
		t.Fatalf("%+v", all)
	}
}

func TestLogPanel(t *testing.T) {
	s := hierarchyStudio(t)
	full := s.viewRect(testSize)
	clickField(t, s, "output/log")
	if v := s.viewRect(testSize); v.Max.Y >= full.Max.Y || v.Max.Y > s.outputRect(testSize).Min.Y {
		t.Fatal("the panel covers the view", v)
	}
	for i := range 100 {
		s.out.log.add(logInfo, "Game", fmt.Sprint("line ", i))
	}
	s.paint(testSize)
	top := func() int { all, _ := s.out.log.find(s.out.level, s.out.find.text); return s.logTop(all) }
	if top() != 100-s.out.shown {
		t.Fatal("must follow the end", top())
	}
	// Lines come fast: one paint, then none until some time has passed.
	now := time.Now()
	s.out.log.add(logInfo, "Game", "one")
	s.pollLog(now)
	s.paint(testSize)
	s.out.log.add(logInfo, "Game", "more")
	s.pollLog(now.Add(time.Millisecond))
	if s.painted == (image.Point{}) {
		t.Fatal("painted for one line")
	}
	s.pollLog(now.Add(time.Second))
	if s.painted != (image.Point{}) {
		t.Fatal("new lines never show")
	}
	s.paint(testSize)
	s.pollLog(now.Add(2 * time.Second))
	if s.painted == (image.Point{}) {
		t.Fatal("paints without new lines")
	}
	s.moveOutput(-20)
	at := top()
	s.out.log.add(logInfo, "Game", "after")
	if top() != at || !s.out.scrolled {
		t.Fatal("a scrolled log must stay", at, top())
	}
	s.moveOutput(1000)
	if s.out.scrolled {
		t.Fatal("the end follows again")
	}
	// The search has the keyboard: no shortcut may run.
	clickField(t, s, "output/find")
	n := len(s.nodes)
	selectable := s.current().id
	for _, r := range "after" {
		s.outputText(r)
	}
	if s.keysFree(false) {
		t.Fatal("shortcuts run while typing")
	}
	s.execute(platform.KeyDelete, false)
	if len(s.nodes) != n || s.current().id != selectable || s.out.find.text != "after" {
		t.Fatal("typing reached the scene")
	}
	if all, _ := s.out.log.find(s.out.level, s.out.find.text); len(all) != 1 || logText(all) == "" {
		t.Fatal("find", all)
	}
	s.execute(platform.KeyEscape, false)
	if s.out.typing || s.out.find.text != "" {
		t.Fatal("Esc clears the search")
	}
	clickField(t, s, "output/level")
	if s.out.level != logWarn {
		t.Fatal("filter")
	}
	s.out.level = logInfo
	clickField(t, s, "output/trash")
	if all, _ := s.out.log.find(logInfo, ""); len(all) != 0 {
		t.Fatal("clear")
	}
	clickField(t, s, "output/close")
	if s.viewRect(testSize) != full {
		t.Fatal("close")
	}
}

func TestErrorsStay(t *testing.T) {
	s := hierarchyStudio(t)
	s.fail(errors.New("select an object first"))
	if len(s.out.events) != 0 {
		t.Fatal("an answer is not a problem")
	}
	bad := fmt.Errorf("save: %w", os.ErrPermission)
	s.saveFailed(bad)
	s.fail(fmt.Errorf("import %s: %w", worldtest.ID(4), os.ErrNotExist))
	s.status = "Selected something"
	s.paint(testSize)
	if len(s.out.events) != 2 || !slices.ContainsFunc(s.buttons, func(b button) bool { return b.field == "output/notice" }) {
		t.Fatal("the status replaced the error", s.out.events)
	}
	clickField(t, s, "output/notice")
	if s.current().id != worldtest.ID(4) {
		t.Fatal("the error names an object")
	}
	clickField(t, s, "output/dismiss")
	if len(s.out.events) != 1 {
		t.Fatal("dismiss")
	}
	s.pollProblems(time.Now())
	if len(s.out.events) != 0 { // nothing is unsaved
		t.Fatal("fixed errors must go", s.out.events)
	}
	for i := range 3 * maxEvents {
		s.fail(fmt.Errorf("%d: %w", i%(2*maxEvents), os.ErrExist))
	}
	if len(s.out.events) != maxEvents {
		t.Fatal("bounds", len(s.out.events))
	}
}

func TestSceneProblems(t *testing.T) {
	s, a := libraryStudio(t, map[string][]byte{"broken.gltf": []byte("no model")})
	id := s.nodes[0].id
	s.refresh(id)
	addTestPart(t, s, gfx.MeshInstanceComponentID)
	if err := s.scene.Document.Edit("mesh", core.SetField(id, gfx.MeshInstanceComponentID, 1, core.UUIDValue(worldtest.ID(77)))); err != nil {
		t.Fatal(err)
	}
	s.refresh(id)
	now := time.Now()
	has := func(text string) func() bool {
		return func() bool {
			now = now.Add(time.Second)
			s.pollProblems(now)
			return slices.ContainsFunc(s.problems(), func(p problem) bool { return strings.Contains(p.where+" "+p.text, text) })
		}
	}
	until(t, s, a, "missing mesh", has("mesh is missing"))
	s.selectNone()
	clickField(t, s, "output/problems")
	if s.out.tab != problemsTab {
		t.Fatal("the count opens the list")
	}
	s.paint(testSize)
	i := slices.IndexFunc(s.buttons, func(b button) bool { return strings.HasPrefix(b.field, "output/problem/"+id.String()) })
	if i < 0 {
		t.Fatal("no row")
	}
	s.buttons[i].do()
	if s.current().id != id {
		t.Fatal("the row must select the object")
	}
	s.execute(platform.KeyZ, true)
	if has("mesh is missing")() {
		t.Fatal("a fixed problem must go")
	}
	s.assetProblems(nil, nil)
	if len(s.out.assets) != 0 {
		t.Fatal("assets")
	}
}

func TestGameProblems(t *testing.T) {
	s := hierarchyStudio(t)
	s.game.dir = "/game"
	var path string
	var line int
	s.out.openFile = func(p string, n int) error { path, line = p, n; return nil }
	s.noteGame(gamepreview.Status{Building: true})
	fmt.Fprint(s.out.log.writer("Build"), "# game\n./main.go:12:3: undefined: x\nother.go:4:1: bad\n")
	s.noteGame(gamepreview.Status{Problem: "build failed: …"})
	list := s.problems()
	if len(list) != 2 || list[0].where != "main.go:12" || list[0].text != "undefined: x" {
		t.Fatalf("%+v", list)
	}
	list[0].open()
	if path != filepath.Join("/game", "main.go") || line != 12 {
		t.Fatal("opened", path, line)
	}
	s.noteGame(gamepreview.Status{Building: true})
	fmt.Fprint(s.out.log.writer("Game"), "panic: boom\n\ngoroutine 1 [running]:\nmain.main()\n\t/game/main.go:20 +0x1\n")
	s.noteGame(gamepreview.Status{Problem: "game stopped: …"})
	if list = s.problems(); len(list) != 1 || list[0].where != "main.go:20" || list[0].text != "panic: boom" {
		t.Fatalf("%+v", list)
	}
	s.noteGame(gamepreview.Status{PID: 4})
	if len(s.problems()) != 0 {
		t.Fatal("a run that works fixes it")
	}
}

// A game that quits ends Play, as its Quit button does in Play of a screen.
func TestGameQuits(t *testing.T) {
	s := hierarchyStudio(t)
	host, err := gamepreview.Start(t.Context(), gamepreview.Config{Dir: t.TempDir()}, image.Pt(32, 24))
	if err != nil {
		t.Fatal(err)
	}
	s.game.host, s.failed = host, ""
	s.showGame(gamepreview.Status{Ended: true}, nil)
	if s.game.host != nil || s.game.stopping != host || s.failed != "" || !strings.HasPrefix(s.status, "Stopped") {
		t.Fatal(s.game.host, s.failed, s.status)
	}
	if err := s.game.close(); err != nil {
		t.Fatal(err)
	}
	s.game.stopping = nil
}

// The program reads the project from the disk. Studio says when that is not
// what the view shows.
func TestGameWithoutUnsavedEdits(t *testing.T) {
	s := hierarchyStudio(t)
	s.win = window.NewPlugin(window.Config{Width: 1280, Height: 720})
	s.game.dir = t.TempDir()
	for _, edited := range []bool{false, true} {
		if edited {
			treeMust(t, s.scene.Document.Edit("Move", core.SetField(worldtest.ID(3), world.TransformComponentID, 1, core.Vec3Value([3]float32{5, 0, 0}))))
		}
		s.startGame()
		if s.game.host == nil {
			t.Fatal(s.status)
		}
		s.showGame(gamepreview.Status{PID: 4}, nil)
		if strings.Contains(s.status, "without the unsaved edits") != edited {
			t.Fatal(edited, s.status)
		}
		s.stopGame()
		treeMust(t, s.game.close())
		s.game.stopping = nil
	}
}

// A game that was repaired while Play ran starts with a clean log, and what
// it logs is not taken for the reason of its own crash.
func TestRepairedGameLogs(t *testing.T) {
	s := hierarchyStudio(t)
	dir, size := t.TempDir(), image.Pt(64, 64)
	put := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("go.mod", "module x\n\ngo 1.21\n")
	put("main.go", "package main\n\nfunc main() { panic(\"first\") }\n")
	s.game.dir = dir
	h, err := gamepreview.Start(t.Context(), gamepreview.Config{Dir: dir, Project: dir, GameLog: s.out.log.opener("Game"), BuildLog: s.out.log.opener("Build")}, size)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	crashed := func(with string) {
		t.Helper()
		for end := time.Now().Add(60 * time.Second); ; time.Sleep(2 * time.Millisecond) {
			state, _ := h.Poll(size, nil)
			s.noteGame(state)
			if !state.Building && strings.Contains(state.Problem, with) {
				break
			}
			if time.Now().After(end) {
				t.Fatal("no crash", state)
			}
		}
		if list := s.problems(); len(list) != 1 || list[0].text != "panic: "+with {
			t.Fatalf("problems %+v", list)
		}
	}
	crashed("first")
	put("main.go", "package main\n\nimport \"log/slog\"\n\nfunc main() {\n\tslog.Info(\"level loaded\")\n\tslog.Error(\"no music\")\n\tpanic(\"second\")\n}\n")
	crashed("second")
	if lines, _ := s.out.log.find(logInfo, "level loaded"); len(lines) != 1 || lines[0].level != logInfo {
		t.Fatalf("the repaired game logs %+v", lines)
	}
}

// The asset rows follow the baker, also for files that no object uses.
func TestAssetProblemsFollowTheBaker(t *testing.T) {
	s, a := libraryStudio(t, map[string][]byte{"broken.glb": []byte("no model")})
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(s.root, "assets", name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	listed := func(want ...string) func() bool {
		return func() bool {
			now = now.Add(time.Second)
			s.pollProblems(now)
			var names []string
			for _, p := range s.out.assets {
				names = append(names, p.where)
			}
			slices.Sort(names)
			return slices.Equal(names, want)
		}
	}
	until(t, s, a, "the first broken file", listed("broken.glb"))
	write("bad2.glb", []byte("no model"))
	until(t, s, a, "the second broken file", listed("bad2.glb", "broken.glb"))
	write("broken.glb", glbtest.Cube())
	write("bad2.glb", glbtest.Cube())
	until(t, s, a, "the repair", listed())

	// A change while the baker is asked asks it once more.
	s.out.checking = true
	s.out.stale.Store(true)
	listed()()
	if !s.out.stale.Load() {
		t.Fatal("lost a change")
	}
	s.out.checking = false
}

// Each view at both sizes, with everything of this file open.
func TestPlayPanelsFit(t *testing.T) {
	s := hierarchyStudio(t)
	s.stats.on = true
	s.fail(fmt.Errorf("a rather long error that says %w", errors.New(strings.Repeat("why ", 80))))
	s.kept = &playResult{scene: s.scene, yours: 3}
	for _, size := range []image.Point{{960, 600}, {1280, 800}} {
		for _, tab := range []outputTab{noOutput, problemsTab, logTab} {
			for _, play := range []bool{false, true} {
				if play != (s.play != nil) {
					kept := s.kept
					if err := s.toggle(); err != nil {
						t.Fatal(err)
					}
					s.kept = kept
				}
				s.out.tab = tab
				s.out.log.add(logInfo, "Game", strings.Repeat("long line ", 80))
				s.paint(size)
				var own []button
				for _, b := range s.buttons {
					if !b.bounds.In(image.Rectangle{Max: size}) || b.bounds.Empty() {
						t.Fatal(size, tab, play, "outside", b.field, b.bounds)
					}
					if strings.HasPrefix(b.field, "output/") || strings.HasPrefix(b.field, "play/") {
						own = append(own, b)
					}
				}
				for _, b := range own {
					if b.name == "" && b.field != "play/more" {
						t.Fatal("no name", b.field)
					}
					for _, o := range s.buttons {
						if o.field != b.field && o.bounds.Overlaps(b.bounds) && !strings.HasPrefix(o.field, "output/problem/") && !strings.HasPrefix(b.field, "output/problem/") {
							t.Fatal(size, tab, play, b.field, b.bounds, "over", o.field, o.key, o.bounds)
						}
					}
				}
			}
		}
	}
}

func TestFrameStatsStayQuiet(t *testing.T) {
	s := hierarchyStudio(t)
	clickView := findCommand(s.commandList(), "view.stats")
	s.runCommand(clickView)
	s.paint(testSize)
	r := new(render.Renderer)
	now := time.Now()
	frame := func(draws int) {
		now = now.Add(16 * time.Millisecond)
		s.beginStats(r, now)
		s.stats.draws = draws
		s.endStats(now.Add(2 * time.Millisecond))
	}
	frame(7)
	if s.painted != (image.Point{}) || s.stats.text[2][1] != "7" || s.stats.text[0][1] != "still" {
		t.Fatal("the first numbers", s.stats.text)
	}
	s.paint(testSize)
	for range 5 {
		frame(7)
	}
	if s.painted == (image.Point{}) {
		t.Fatal("new numbers for every frame")
	}
	for range 20 {
		frame(9)
	}
	if !strings.Contains(s.stats.text[0][1], "fps") || s.stats.text[2][1] != "9" {
		t.Fatal("running", s.stats.text)
	}
	// Only the panels are painted: the numbers stay and ask for nothing.
	s.paint(testSize)
	for range 40 {
		frame(0)
	}
	if s.painted == (image.Point{}) {
		t.Fatal("measuring keeps drawing")
	}
	s.runCommand(clickView)
	if s.stats.on {
		t.Fatal("off")
	}
}

func TestColliderEdges(t *testing.T) {
	if colliderEdges(nil, physics.ShapeMesh) != nil {
		t.Fatal("no mesh, no lines")
	}
	s, a := libraryStudio(t, map[string][]byte{"cube.glb": glbtest.Cube()})
	until(t, s, a, "the model", func() bool { return len(s.library.items) == 1 })
	id := s.library.items[0].ID
	mesh := contract.DeriveGUID(id, contract.KindMesh, "mesh/0").UUID()
	var state *meshState
	until(t, s, a, "the mesh", func() bool { state = s.view.meshes.get(mesh); s.view.meshes.poll(); return state.ok })
	m, _ := s.view.meshes.reg.Mesh(state.h)
	for shape, want := range map[uint8]int{physics.ShapeMesh: 18, physics.ShapeHull: 12, physics.ShapeCompound: 12} {
		if got := len(colliderEdges(m, shape)); got != want {
			t.Errorf("shape %d has %d lines, want %d", shape, got, want)
		}
	}
	s.runCommand(findCommand(s.commandList(), "view.colliders"))
	if !s.colliders.on {
		t.Fatal(s.status)
	}
}
