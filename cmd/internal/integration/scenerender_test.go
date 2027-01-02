package integration_test

import (
	"encoding/binary"
	"math"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/testing/trogontest"
)

// triangle is a one-triangle mesh in the standard layout.
func triangle() *assets.Mesh {
	l := assets.StandardLayout
	m := &assets.Mesh{Name: "tri", Layout: l, VertexCount: 3, IndexFormat: assets.Index16}
	m.Vertices = make([]byte, 3*l.Stride())
	for v := range 3 {
		binary.LittleEndian.PutUint32(m.Vertices[v*int(l.Stride()):], math.Float32bits(float32(v)))
	}
	m.Indices = []byte{0, 0, 1, 0, 2, 0}
	m.Submeshes = []assets.Submesh{{IndexCount: 3, Bounds: assets.AABB{Max: [3]float32{2, 0, 0}}}}
	m.Materials = []assets.GUID{assets.NewGUID()} // the bake's default; instances pick their own
	m.Bounds = m.Submeshes[0].Bounds
	return m
}

type sceneApp struct {
	app *core.App
	dev *null.Plugin
	rp  *render.Plugin
	sr  *scenerender.Plugin
	w   *core.World
	s   world.Store
}

func startScene(t *testing.T, src *assetsplugin.MemSource) *sceneApp {
	t.Helper()
	return startSceneMode(t, src, "edit:room", core.WorldEdit)
}

func startSceneMode(t *testing.T, src *assetsplugin.MemSource, name string, mode core.WorldMode) *sceneApp {
	t.Helper()
	return startSceneSized(t, src, name, mode, 64, 36)
}
func startSceneSized(t *testing.T, src *assetsplugin.MemSource, name string, mode core.WorldMode, width, height uint32) *sceneApp {
	t.Helper()
	dev := null.NewPlugin(null.Config{})
	rp := render.NewPlugin(render.Config{})
	sr := scenerender.NewPlugin(scenerender.Config{Width: width, Height: height})
	app := core.NewApp(dev, rp, store.NewPlugin(), assetsplugin.NewPlugin(assetsplugin.Config{Source: src}), sr)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	w, err := app.CreateWorld(core.WorldConfig{Name: name, Mode: mode})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := world.StoreOf(w)
	return &sceneApp{app: app, dev: dev, rp: rp, sr: sr, w: w, s: s}
}

// spawn makes an entity with a transform and the given component values.
func (a *sceneApp) spawn(t *testing.T, n int, parent uuid.UUID, tr world.Transform, set func(world.Entity)) world.Entity {
	t.Helper()
	e, err := a.s.Spawn(id(n))
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.s.Add(e, world.TransformComponentID)
	if err != nil {
		t.Fatal(err)
	}
	*p.(*world.Transform) = tr
	if parent != (uuid.UUID{}) {
		q, _ := a.s.Add(e, world.ParentComponentID)
		q.(*world.Parent).Entity = parent
	}
	if set != nil {
		set(e)
	}
	return e
}

func (a *sceneApp) meshInstance(t *testing.T, e world.Entity, mi gfx.MeshInstance) {
	t.Helper()
	p, err := a.s.Add(e, gfx.MeshInstanceComponentID)
	if err != nil {
		t.Fatal(err)
	}
	*p.(*gfx.MeshInstance) = mi
}

// frameUntil runs frames until cond holds on the published packet, or
// fails.
func (a *sceneApp) frameUntil(t *testing.T, what string, cond func(*gfx.FramePacket) bool) *gfx.FramePacket {
	t.Helper()
	var last *gfx.FramePacket
	defer func() { // runs on t.Fatal too
		if t.Failed() && last != nil {
			t.Logf("%s: last packet %d instances, %d lights", what, len(last.Instances), len(last.Lights))
		}
	}()
	trogontest.FrameUntil(t, a.app, time.Second/60, what, func() bool {
		pk, ok := a.app.MustResource[*gfx.Packets]().Front()
		last = pk
		return ok && cond(pk)
	})
	return last
}

