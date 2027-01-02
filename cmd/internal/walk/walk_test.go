package walk_test

import (
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/cmd/internal/walk"
	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

// walkGame is cmd/window's -walk game in an App with a paused clock.
type walkGame struct {
	t    *testing.T
	app  *core.App
	game *walk.Plugin
	w    *core.World
	s    world.Store
	sp   physics.Space
}

// startWalk starts the game on a GPU backend, drawing offscreen at
// width by height, and waits for the level to load.
func startWalk(t *testing.T, device core.Plugin, width, height uint32, more ...core.Plugin) *walkGame {
	t.Helper()
	src := assetsplugin.NewMemSource()
	for _, b := range shapes.Assets() {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	game := walk.NewPlugin()
	app := core.NewApp(append(more, device, render.NewPlugin(render.Config{}),
		store.NewPlugin(), assetsplugin.NewPlugin(assetsplugin.Config{Source: src}),
		scenerender.NewPlugin(scenerender.Config{World: walk.WorldName, Width: width, Height: height}),
		physicsplugin.NewPlugin(), game)...)
	if err := app.Start(); err != nil {
		if errors.Is(err, gfx.ErrNoAdapter) {
			t.Skipf("no adapter: %v", err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	app.Clock().SetPaused(true)
	w, ok := app.World(walk.WorldName)
	if !ok {
		t.Fatal("no walk world")
	}
	g := &walkGame{t: t, app: app, game: game, w: w}
	g.s, _ = world.StoreOf(w)
	g.sp, _ = physics.SpaceOf(w)
	deadline := time.Now().Add(time.Minute)
	for g.tick(1); g.sp.Loading() > 0; g.tick(1) {
		if time.Now().After(deadline) {
			t.Fatal("the level's meshes did not load")
		}
		time.Sleep(time.Millisecond)
	}
	return g
}

func (g *walkGame) tick(n int) {
	g.t.Helper()
	for range n {
		g.app.Clock().RequestTicks(1)
		if err := g.app.Frame(time.Second / 60); err != nil {
			g.t.Fatal(err)
		}
	}
}

func (g *walkGame) key(k platform.Key, down bool) {
	kind := core.InputRelease
	if down {
		kind = core.InputPress
	}
	g.app.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Source: core.SourceAgent, Code: k})
}

func (g *walkGame) pos() mgl32.Vec3 {
	return g.s.Get(g.game.Character(), world.TransformComponentID).(*world.Transform).Position
}

func (g *walkGame) body() *physics.CharacterBody {
	return g.s.Get(g.game.Character(), physics.CharacterBodyComponentID).(*physics.CharacterBody)
}

func (g *walkGame) camera() mgl32.Vec3 {
	cam, _ := g.s.Lookup(testscene.EntityID(-1))
	return g.s.Get(cam, world.GlobalTransformComponentID).(*world.GlobalTransform).Position
}

// TestWalkDemo plays cmd/window's -walk game with injected keys, as a
// player would: walk forward, jump, climb the stairs onto a cube, turn the
// camera. It runs on the null GPU backend.
func TestWalkDemo(t *testing.T) {
	approx := func(a, b, tol float32) bool { return mgl32.Abs(a-b) <= tol }
	g := startWalk(t, null.NewPlugin(null.Config{}), 64, 36)
	g.tick(30)
	if p, b := g.pos(), g.body(); !approx(p[1], 0.005, 0.003) || !b.OnFloor {
		t.Fatalf("at the start: feet at %v, on floor %v", p, b.OnFloor)
	}

	// W walks away from the camera, which starts behind the character
	// looking along +X: one second covers nearly 5 m.
	start := g.pos()
	g.key(platform.KeyW, true)
	g.tick(60)
	g.key(platform.KeyW, false)
	g.tick(20)
	if d := g.pos().Sub(start); d[0] < 4.2 || d[0] > 5.2 || !approx(d[2], 0, 0.05) || !g.body().OnFloor {
		t.Errorf("walking forward for 1 s moved %v (want about 4.8 along +X)", d)
	}
	if c, p := g.camera(), g.pos(); c[0] > p[0]-4 || c[1] < p[1]+2 {
		t.Errorf("the camera at %v is not behind and above the character at %v", c, p)
	}

	// Space jumps about 1.6 m, once per press.
	g.key(platform.KeySpace, true)
	top := float32(0)
	for range 60 {
		g.tick(1)
		top = max(top, g.pos()[1])
	}
	g.key(platform.KeySpace, false)
	g.tick(10)
	if g.game.Jumps() != 1 || top < 1.4 || top > 1.8 || !g.body().OnFloor {
		t.Errorf("one jump: %d jumps, highest feet %v, on floor after %v", g.game.Jumps(), top, g.body().OnFloor)
	}

	// The stairs: from in front of them, W climbs onto the cube they lead
	// to, whose top is at 1.4.
	g.s.Get(g.game.Character(), world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{-8.9, 0.05, -1.1}
	g.tick(10)
	g.key(platform.KeyW, true)
	onCube := false
	for range 90 {
		g.tick(1)
		if p := g.pos(); g.body().OnFloor && approx(p[1], 1.405, 0.01) && p[0] > -6.2 && p[0] < -4.8 {
			onCube = true
			break
		}
	}
	g.key(platform.KeyW, false)
	if !onCube {
		t.Errorf("the stairs were not climbed onto the cube: feet at %v", g.pos())
	}

	// E turns the camera round to the character's -Z side.
	g.key(platform.KeyE, true)
	g.tick(37) // about 1.5 rad
	g.key(platform.KeyE, false)
	g.tick(5)
	if c, p := g.camera(), g.pos(); c[2] > p[2]-2 {
		t.Errorf("after turning, the camera at %v should be on the -Z side of the character at %v", c, p)
	}

	// R goes back to the start.
	g.key(platform.KeyR, true)
	g.tick(1)
	g.key(platform.KeyR, false)
	g.tick(30)
	if p := g.pos(); p.Sub(walk.Start).Len() > 0.1 {
		t.Errorf("after R: feet at %v, want the start %v", p, walk.Start)
	}
}

// The same walk with a controller.
func TestWalkWithController(t *testing.T) {
	g := startWalk(t, null.NewPlugin(null.Config{}), 64, 36)
	g.tick(30)
	pad := func(kind core.InputKind, code int, x float32) {
		g.app.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceGamepad, Source: core.SourceAgent, Pad: 1, Code: uint16(code), X: x})
	}
	walked := func(y float32, buttons ...uint16) float32 {
		from := g.pos()
		pad(core.InputAxis, platform.PadLeftY, y)
		for _, b := range buttons {
			pad(core.InputPress, int(b), 0)
		}
		g.tick(30)
		pad(core.InputDisconnect, 0, 0) // lets go of everything
		g.tick(20)
		return g.pos().Sub(from)[0]
	}
	half, full := walked(-.5), walked(-1)
	if full < 2 || full > 2.8 || half < full*.4 || half > full*.6 {
		t.Errorf("walked %v, and %v with half a stick", full, half)
	}
	pad(core.InputPress, int(platform.PadBack), 0)
	pad(core.InputRelease, int(platform.PadBack), 0)
	g.tick(30)
	if p := g.pos(); p.Sub(walk.Start).Len() > .1 {
		t.Errorf("View leaves the character at %v", p)
	}
	if run := walked(-1, platform.PadRT, platform.PadSouth); run < full*1.3 || g.game.Jumps() != 1 {
		t.Errorf("ran %v with %d jumps", run, g.game.Jumps())
	}
	pad(core.InputAxis, platform.PadRightX, -1) // left, as Q does
	g.tick(37)
	pad(core.InputAxis, platform.PadRightX, 0)
	g.tick(5)
	if c, p := g.camera(), g.pos(); c[2] < p[2]+2 {
		t.Errorf("after turning left, the camera at %v should be on the +Z side of the character at %v", c, p)
	}
}

// TestWalkDemoView draws the game's third-person view on the software
// renderer after a few steps: the character, orange, is in the middle of
// the image.
func TestWalkDemoView(t *testing.T) {
	if testing.Short() || raceDetector {
		t.Skip("software rendering is slow under -race or -short")
	}
	const width, height = 160, 90
	g := startWalk(t, wgpu.NewPlugin(wgpu.Config{Backend: gfx.BackendSoftware}), width, height)
	g.key(platform.KeyW, true)
	g.tick(20)
	g.key(platform.KeyW, false)

	ex := g.app.MustResource[gfx.SceneExtractor]()
	pix := make([]byte, width*height*4)
	deadline := time.Now().Add(2 * time.Minute)
	for good := 0; good < 2; {
		if time.Now().After(deadline) {
			t.Fatal("the view was not drawn in time")
		}
		g.tick(1)
		var probe gfx.FramePacket
		pending, err := ex.ExtractWorld(g.w, &probe)
		if err != nil {
			t.Fatal(err)
		}
		pk, ok := g.app.MustResource[*gfx.Packets]().Front()
		r := g.app.MustResource[gfx.Renderer]()
		if !ok || pending != 0 || len(pk.Views) != 1 {
			good = 0
			continue
		}
		if err := r.ReadView(0, pix); err != nil {
			t.Fatal(err)
		}
		if r.Settled(pk.Revision).Settled {
			good++
		} else {
			good = 0
		}
	}
	if dir := os.Getenv("GOD3_CAPTURE_DIR"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "walk.png"))
		if err == nil {
			_ = png.Encode(f, &image.NRGBA{Pix: pix, Stride: 4 * width, Rect: image.Rect(0, 0, width, height)})
			_ = f.Close()
		}
	}
	orange := 0
	for y := height / 4; y < height*3/4; y++ {
		for x := width / 3; x < width*2/3; x++ {
			o := 4 * (y*width + x)
			if r, g, b := int(pix[o]), int(pix[o+1]), int(pix[o+2]); r > 120 && g > r/4 && g < r*3/4 && b < r/3 {
				orange++
			}
		}
	}
	if orange < 12 { // the body covers about 25 pixels at this size
		t.Errorf("the character is not in the middle of the view: %d orange pixels", orange)
	}
}

