package photo

import (
	"errors"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

const frame = time.Second / 60

// game is a renderer that remembers the view it drew, and a simulation whose
// body falls while a camera follows it.
type game struct {
	core.BasePlugin
	gfx.Renderer
	world *core.World
	body  mgl32.Vec3

	drawn        gfx.View
	hidden, kept bool
	fail         error
	reads        int
	hiddenAtRead bool
}

func (*game) ID() string                  { return "game" }
func (*game) Provides() []core.Capability { return []core.Capability{gfx.CapRenderer} }
func (g *game) KeepViews(on bool)         { g.kept = on }
func (g *game) HideUI(on bool)            { g.hidden = on }
func (g *game) ViewSize(int) (w, h uint32) {
	return 4, 2
}

func (g *game) ReadView(_ int, dst []byte) error {
	if g.fail != nil {
		return g.fail
	}
	if !g.kept {
		return errors.New("the window was not kept")
	}
	for i := range dst {
		dst[i] = 7
	}
	g.reads++
	g.hiddenAtRead = g.hidden
	return nil
}

func gameView(at mgl32.Vec3) gfx.View {
	return gfx.View{Target: gfx.TargetSurface, Proj: gfx.PerspectiveReverseZ(1, 1.5, .1),
		View: mgl32.LookAtV(at, at.Add(mgl32.Vec3{.3, -.2, -1}), mgl32.Vec3{.1, 1, 0}), Lens: gfx.Lens{MotionBlur: .4}}
}

func (g *game) Build(app *core.App) error {
	packets := &gfx.Packets{}
	app.SetResource(packets)
	app.SetResource[gfx.Renderer](g)
	return errors.Join(
		app.AddSystem(core.FixedUpdate, core.System{Name: "game.step", Run: func(ctx *core.SystemCtx) {
			g.body[1] -= .01
			if app.Input().Snapshot().Down(core.DeviceKeyboard, 4) {
				g.body[0]++
			}
		}}),
		app.AddSystem(core.PostUpdate, core.System{Name: "render.publish", Run: func(ctx *core.SystemCtx) {
			if packets.Extract(ctx.Time()) {
				packets.Back().Views = append(packets.Back().Views, gameView(g.body))
			}
			packets.Publish()
		}}),
		app.AddSystem(core.Render, core.System{Name: "render.draw", Run: func(*core.SystemCtx) {
			front, _ := packets.Front()
			g.drawn = front.Views[0]
		}}),
	)
}

func (g *game) Init(app *core.App) error {
	var err error
	if g.world, err = app.CreateWorld(core.WorldConfig{Name: "game", Mode: core.WorldPlay}); err != nil {
		return err
	}
	return g.world.AddStateHashSource("body", func(h *core.StateHasher) {
		for _, v := range g.body {
			h.Uint64(uint64(math.Float32bits(v)))
		}
	})
}

type rig struct {
	*testing.T
	*Plugin
	app *core.App
	g   *game
	got []Result
}

func newRig(t *testing.T, cfg Config) *rig {
	r := &rig{T: t, g: &game{}}
	cfg.Saved = func(res Result) { r.got = append(r.got, res) }
	r.Plugin = NewPlugin(cfg)
	r.app = core.NewApp(r.g, r.Plugin)
	if err := r.app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	r.frames(3)
	return r
}

func (r *rig) frames(n int) {
	r.Helper()
	for range n {
		if err := errors.Join(r.app.FrameUpdate(frame), r.app.FrameDraw()); err != nil {
			r.Fatal(err)
		}
	}
}

func (r *rig) enter(o Options) {
	r.Helper()
	if err := r.Enter(o); err != nil {
		r.Fatal(err)
	}
}

func near(a, b mgl32.Mat4) bool {
	for i := range a {
		if mgl32.Abs(a[i]-b[i]) > 1e-5 {
			return false
		}
	}
	return true
}

// The photo mode starts with the game's picture, moves the drawn view alone,
// and gives everything back bit for bit.
func TestVisit(t *testing.T) {
	r := newRig(t, Config{})
	hash, tick, before := r.g.world.StateHash(), r.app.Clock().Tick(), r.g.drawn
	r.enter(Options{})
	r.frames(1)
	if !near(r.g.drawn.View, before.View) || !near(r.g.drawn.Proj, before.Proj) {
		t.Fatalf("the photo mode starts at\n%v, not at\n%v", r.g.drawn.View, before.View)
	}
	if !r.g.hidden || r.g.drawn.Lens.MotionBlur != 0 {
		t.Error("the interface or motion blur is still there")
	}
	r.ShowUI(true)
	r.app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: 4})
	for range 30 {
		r.Move(Controls{Forward: 1, Right: .5, Yaw: .02, Roll: .01, Zoom: .005}, frame)
		r.frames(1)
	}
	if near(r.g.drawn.View, before.View) || near(r.g.drawn.Proj, before.Proj) || r.g.hidden {
		t.Error("the camera, the lens or the interface did not change")
	}
	r.Leave()
	if h := r.g.world.StateHash(); h != hash || r.app.Clock().Tick() != tick {
		t.Errorf("the state is %x at tick %d, was %x at %d", h, r.app.Clock().Tick(), hash, tick)
	}
	if err := r.app.FrameDraw(); err != nil { // before the game publishes again
		t.Fatal(err)
	}
	cut := before
	cut.Lens.Cut = true
	if r.g.drawn != cut {
		t.Errorf("after leaving the view is %+v, want %+v", r.g.drawn, cut)
	}
	if err := r.app.FrameDraw(); err != nil {
		t.Fatal(err)
	}
	if r.g.drawn != before {
		t.Errorf("the view is %+v, want %+v", r.g.drawn, before)
	}
	x := r.g.body[0]
	r.frames(5)
	if r.app.Clock().Tick() == tick || r.g.body[0] != x || r.g.drawn != gameView(r.g.body) {
		t.Error("the game does not go on as before, or got a key of the photo mode")
	}
	r.app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: 4})
	r.frames(3)
	if r.g.body[0] == x {
		t.Error("the game gets no input any more")
	}
}