// settle runs frames until the scene is steady: nothing loads or builds in
// the background, and some frames in a row made and freed no GPU object.
func (a *sceneApp) settle(t *testing.T) {
	t.Helper()
	reg := a.app.MustResource[assets.Registry]()
	var last null.Counts
	still := 0
	a.frameUntil(t, "a steady scene", func(*gfx.FramePacket) bool {
		n, st := a.dev.Device().Counts(), a.rp.Renderer().Stats()
		if n.Creates != last.Creates || n.Releases != last.Releases ||
			reg.Pending() != 0 || st.Pipelines.Pending != 0 || st.PendingBVHs != 0 {
			still = 0
		}
		last = n
		still++
		return still > 8
	})
}

func near(a, b mgl32.Vec3) bool { return a.Sub(b).Len() < 1e-4 }

// TestSceneRenderDrawsTheWorld: entities with gfx.mesh_instance and
// gfx.light in a world store reach the frame packet at their global
// transforms, once their mesh and material assets are loaded and uploaded.
func TestSceneRenderDrawsTheWorld(t *testing.T) {
	src := assetsplugin.NewMemSource()
	meshG, matG, texG := assets.NewGUID(), assets.NewGUID(), assets.NewGUID()
	mat := assets.DefaultMaterial()
	mat.Name = "painted"
	mat.Textures[assets.SlotBaseColor].Texture = texG
	mat.Features = mat.DerivedFeatures()
	tex := &assets.Texture{Name: "albedo", Format: assets.TexRGBA8SRGB, Width: 1, Height: 1, Mips: [][]byte{{255, 0, 0, 255}}}
	for _, b := range [][]byte{assets.EncodeMesh(meshG, triangle()), assets.EncodeMaterial(matG, &mat), assets.EncodeTexture(texG, tex)} {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	a := startScene(t, src)
	before := a.dev.Device().Counts().Live.Total()

	ident := world.IdentityTransform()
	at := func(x, y, z float32) world.Transform { tr := ident; tr.Position = mgl32.Vec3{x, y, z}; return tr }

	// A parent at (1, 0, 0) with scale 2, and a child at (0, 1, 0) under it.
	parentTr := at(1, 0, 0)
	parentTr.Scale = mgl32.Vec3{2, 2, 2}
	parent := a.spawn(t, 1, uuid.UUID{}, parentTr, nil)
	a.meshInstance(t, parent, gfx.MeshInstance{Mesh: uuid.UUID(meshG), Material: uuid.UUID(matG), Color: mgl32.Vec4{1, 0.5, 0.25, 1}})
	child := a.spawn(t, 2, id(1), at(0, 1, 0), nil)
	a.meshInstance(t, child, gfx.MeshInstance{Mesh: uuid.UUID(meshG), Color: mgl32.Vec4{1, 1, 1, 1}})
	// A mesh that does not exist is never drawn, and does not stop the rest.
	missing := a.spawn(t, 3, uuid.UUID{}, at(5, 5, 5), nil)
	a.meshInstance(t, missing, gfx.MeshInstance{Mesh: uuid.UUID(assets.NewGUID()), Color: mgl32.Vec4{1, 1, 1, 1}})
	// A non-finite transform is not drawn.
	nan := a.spawn(t, 4, uuid.UUID{}, at(float32(math.NaN()), 0, 0), nil)
	a.meshInstance(t, nan, gfx.MeshInstance{Mesh: uuid.UUID(meshG), Color: mgl32.Vec4{1, 1, 1, 1}})
	// A spot light at (0, 3, 0) turned to point down.
	lampTr := at(0, 3, 0)
	lampTr.Rotation = mgl32.QuatRotate(-math.Pi/2, mgl32.Vec3{1, 0, 0})
	lamp := a.spawn(t, 5, uuid.UUID{}, lampTr, nil)
	lp, err := a.s.Add(lamp, gfx.SceneLightComponentID)
	if err != nil {
		t.Fatal(err)
	}
	if l := lp.(*gfx.SceneLight); *l != gfx.DefaultSceneLight() {
		t.Errorf("a new gfx.light is %+v, want the default", *l)
	} else {
		l.Type, l.Shadows = 1, true
	}

	pk := a.frameUntil(t, "both meshes and the material", func(pk *gfx.FramePacket) bool {
		return len(pk.Instances) == 2 && pk.Instances[0].Material != 0
	})
	byColor := map[float32]gfx.Instance{}
	for _, in := range pk.Instances {
		if in.Mesh == 0 {
			t.Error("an instance without a mesh")
		}
		byColor[in.Color[1]] = in
	}
	p, c := byColor[0.5], byColor[1]
	if got := p.Transform.Col(3).Vec3(); !near(got, mgl32.Vec3{1, 0, 0}) || !near(p.Transform.Col(0).Vec3(), mgl32.Vec3{2, 0, 0}) {
		t.Errorf("parent transform %v", p.Transform)
	}
	if got := c.Transform.Col(3).Vec3(); !near(got, mgl32.Vec3{1, 2, 0}) { // (1,0,0) + 2 * (0,1,0)
		t.Errorf("child at %v, want (1, 2, 0)", got)
	}
	if c.Material != 0 {
		t.Errorf("the child has no material asset but drew with material %d", c.Material)
	}
	if len(pk.Lights) != 1 {
		t.Fatalf("%d lights, want 1", len(pk.Lights))
	}
	l := pk.Lights[0]
	if l.Type != gfx.LightSpot || !l.Shadows || !near(l.Position, mgl32.Vec3{0, 3, 0}) || !near(l.Direction, mgl32.Vec3{0, -1, 0}) {
		t.Errorf("light %+v", l)
	}

	// Moving an entity moves its instance on the next frame.
	tr := a.s.Get(parent, world.TransformComponentID).(*world.Transform)
	tr.Position = mgl32.Vec3{-3, 0, 0}
	a.frameUntil(t, "the moved parent", func(pk *gfx.FramePacket) bool {
		for _, in := range pk.Instances {
			if in.Color[1] == 0.5 && near(in.Transform.Col(3).Vec3(), mgl32.Vec3{-3, 0, 0}) {
				return true
			}
		}
		return false
	})

	// A steady frame allocates nothing. The count covers every goroutine, so
	// the texture and the search for the missing mesh must be done.
	a.settle(t)
	if n := testing.AllocsPerRun(50, func() { _ = a.app.Frame(time.Second / 60) }); n != 0 {
		t.Errorf("a steady frame allocates %v times", n)
	}

	// The uploads are freed at shutdown: one mesh, one texture, one material.
	if a.dev.Device().Counts().Live.Total() <= before {
		t.Error("nothing was uploaded")
	}
}

// TestSceneRenderCameraSunAndRebuild: the first gfx.camera becomes the
// packet's view and the first gfx.sun its sun, and after a renderer
// rebuild the meshes are uploaded again to the new renderer and drawn.
func TestSceneRenderCameraSunAndRebuild(t *testing.T) {
	src := assetsplugin.NewMemSource()
	meshG := assets.NewGUID()
	if err := src.Put(assets.EncodeMesh(meshG, triangle())); err != nil {
		t.Fatal(err)
	}
	a := startScene(t, src)
	ident := world.IdentityTransform()

	// A camera at (0, 2, 10) turned 90 degrees left: it looks down -X.
	camTr := ident
	camTr.Position = mgl32.Vec3{0, 2, 10}
	camTr.Rotation = mgl32.QuatRotate(math.Pi/2, mgl32.Vec3{0, 1, 0})
	cam := a.spawn(t, 1, uuid.UUID{}, camTr, nil)
	cp, err := a.s.Add(cam, gfx.CameraComponentID)
	if err != nil {
		t.Fatal(err)
	}
	if *cp.(*gfx.Camera) != gfx.DefaultCamera() {
		t.Errorf("a new gfx.camera is %+v", *cp.(*gfx.Camera))
	}
	// A sun shining straight down.
	sunTr := ident
	sunTr.Rotation = mgl32.QuatRotate(-math.Pi/2, mgl32.Vec3{1, 0, 0})
	sun := a.spawn(t, 2, uuid.UUID{}, sunTr, nil)
	sp, _ := a.s.Add(sun, gfx.SunComponentID)
	sp.(*gfx.Sun).Shadows = true
	// Put the mesh in the camera's -X view. An offscreen mesh can draw
	// into a shadow map once and then legitimately disappear from commands.
	boxTr := ident
	boxTr.Position = mgl32.Vec3{-6, 2, 10}
	box := a.spawn(t, 3, uuid.UUID{}, boxTr, nil)
	a.meshInstance(t, box, gfx.MeshInstance{Mesh: uuid.UUID(meshG), Color: mgl32.Vec4{1, 1, 1, 1}})

	pk := a.frameUntil(t, "the view and the mesh", func(pk *gfx.FramePacket) bool {
		return len(pk.Views) == 1 && len(pk.Instances) == 1
	})
	v := pk.Views[0]
	if v.Width != 64 || v.Height != 36 || v.Target != gfx.TargetOffscreen {
		t.Errorf("view %dx%d target %d", v.Width, v.Height, v.Target)
	}
	// The camera's position maps to the view-space origin, and a point
	// 1 m to its -X is straight ahead (view -Z).
	if o := v.View.Mul4x1(mgl32.Vec4{0, 2, 10, 1}).Vec3(); !near(o, mgl32.Vec3{}) {
		t.Errorf("camera position in view space: %v", o)
	}
	if f := v.View.Mul4x1(mgl32.Vec4{-1, 2, 10, 1}).Vec3(); !near(f, mgl32.Vec3{0, 0, -1}) {
		t.Errorf("a point ahead of the camera in view space: %v", f)
	}
	if !near(pk.Sun.Direction, mgl32.Vec3{0, -1, 0}) || !pk.Sun.Shadows || pk.Sun.Color != (mgl32.Vec3{1, 1, 1}) {
		t.Errorf("sun %+v", pk.Sun)
	}

	// Require an indexed draw to a color target. Depth-only shadow
	// submissions cannot prove that the camera sees the uploaded mesh.
	waitForDraw := func(stage string) {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
			if err := a.app.Frame(time.Second / 60); err != nil {
				t.Fatal(err)
			}
			list := a.dev.Device().LastSubmit()
			colorPass := false
			for _, cmd := range list.Cmds {
				switch cmd.Op {
				case gfx.OpBeginPass:
					colorPass = list.Passes[cmd.Index].Color.Target != 0
				case gfx.OpEndPass:
					colorPass = false
				case gfx.OpDrawIndexed:
					if colorPass {
						return
					}
				}
			}
		}
		t.Fatalf("no mesh draw in a color pass %s the renderer rebuild", stage)
	}
	waitForDraw("before")

	// Rebuild the renderer between frames: the new one starts with no
	// meshes, and the scene renderer must upload the world's again.
	if err := a.rp.Rebuild(a.app, nil); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the frame that was already extracted may hold old handles
		if err := a.app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
	}
	waitForDraw("after")
}