// lockWindow is a window that only records changes of pointer lock.
type lockWindow struct {
	platform.Window
	on     bool
	locked []bool
}

func (w *lockWindow) SetPointerLocked(on bool) {
	if on != w.on {
		w.on = on
		w.locked = append(w.locked, on)
	}
}

// TestWalkMouseLook: Tab turns mouse look on, which locks the window's
// pointer and turns the camera with relative motion and no button held
// (§15.14); Tab again unlocks. Motion with no button and no mouse look
// does nothing.
func TestWalkMouseLook(t *testing.T) {
	g := startWalk(t, null.NewPlugin(null.Config{}), 64, 36)
	win := &lockWindow{}
	g.app.SetResource[platform.Window](win)
	g.tick(10)
	motion := func(dx float32) {
		for range 20 {
			g.app.Input().Push(core.InputEvent{Kind: core.InputMotion, Source: core.SourceAgent, X: dx})
			g.tick(1)
		}
		g.tick(5)
	}
	before := g.camera().Sub(g.pos())
	motion(15)
	if d := g.camera().Sub(g.pos()); d.Sub(before).Len() > 0.01 {
		t.Fatalf("motion with no button turned the camera from %v to %v", before, d)
	}

	g.key(platform.KeyTab, true)
	g.tick(1)
	g.key(platform.KeyTab, false)
	motion(15) // 300 units: 1.5 rad
	after := g.camera().Sub(g.pos())
	if after.Sub(before).Len() < 1 {
		t.Errorf("mouse look did not turn the camera: %v then %v", before, after)
	}
	g.key(platform.KeyTab, true)
	g.tick(1)
	g.key(platform.KeyTab, false)
	g.tick(2)
	if len(win.locked) != 2 || !win.locked[0] || win.locked[1] {
		t.Errorf("pointer lock went %v, want [true false]", win.locked)
	}
}
