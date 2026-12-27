package studio

import (
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	store "github.com/trogonengine/trogon/core/world"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/wgpu"
)

// openStage opens a copy of the sample cast on the stage.
func openStage(t *testing.T, preset string) author {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../examples/cast")); err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(store.New(), previewTypes{})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	s := &studio{root: root, path: "scenes/marker.scene", charPath: preset, staged: true}
	if err := s.Init(app); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.closeStage() })
	a := author{t: t, s: s, size: image.Pt(1600, 1000)}
	s.size = a.size
	a.key(keyCharacter, false, 1)
	if !s.stageOn() {
		t.Fatal("the stage is not in front: ", s.status)
	}
	return a
}

// press activates the control with a field.
func (a author) press(field string) {
	a.t.Helper()
	a.s.paintAt(a.size, a.size)
	for _, b := range a.s.buttons {
		if b.field == field && !b.disabled {
			b.do()
			return
		}
	}
	a.t.Fatalf("no control %q", field)
}

func TestStageTransport(t *testing.T) {
	a := openStage(t, "characters/ana.character")
	st := a.s.char.stage
	if st.kind != "Idles" || st.pose == nil || !st.playing || st.duration() != 6*time.Second {
		t.Fatal("it should open on a moving idle", st.kind, st.duration())
	}
	step := func(n int) {
		for range n {
			st.tick(a.s, 1)
		}
	}
	step(90)
	if st.at != 90*(time.Second/60) {
		t.Fatal(st.at)
	}
	a.press("stage/play or pause")
	step(10)
	if st.playing || st.at != 90*(time.Second/60) {
		t.Fatal("pause", st.at)
	}
	a.key(platform.KeyRight, false, 1)
	if st.at != 90*(time.Second/60)+st.pose.FrameTime() {
		t.Fatal("frame step", st.at)
	}
	a.press("stage/kind/Walks & runs")
	a.press("stage/set/2")
	a.press("stage/clip/animations/playful.glb/Strut walk")
	d := st.duration()
	if st.title() != "Strut walk" || d.Round(time.Millisecond) != 1120*time.Millisecond || st.at != 0 {
		t.Fatal(st.title(), d)
	}
	a.press("stage/loop")
	step(200)
	if st.playing || st.at != d {
		t.Fatal("without a loop it stops at the end", st.at)
	}
	a.press("stage/play or pause")
	a.press("stage/loop")
	a.press("stage/speed")
	step(60)
	if want := 1500*time.Millisecond - d; st.at < want-2*time.Millisecond || st.at > want+2*time.Millisecond {
		t.Fatal("1.5x and round again", st.at, want)
	}
	for range 6 {
		a.press("stage/list/next")
	}
	if st.title() != "Strut walk" {
		t.Fatal("next goes round the set of six", st.title())
	}
	// The scrubber.
	a.s.paintAt(a.size, a.size)
	for _, b := range a.s.buttons {
		if b.field == "stage/timeline" {
			mid := b.bounds.Min.Add(b.bounds.Size().Div(2))
			b.begin(mid)
			if k := st.at.Seconds() / d.Seconds(); k < .49 || k > .51 {
				t.Fatal("scrub", k)
			}
			a.s.releaseStage()
			if st.drag != nil {
				t.Fatal("still dragging")
			}
			return
		}
	}
	t.Fatal("no timeline")
}

func TestStageRoster(t *testing.T) {
	a := openStage(t, "characters/ana.character")
	e := a.s
	st := e.char.stage
	before := digests(t, e.root)
	a.press("stage/look/Eyes/Ivory")
	if c := st.colors(e.char.ed.Cast()); c["Iris"] != 0xc89a4a {
		t.Fatal(c)
	}
	a.press("stage/versions")
	if m := st.partner(e); m == nil || m.Preset.Version != 2 || st.mate == nil {
		t.Fatal("A/B needs both versions")
	}
	a.press("stage/compare")
	a.press("stage/cast/characters/bento.character")
	if m := st.partner(e); st.pair != pairCompare || m.Preset.ID != "bento" || e.onStage().ID != "ana" {
		t.Fatal("compare")
	}
	a.press("stage/cast/characters/elza.character")
	if e.onStage().ID != "elza" || e.charPath != "characters/elza.character" || e.char.stage != st || !e.stageOn() {
		t.Fatal("the card did not open", e.status)
	}
	a.press("stage/group/minor")
	a.press("stage/cast/characters/gil.character")
	if e.onStage().ID != "gil" {
		t.Fatal(e.status)
	}
	after := digests(t, e.root)
	for name, sum := range before { // opening adds journals
		if after[name] != sum {
			t.Fatal("looking changed ", name)
		}
	}
	if err := e.char.ed.SetWeight("smile", .5); err != nil {
		t.Fatal(err)
	}
	a.press("stage/group/main")
	a.press("stage/cast/characters/ana.character")
	if e.onStage().ID != "gil" || !e.char.ed.Dirty() {
		t.Fatal("unsaved changes were left behind")
	}
}