// TestSceneExtractorOtherWorld: the gfx.SceneExtractor resource draws any
// world on demand, not only the one the frame loop draws, and counts the
// instances waiting for an asset to load.
func TestSceneExtractorOtherWorld(t *testing.T) {
	src := assetsplugin.NewMemSource()
	meshG := assets.NewGUID()
	if err := src.Put(assets.EncodeMesh(meshG, triangle())); err != nil {
		t.Fatal(err)
	}
	a := startScene(t, src) // the frame loop draws "edit:room", which stays empty
	w2, err := a.app.CreateWorld(core.WorldConfig{Name: "edit:other", Mode: core.WorldEdit})
	if err != nil {
		t.Fatal(err)
	}
	s2, _ := world.StoreOf(w2)
	for i, g := range []uuid.UUID{uuid.UUID(meshG), uuid.UUID(assets.NewGUID())} { // the second mesh does not exist
		e, err := s2.Spawn(id(100 + i))
		if err != nil {
			t.Fatal(err)
		}
		tr, _ := s2.Add(e, world.TransformComponentID)
		*tr.(*world.Transform) = world.IdentityTransform()
		mi, _ := s2.Add(e, gfx.MeshInstanceComponentID)
		*mi.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: g, Color: mgl32.Vec4{1, 1, 1, 1}}
	}
	ex := a.app.MustResource[gfx.SceneExtractor]()
	deadline := time.Now().Add(10 * time.Second)
	sawPending := false
	for {
		if err := a.app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
		if pk, ok := a.app.MustResource[*gfx.Packets]().Front(); ok && len(pk.Instances) != 0 {
			t.Fatalf("the frame loop drew %d instances of the other world", len(pk.Instances))
		}
		var pk gfx.FramePacket
		pending, err := ex.ExtractWorld(w2, &pk)
		if err != nil {
			t.Fatal(err)
		}
		sawPending = sawPending || pending > 0
		if pending == 0 && len(pk.Instances) == 1 {
			if len(pk.Views) != 0 {
				t.Errorf("ExtractWorld added %d views", len(pk.Views))
			}
			break
		}
		if pending > len(pk.Instances)+2 || time.Now().After(deadline) {
			t.Fatalf("%d instances, %d pending", len(pk.Instances), pending)
		}
		time.Sleep(time.Millisecond)
	}
	t.Logf("a load was pending at first: %v", sawPending)
}