func TestStaysPaused(t *testing.T) {
	r := newRig(t, Config{})
	r.app.Clock().SetPaused(true)
	r.enter(Options{})
	r.enter(Options{}) // again: nothing
	r.Leave()
	r.enter(Options{}) // before the game has run a tick
	r.Leave()
	if !r.app.Clock().Paused() {
		t.Error("the game was paused before and is running now")
	}
	r.app.Clock().SetPaused(false)
	r.frames(3)
	if r.app.Input().Accepted() != core.AllSources {
		t.Error("input is still masked")
	}
}

func (c *camera) far() float32 { return c.pos.Sub(c.subject).Len() }

func TestLimits(t *testing.T) {
	r := newRig(t, Config{})
	subject := r.g.body.Add(mgl32.Vec3{0, 1, 2})
	r.enter(Options{Subject: &subject, MaxDistance: 4, Speed: 50})
	for i := range 200 {
		r.Move(Controls{Forward: 1, Up: float32(i%3 - 1), Yaw: .1}, time.Hour)
		if d := r.cam.far(); d > 4.001 {
			t.Fatalf("%g m away", d)
		}
	}
	r.Move(Controls{Pitch: 90, Zoom: -90, Yaw: float32(math.NaN()), Forward: float32(math.Inf(1))}, frame)
	if s := r.Settings(); s.FOV != maxFOV || r.cam.pitch != maxPitch || r.cam.yaw != r.cam.yaw || r.cam.far() > 4.001 {
		t.Errorf("%+v, pitch %g, yaw %g", s, r.cam.pitch, r.cam.yaw)
	}
	r.Set(Settings{Speed: -1, FOV: 0, Roll: 7, FStop: 1.4, FocusDistance: 3})
	r.frames(1)
	if s := r.Settings(); s.Speed != .1 || s.FOV != minFOV || mgl32.Abs(s.Roll) > math.Pi {
		t.Errorf("%+v", s)
	}
	if l := r.g.drawn.Lens; l.FStop != 1.4 || l.FocusDistance != 3 {
		t.Errorf("depth of field is %g at %g", l.FStop, l.FocusDistance)
	}
	if err := NewPlugin(Config{}).tryView(gfx.View{Proj: mgl32.Ident4()}); !errors.Is(err, ErrNoView) {
		t.Errorf("a view without perspective: %v", err)
	}
}

func (*Plugin) tryView(v gfx.View) error {
	_, err := newCamera(&v, Options{})
	return err
}

// wall is a solid half space where x is above at.
type wall struct {
	physics.Space
	at float32
}