func TestStageBuildAndBack(t *testing.T) {
	a := openStage(t, "characters/ana.character")
	st := a.s.char.stage
	if v := a.s.viewRect(a.size); v != a.s.wholeView(a.size) || v.Min.X != 0 {
		t.Fatal("the picture and the hole for it differ", v, a.s.wholeView(a.size))
	}
	if c := findCommand(a.s.commandList(), "character.rig"); a.s.applies(c) || a.s.whyOff(c) == nil {
		t.Fatal("the stage offers commands that change the character")
	}
	a.press("stage/build")
	if a.s.stageOn() || !a.s.char.on {
		t.Fatal("build")
	}
	a.press("stage/return")
	if !a.s.stageOn() {
		t.Fatal("return")
	}
	a.press("stage/pose")
	if a.s.char.pose == nil {
		t.Fatal("pose opens the body keys", a.s.status)
	}
	a.key(platform.KeyEscape, false, 1)
	a.key(platform.KeyEscape, false, 1)
	if !a.s.stageOn() {
		t.Fatal("escape", a.s.char.pose != nil)
	}
	a.press("stage/focus viewport")
	if v := a.s.viewRect(a.size); v.Dx() != a.size.X {
		t.Fatal(v)
	}
	a.key(platform.KeyEscape, false, 1)
	if st.focus {
		t.Fatal("focus")
	}
	// Every panel fits and stays reachable in a small window.
	a.size = image.Pt(900, 560)
	for _, f := range []string{"stage/tab/speech", "stage/tab/performance", "stage/tab/presets"} {
		for range 40 {
			a.s.paintAt(a.size, a.size)
			if slices.ContainsFunc(a.s.buttons, func(b button) bool { return b.field == f }) {
				break
			}
			_, _, side, _ := st.rects(a.size)
			a.s.scrollStage(side.Min.Add(image.Pt(9, 9)), -1)
		}
		a.press(f)
	}
}

func TestStageExport(t *testing.T) {
	a := openStage(t, "characters/bento.character")
	a.press("stage/export")
	a.press("stage/export")
	for _, name := range []string{"exports/bento.glb", "exports/bento-2.glb"} {
		if st, err := os.Stat(filepath.Join(a.s.root, name)); err != nil || st.Size() < 1<<20 {
			t.Fatal(a.s.status, err)
		}
	}
}