// TestSceneRenderInterpolatesPlayWorlds: on a play world an entity is drawn
// between its pose at the previous tick and its current one, blended by
// the frame's alpha (blueprint §3), and an entity with nothing to blend
// from is drawn where it is: a new one does not blend in from the origin,
// and a teleported one does not sweep across the world until the next
// tick (§15.1).
func TestSceneRenderInterpolatesPlayWorlds(t *testing.T) {
	src := assetsplugin.NewMemSource()
	meshG := assets.NewGUID()
	if err := src.Put(assets.EncodeMesh(meshG, triangle())); err != nil {
		t.Fatal(err)
	}
	a := startSceneMode(t, src, "play:room", core.WorldPlay)
	tick := time.Second / time.Duration(a.app.Clock().TickRate())
	at := func(x float32) world.Transform {
		tr := world.IdentityTransform()
		tr.Position = mgl32.Vec3{x, 0, 0}
		return tr
	}
	add := func(n int, x float32, red float32) world.Entity {
		e := a.spawn(t, n, uuid.UUID{}, at(x), nil)
		a.meshInstance(t, e, gfx.MeshInstance{Mesh: uuid.UUID(meshG), Color: mgl32.Vec4{red, 1, 1, 1}})
		return e
	}
	drawnX := func(pk *gfx.FramePacket, red float32) (float32, bool) {
		for _, in := range pk.Instances {
			if in.Color[0] == red {
				return in.Transform.Col(3).X(), true
			}
		}
		return 0, false
	}
	mover := add(1, 0, 0.5)
	a.frameUntil(t, "the mover", func(pk *gfx.FramePacket) bool { _, ok := drawnX(pk, 0.5); return ok })

	// The mover steps 10 m per tick; frames of 0.4 ticks land between ticks.
	blended := 0
	x := float32(0)
	for range 12 {
		x += 10
		a.s.Get(mover, world.TransformComponentID).(*world.Transform).Position[0] = x
		for range 3 {
			if err := a.app.Frame(tick * 2 / 5); err != nil {
				t.Fatal(err)
			}
			pk, _ := a.app.MustResource[*gfx.Packets]().Front()
			got, ok := drawnX(pk, 0.5)
			if !ok {
				t.Fatal("the mover is not drawn")
			}
			prev, _ := a.s.Previous(mover)
			cur := a.s.Get(mover, world.GlobalTransformComponentID).(*world.GlobalTransform)
			alpha := a.app.Clock().Alpha()
			want := prev.Position[0] + (cur.Position[0]-prev.Position[0])*alpha
			if d := got - want; d > 1e-3 || d < -1e-3 {
				t.Fatalf("drawn at x %v; want %v (previous %v, current %v, alpha %v)", got, want, prev.Position[0], cur.Position[0], alpha)
			}
			if alpha > 0 && alpha < 1 && prev.Position[0] != cur.Position[0] {
				blended++
			}
		}
	}
	if blended == 0 {
		t.Fatal("no frame was drawn between two ticks")
	}

	// A new entity, and a teleported one, are drawn where they are on every
	// frame until the next tick has moved them on.
	add(2, 500, 0.25)
	a.s.Get(mover, world.TransformComponentID).(*world.Transform).Position[0] = 1000
	if err := a.s.Teleport(mover); err != nil {
		t.Fatal(err)
	}
	sawFresh, ticks := 0, a.app.Clock().Tick()
	for a.app.Clock().Tick() < ticks+2 {
		if err := a.app.Frame(tick * 2 / 5); err != nil {
			t.Fatal(err)
		}
		pk, _ := a.app.MustResource[*gfx.Packets]().Front()
		if fx, ok := drawnX(pk, 0.25); ok {
			sawFresh++
			if fx != 500 {
				t.Fatalf("the new entity is drawn at x %v, want 500 (it blended in from somewhere)", fx)
			}
		}
		// Before the tick that applies the teleport the mover still blends
		// between its last two ticks; from that tick on it is at 1000.
		mx, _ := drawnX(pk, 0.5)
		if a.app.Clock().Tick() == ticks {
			if mx < x-10 || mx > x {
				t.Fatalf("before the teleport's tick the mover is drawn at x %v, outside [%v, %v]", mx, x-10, x)
			}
		} else if mx != 1000 {
			t.Fatalf("the teleported mover is drawn at x %v, not at 1000: it sweeps from %v", mx, x)
		}
	}
	if sawFresh == 0 {
		t.Fatal("the new entity was never drawn")
	}
}