func (w wall) SphereCast(o mgl32.Vec3, r float32, dir mgl32.Vec3, l float32, _ uint32) (physics.Hit, bool) {
	gap := w.at - r - o[0]
	if gap <= 0 {
		return physics.Hit{Normal: mgl32.Vec3{-1, 0, 0}}, true
	}
	if dir[0] <= 0 || gap/dir[0] > l {
		return physics.Hit{}, false
	}
	return physics.Hit{Distance: gap / dir[0], Normal: mgl32.Vec3{-1, 0, 0}}, true
}

func (w wall) OverlapSphere(o mgl32.Vec3, r float32, _ physics.Filter, dst []uuid.UUID) []uuid.UUID {
	if o[0]+r > w.at {
		dst = append(dst, uuid.UUID{})
	}
	return dst
}

func TestCollision(t *testing.T) {
	v := gfx.View{Proj: gfx.PerspectiveReverseZ(1, 1, .1), View: mgl32.Ident4()}
	c, err := newCamera(&v, Options{Space: wall{at: 1}, MaxDistance: 5})
	if err != nil {
		t.Fatal(err)
	}
	for range 100 {
		c.move(Controls{Right: 1, Forward: .3}, frame)
	}
	if c.pos[0] > .8 || c.pos[0] < .75 {
		t.Errorf("stopped at %g, the wall is at 1 and the radius .2", c.pos[0])
	}
	if c.pos[2] > -.5 {
		t.Errorf("did not slide along the wall: %v", c.pos)
	}
	c.move(Controls{Right: -1}, frame)
	if c.pos[0] > .77 {
		t.Error("stuck to the wall")
	}
	c.pos = mgl32.Vec3{1.5, 0, 0}
	c.move(Controls{Forward: 1}, frame)
	if c.pos[2] == 0 {
		t.Error("stuck inside the wall")
	}
}

func (r *rig) wait(n int) {
	r.Helper()
	for end := time.Now().Add(10 * time.Second); len(r.got) < n; {
		if time.Now().After(end) {
			r.Fatalf("%d results, want %d", len(r.got), n)
		}
		r.frames(1)
		time.Sleep(time.Millisecond)
	}
}

func TestScreenshot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "folder")
	r := newRig(t, Config{Name: "My: game", Dir: dir})
	r.app.Clock().SetPaused(true) // the frame must be drawn all the same
	for i := range 3 {
		if err := r.Screenshot(); err != nil {
			t.Fatal(err)
		}
		if err := r.Screenshot(); !errors.Is(err, ErrBusy) {
			t.Fatalf("two at once: %v", err)
		}
		r.wait(i + 1)
		if r.got[i].Err != nil || r.g.hiddenAtRead {
			t.Errorf("%v, interface hidden: %v", r.got[i].Err, r.g.hiddenAtRead)
		}
		if r.frames(1); r.g.kept {
			t.Error("the window is still read back")
		}
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "My- game *.png")); len(files) != 3 {
		t.Errorf("files: %v", files)
	}
}

func TestPhotoModePicture(t *testing.T) {
	r := newRig(t, Config{Name: "a/../b", Dir: t.TempDir()})
	r.enter(Options{})
	r.ShowUI(true)
	if err := r.Screenshot(); err != nil {
		t.Fatal(err)
	}
	r.wait(1)
	res := r.got[0]
	if res.Err != nil || !r.g.hiddenAtRead {
		t.Fatalf("%v, interface hidden: %v", res.Err, r.g.hiddenAtRead)
	}
	if r.frames(1); r.g.hidden {
		t.Error("the panel did not come back after the picture")
	}
	f, err := os.Open(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := img.At(1, 1).RGBA(); img.Bounds().Dx() != 4 || img.Bounds().Dy() != 2 || a != 0xffff {
		t.Errorf("%v with alpha %x", img.Bounds(), a)
	}
	if filepath.Dir(res.Path) != r.cfg.Dir {
		t.Errorf("saved at %s", res.Path)
	}
}

func TestScreenshotErrors(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, Config{Dir: file})
	if err := r.Screenshot(); err != nil {
		t.Fatal(err)
	}
	r.wait(1)
	if r.got[0].Err == nil {
		t.Error("no error for a folder that is a file")
	}
	r.g.fail = errors.New("no picture")
	if err := r.Screenshot(); err != nil {
		t.Fatal(err)
	}
	r.wait(2)
	if !errors.Is(r.got[1].Err, r.g.fail) || r.Screenshot() != nil {
		t.Errorf("got %v", r.got[1].Err)
	}
}