func TestVulkanStage(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	a := openStage(t, "characters/ana.character")
	e := a.s
	st := e.char.stage
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	r, err := render.New(dev, render.Config{DisableRayTracing: true, NoBackgroundPrewarm: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer e.figures.release()
	if err = r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	size := a.size
	frame := func(n int) *image.RGBA {
		t.Helper()
		var p gfx.FramePacket
		for range n {
			p.Reset()
			if !e.machineViewport(r, &p, e.viewRect(size)) {
				t.Fatal("the engine did not draw the stage: ", e.status, e.char.mesh.problem())
			}
			v := &p.Views[0]
			v.Target, v.X, v.Y = gfx.TargetOffscreen, 0, 0
			if err := r.PrewarmFrame(&p); err != nil {
				t.Fatal(err)
			}
			if err := r.Render(&p); err != nil {
				t.Fatal(err)
			}
			e.readFigure(r)
		}
		view := e.viewRect(size)
		img := image.NewRGBA(image.Rectangle{Max: view.Size()})
		if err := r.ReadView(0, img.Pix); err != nil {
			t.Fatal(err)
		}
		return img
	}
	dir := os.Getenv("TROGON_STAGE_PICTURES")
	shot := func(name string, ticks int) {
		t.Helper()
		e.paintAt(size, size)
		for range ticks {
			st.tick(e, 1)
		}
		img := frame(24)
		e.paintAt(size, size)
		if dir == "" {
			return
		}
		out := image.NewRGBA(image.Rectangle{Max: size})
		draw.Draw(out, e.viewRect(size), img, image.Point{}, draw.Src)
		draw.Draw(out, out.Rect, e.layer, image.Point{}, draw.Over)
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, out); err != nil {
			t.Fatal(err)
		}
	}
	shot("idle", 40)
	a.key(platform.KeyF, false, 1)
	a.press("stage/angle/¾")
	shot("face", 60)
	a.key(platform.KeyB, false, 1)
	a.press("stage/kind/Walks & runs")
	a.press("stage/clip/animations/everyday.glb/Run")
	shot("run", 65)
	a.press("stage/versions")
	a.press("stage/clip/animations/everyday.glb/Walk")
	shot("versions", 70)
	a.press("stage/versions")
	a.press("stage/tab/speech")
	a.press("stage/line/ana-hello")
	a.press("stage/look/Outfit/Evening")
	a.press("stage/look/Eyes/Full color")
	a.press("stage/glance/left")
	a.key(platform.KeyF, false, 1)
	a.press("stage/angle/Front")
	shot("speech", 58)
	a.press("stage/tab/performance")
	a.key(platform.KeyB, false, 1)
	a.press("stage/scenery")
	a.press("stage/light/Sunset")
	shot("sunset", 60)
	a.press("stage/scenery")
	a.press("stage/light/Dark studio")
	a.press("stage/tab/presets")
	a.press("stage/clip/animations/everyday.glb/Sprint run")
	shot("dark", 31)
	a.press("stage/backdrop")
	a.press("stage/help")
	shot("plain", 11)
	a.press("stage/close help")
	a.press("stage/reference/profile")
	size, e.size = image.Pt(1100, 700), image.Pt(1100, 700)
	a.size = size
	shot("small", 70)
	a.press("stage/focus viewport")
	a.press("stage/backdrop")
	shot("focus", 40)
	a.key(platform.KeyV, false, 1)
	size, a.size = image.Pt(1600, 1000), image.Pt(1600, 1000)
	a.press("stage/build")
	shot("build", 0)
	a.press("stage/return")
	frame(1)
	a.press("stage/photograph")
	frame(1)
	for range 100 {
		if len(glob(t, e.root)) == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if n := glob(t, e.root); len(n) != 1 {
		t.Fatal("no picture was saved", e.status)
	}
}

func glob(t *testing.T, root string) []string {
	t.Helper()
	list, err := filepath.Glob(filepath.Join(root, "captures", "*.png"))
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// A character opened from the assets goes on the stage as one from the
// roster does, and nothing of the last one goes on playing.
func TestStageOpensFiles(t *testing.T) {
	a := openStage(t, "characters/ana.character")
	s, st := a.s, a.s.char.stage
	st.quality = 2
	st.voice = &speechTrack{}
	if err := s.openCharacterFile("characters/davi.character"); err != nil {
		t.Fatal(err)
	}
	if !s.stageOn() || s.char.stage.pose == nil || s.char.stage.quality != 2 || s.onStage().Path != "characters/davi.character" {
		t.Fatal("davi is not on the stage", s.status)
	}
	if st.voice != nil {
		t.Fatal("the last voice is still open")
	}
	// From the 3D view, and as the first character of the session.
	a.key(keyCharacter, false, 1)
	if err := s.char.ed.Close(); err != nil {
		t.Fatal(err)
	}
	s.char, s.charPath = characterView{}, ""
	if err := s.openCharacterFile("characters/ana.character"); err != nil {
		t.Fatal(err)
	}
	if !s.stageOn() || len(s.char.stage.roster) == 0 {
		t.Fatal("ana is not on the stage", s.status)
	}
	// A rollback reads the file again.
	s.char.stage.voice = &speechTrack{}
	st = s.char.stage
	if err := s.reloadCharacter(); err != nil {
		t.Fatal(err)
	}
	if st.voice != nil || !s.stageOn() || len(s.char.stage.roster) == 0 || s.char.stage.pose == nil {
		t.Fatal("the stage after a reload", s.status)
	}
}