// TestSceneRenderSkipsZeroTickFrames: a frame that runs no tick and changes
// nothing the extraction reads does not extract; it draws the last packet
// again (blueprint §15.1, "Frames with zero ticks"). A change on an edit
// world (through the command target, as the editor's command bus writes),
// a camera moved through a pointer and reported with Touch (edit worlds do
// not propagate unreported pointer writes, see world.Store.Changes), or on a
// play world a new alpha while something is moving, does extract.
func TestSceneRenderSkipsZeroTickFrames(t *testing.T) {
	src := assetsplugin.NewMemSource()
	meshG := assets.NewGUID()
	if err := src.Put(assets.EncodeMesh(meshG, triangle())); err != nil {
		t.Fatal(err)
	}

	t.Run("EditWorld", func(t *testing.T) {
		a := startScene(t, src)
		cam := a.spawn(t, 1, uuid.UUID{}, world.IdentityTransform(), nil)
		if _, err := a.s.Add(cam, gfx.CameraComponentID); err != nil {
			t.Fatal(err)
		}
		box := a.spawn(t, 2, uuid.UUID{}, world.IdentityTransform(), nil)
		a.meshInstance(t, box, gfx.MeshInstance{Mesh: uuid.UUID(meshG), Color: mgl32.Vec4{1, 1, 1, 1}})
		a.frameUntil(t, "the view and the mesh, and no asset loading", func(pk *gfx.FramePacket) bool {
			return len(pk.Views) == 1 && len(pk.Instances) == 1 && a.app.MustResource[assets.Registry]().Pending() == 0
		})
		pks := a.app.MustResource[*gfx.Packets]()
		// zeroTick runs a frame with no tick and reports whether it
		// extracted.
		zeroTick := func() bool {
			t.Helper()
			n, ticks := a.sr.Extractions(), a.app.Clock().Tick()
			if err := a.app.Frame(0); err != nil {
				t.Fatal(err)
			}
			if a.app.Clock().Tick() != ticks {
				t.Fatal("Frame(0) ran a tick")
			}
			return a.sr.Extractions() != n
		}
		zeroTick() // settles anything the last ticking frame left
		front, _ := pks.Front()
		published, reused := pks.Published(), pks.Reused()
		was := *front
		for range 3 {
			if zeroTick() {
				t.Fatal("a zero-tick frame with nothing changed extracted")
			}
		}
		if f, _ := pks.Front(); f != front || pks.Published() != published || pks.Reused() != reused+3 {
			t.Fatalf("the skipped frames did not keep the front packet: published %d -> %d, reused %d -> %d",
				published, pks.Published(), reused, pks.Reused())
		}
		if front.Frame != was.Frame || len(front.Instances) != 1 || len(front.Views) != 1 {
			t.Fatal("the front packet changed on a skipped frame")
		}
		if a.rp.Failures() != 0 {
			t.Fatalf("drawing the kept packet failed: %v", a.rp.Err())
		}

		// An edit through the command target: the instance turns red.
		target := a.s.(core.CommandTarget)
		ref := core.FieldRef{Entity: id(2), Component: gfx.MeshInstanceComponentID, Field: 3}
		if err := target.WriteField(ref, core.Vec4Value([4]float32{1, 0, 0, 1})); err != nil {
			t.Fatal(err)
		}
		if !zeroTick() {
			t.Fatal("a zero-tick frame after an edit did not extract")
		}
		if f, _ := pks.Front(); f.Instances[0].Color != (mgl32.Vec4{1, 0, 0, 1}) {
			t.Fatalf("the edit is not drawn: colour %v", f.Instances[0].Color)
		}
		if zeroTick() {
			t.Fatal("the frame after the edit's extracted again")
		}

		// Edit worlds skip propagation until pointer writes are reported.
		f, _ := pks.Front()
		view := f.Views[0].View
		a.s.Get(cam, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{0, 0, 5}
		if zeroTick() {
			t.Fatal("an unreported pointer write triggered extraction")
		}
		a.s.Touch()
		if !zeroTick() {
			t.Fatal("a zero-tick frame after the camera moved did not extract")
		}
		if f, _ := pks.Front(); f.Views[0].View == view {
			t.Fatal("the moved camera is not drawn")
		}
		if zeroTick() {
			t.Fatal("the frame after the camera move extracted again")
		}

		// A frame that runs a tick always extracts.
		n := a.sr.Extractions()
		if err := a.app.Frame(time.Second); err != nil {
			t.Fatal(err)
		}
		if a.sr.Extractions() == n {
			t.Fatal("a frame with ticks did not extract")
		}
	})

	t.Run("PlayWorld", func(t *testing.T) {
		a := startSceneMode(t, src, "play:room", core.WorldPlay)
		tick := time.Second / time.Duration(a.app.Clock().TickRate())
		e := a.spawn(t, 1, uuid.UUID{}, world.IdentityTransform(), nil)
		a.meshInstance(t, e, gfx.MeshInstance{Mesh: uuid.UUID(meshG), Color: mgl32.Vec4{1, 1, 1, 1}})
		a.frameUntil(t, "the mesh, and no asset loading", func(pk *gfx.FramePacket) bool {
			return len(pk.Instances) == 1 && a.app.MustResource[assets.Registry]().Pending() == 0
		})
		// Two more ticks: the entity's previous pose is its current one.
		for range 2 {
			if err := a.app.Frame(tick); err != nil {
				t.Fatal(err)
			}
		}
		// Frames of a fifth of a tick: most run no tick, and each has a
		// new alpha. Nothing moves, so those do not extract.
		frames := func() (zero, extracted int) {
			for range 20 {
				n, ticks := a.sr.Extractions(), a.app.Clock().Tick()
				if err := a.app.Frame(tick / 5); err != nil {
					t.Fatal(err)
				}
				if a.app.Clock().Tick() == ticks {
					zero++
					if a.sr.Extractions() != n {
						extracted++
					}
				}
			}
			return zero, extracted
		}
		if zero, extracted := frames(); zero == 0 || extracted != 0 {
			t.Fatalf("%d zero-tick frames with nothing moving, %d extracted; want some and none", zero, extracted)
		}
		// Now it moved in the last tick: until the next tick, every
		// zero-tick frame draws a new blend, so every one extracts.
		zero, extracted := 0, 0
		for i := range 4 {
			a.s.Get(e, world.TransformComponentID).(*world.Transform).Position[0] = float32(i + 1)
			if err := a.app.Frame(tick); err != nil {
				t.Fatal(err)
			}
			for range 3 {
				n, ticks := a.sr.Extractions(), a.app.Clock().Tick()
				if err := a.app.Frame(tick / 5); err != nil {
					t.Fatal(err)
				}
				if a.app.Clock().Tick() != ticks {
					break // that tick found it where it was: no longer moving
				}
				zero++
				if a.sr.Extractions() != n {
					extracted++
				}
			}
		}
		if zero == 0 || extracted != zero {
			t.Fatalf("%d zero-tick frames while moving, %d extracted; want all", zero, extracted)
		}
	})
}

// TestFOVHorPlus checks the extracted camera, including the aspect ratio
// the scene renderer actually passes to the reverse-Z projection.
func TestFOVHorPlus(t *testing.T) {
	const vertical = 1.04
	for _, size := range [][2]uint32{{1280, 800}, {2560, 1080}, {1024, 768}, {3840, 2160}} {
		w, h := size[0], size[1]
		a := startSceneSized(t, assetsplugin.NewMemSource(), "edit:room", core.WorldEdit, w, h)
		a.spawn(t, 1, uuid.UUID{}, world.IdentityTransform(), func(e world.Entity) {
			raw, err := a.s.Add(e, gfx.CameraComponentID)
			if err != nil {
				t.Fatal(err)
			}
			*raw.(*gfx.Camera) = gfx.Camera{FovY: vertical, Near: .05}
		})
		p := a.frameUntil(t, "camera", func(p *gfx.FramePacket) bool { return len(p.Views) == 1 })
		v := p.Views[0]
		x := 2 * math.Atan(1/math.Abs(float64(v.Proj[0])))
		y := 2 * math.Atan(1/math.Abs(float64(v.Proj[5])))
		wantX := 2 * math.Atan(math.Tan(vertical/2)*float64(w)/float64(h))
		if v.Width != w || v.Height != h || !(math.Abs(x-wantX) < 1e-6 && math.Abs(y-vertical) < 1e-6) {
			t.Fatalf("%dx%d horizontal %f vertical %f", w, h, x, y)
		}
		t.Logf("%dx%d horizontal %.5f vertical %.5f", w, h, x, y)
	}
}

// A new level begins without the tracks of the one before, and a rewind by
// rollback, which restarts the world too, keeps them.
func TestSceneTracksOfNewLevel(t *testing.T) {
	a := startSceneMode(t, assetsplugin.NewMemSource(), "one", core.WorldPlay)
	fill := func(x float32) world.Entity {
		add := func(e world.Entity, c core.ComponentID) any {
			v, err := a.s.Add(e, c)
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
		a.spawn(t, 1, uuid.UUID{}, world.IdentityTransform(), func(e world.Entity) { add(e, gfx.CameraComponentID) })
		a.spawn(t, 2, uuid.UUID{}, world.IdentityTransform(), func(e world.Entity) { add(e, gfx.SceneTracksComponentID) })
		at := world.IdentityTransform()
		at.Position[0] = x
		return a.spawn(t, 3, uuid.UUID{}, at, func(e world.Entity) {
			add(e, gfx.SceneTrackSourceComponentID).(*gfx.SceneTrackSource).Shape = core.MustText("box")
		})
	}
	roll := func(wheel world.Entity, from float32) *gfx.FramePacket {
		for i := range 10 {
			a.s.Get(wheel, world.TransformComponentID).(*world.Transform).Position[0] = from + float32(i)*.1
			a.s.Touch()
			if err := a.app.Frame(time.Second / 60); err != nil {
				t.Fatal(err)
			}
		}
		pk, _ := a.app.MustResource[*gfx.Packets]().Front()
		return pk
	}
	begins := func(name string, reset uint32, pk *gfx.FramePacket, x float32) {
		t.Helper()
		if len(pk.TrailStamps) == 0 || pk.Trails.Size == 0 {
			t.Fatalf("%s: no tracks", name)
		}
		if pk.Trails.Reset == reset {
			t.Errorf("%s: the renderer keeps the old tracks", name)
		}
		for _, s := range pk.TrailStamps {
			if s.From[0] < x-.01 {
				t.Errorf("%s: a track from %v to %v is left", name, s.From, s.To)
				break
			}
		}
	}
	wheel := fill(0)
	pk := roll(wheel, 0)
	reset, n := pk.Trails.Reset, len(pk.TrailStamps)
	a.w.Restarted()
	if pk = roll(wheel, 1); pk.Trails.Reset != reset || len(pk.TrailStamps) <= n {
		t.Errorf("a rewind leaves %d stamps of %d, Reset %d after %d", len(pk.TrailStamps), n, pk.Trails.Reset, reset)
	}

	if err := a.app.DestroyWorld(a.w); err != nil {
		t.Fatal(err)
	}
	w, err := a.app.CreateWorld(core.WorldConfig{Name: "two", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	a.w = w
	a.s, _ = world.StoreOf(w)
	reset = pk.Trails.Reset
	pk = roll(fill(3), 3)
	begins("a new world", reset, pk, 3)

	// The world plugin empties the store and loads another scene into it.
	for a.s.Len() > 0 {
		if err := a.s.Destroy(a.s.At(0)); err != nil {
			t.Fatal(err)
		}
	}
	reset = pk.Trails.Reset
	wheel = fill(5)
	w.SetDerivedResource(&world.PrefabDiagnostics{Scene: id(9)})
	w.Restarted()
	begins("a new scene", reset, roll(wheel, 5), 5)
}
