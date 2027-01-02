package integration_test

import (
	"context"
	"encoding/binary"
	"math"
	"sync/atomic"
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
)

// slowSource serves baked assets after a delay, as a slow disk or a cold
// network mount would, honouring the load's context.
type slowSource struct {
	inner *assetsplugin.MemSource
	delay time.Duration
	opens atomic.Int32
}

func (s *slowSource) Open(ctx context.Context, g assets.GUID) ([]byte, error) {
	s.opens.Add(1)
	select {
	case <-time.After(s.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.inner.Open(ctx, g)
}

// gridMesh is a mesh of 2*n*n triangles over a unit square, with 32-bit
// indices, drawn with material mat.
func gridMesh(n int, mat assets.GUID) *assets.Mesh {
	l := assets.StandardLayout
	stride := int(l.Stride())
	verts := (n + 1) * (n + 1)
	m := &assets.Mesh{Name: "grid", Layout: l, VertexCount: uint32(verts), IndexFormat: assets.Index32}
	m.Vertices = make([]byte, verts*stride)
	pos, _ := l.Offset(assets.AttrPosition)
	nrm, _ := l.Offset(assets.AttrNormal)
	put := func(o int, f ...float32) {
		for i, x := range f {
			binary.LittleEndian.PutUint32(m.Vertices[o+4*i:], math.Float32bits(x))
		}
	}
	for y := 0; y <= n; y++ {
		for x := 0; x <= n; x++ {
			o := (y*(n+1) + x) * stride
			put(o+int(pos), float32(x)/float32(n), float32(y)/float32(n), float32((x*7+y*13)%17)/100)
			put(o+int(nrm), 0, 0, 1)
		}
	}
	m.Indices = make([]byte, 0, 6*n*n*4)
	for y := range n {
		for x := range n {
			i := uint32(y*(n+1) + x)
			for _, v := range [6]uint32{i, i + 1, i + uint32(n) + 1, i + 1, i + uint32(n) + 2, i + uint32(n) + 1} {
				m.Indices = binary.LittleEndian.AppendUint32(m.Indices, v)
			}
		}
	}
	m.Submeshes = []assets.Submesh{{IndexCount: uint32(6 * n * n), Bounds: assets.AABB{Max: [3]float32{1, 1, 0.17}}}}
	m.Materials = []assets.GUID{mat}
	m.Bounds = m.Submeshes[0].Bounds
	return m
}

// probesPlugin places room probes in every frame's packet once they are
// made, as a level's probe components would.
type probesPlugin struct {
	core.BasePlugin
	ids []gfx.ProbeID
}

func (*probesPlugin) ID() string { return "test.probes" }

func (*probesPlugin) Requires() []core.Capability { return []core.Capability{gfx.CapRenderer} }

func (p *probesPlugin) Build(app *core.App) error {
	return app.AddSystem(core.PostUpdate, core.System{
		Name:      "test.probes",
		After:     []string{scenerender.SystemExtract},
		Before:    []string{render.SystemPublish},
		WritesRes: core.Types(core.T[*gfx.Packets]()),
		Run: func(ctx *core.SystemCtx) {
			pk := ctx.MustResource[*gfx.Packets]()
			if len(p.ids) == 0 || !pk.Extract(ctx.Time()) {
				return
			}
			for i, id := range p.ids {
				x := float32(i * 10)
				pk.Back().Probes = append(pk.Back().Probes, gfx.ProbePlacement{Probe: id, Position: mgl32.Vec3{x, 1, 0},
					BoxMin: mgl32.Vec3{x - 4, 0, -4}, BoxMax: mgl32.Vec3{x + 4, 3, 4}})
			}
		},
	})
}

// create makes the probes, between frames; the next frame places them.
func (p *probesPlugin) create(t *testing.T, r gfx.Renderer) {
	for range render.MaxProbes {
		id, err := r.CreateProbe("room")
		if err != nil {
			t.Fatal(err)
		}
		p.ids = append(p.ids, id)
	}
}

// TestFramesKeepComingDuringLoads is edge case 211 (§15: the OS marks
// the window "not responding"): the loop must keep turning, so the window
// keeps pumping events and presenting, while a large asset load, pipeline
// builds, a large mesh's ray-tracing BVH and room-probe captures are under
// way. A material with two 2048x2048 textures (about 21 MiB each with
// mips) and a mesh of 1.28 million triangles stream in from a source that
// takes a second per asset, every shader compiled meanwhile takes a second
// too, and eight room probes are placed at once. Frames run back to back
// the whole time; each must finish well within the bound, which a single
// load, compile or BVH build on the frame would exceed twice over (the
// BVH takes about 1.2 s), the renderer must count no pipeline compiled
// inside a frame, and no frame may capture more than one probe (a capture
// draws the scene six times on the GPU, which the null device does not
// time). The bound is loose (a frame on the null device takes a fraction
// of a millisecond, about one under -race; the frame that uploads the
// large mesh copies it, about 0.1 s) so a loaded CI machine does not fail
// it; what it rules out is the frame waiting on a load or a build. Checked
// both ways: building a material's pipelines on the caller of
// CreateMaterial, reading an asset from the source on the caller of
// Request, or building a mesh's BVH in CreateMesh makes a frame take one
// to two seconds and fails the test, and capturing every pending probe in
// one frame fails it too.
//
// Under -race the mesh is smaller (its BVH build is about ten times
// slower there).
//
// The built-in passes are not prewarmed: the renderer queues them for its
// background builder when it starts, so not even the first frames compile
// one (with render.Config.NoBackgroundPrewarm, the first frame compiles
// them all and the test fails).
func TestFramesKeepComingDuringLoads(t *testing.T) {
	const (
		assetDelay  = time.Second
		shaderDelay = time.Second
		frameBound  = 500 * time.Millisecond
	)

	// A material with large base colour and normal textures, and a mesh.
	big := func(name string, f assets.TextureFormat) *assets.Texture {
		tex := &assets.Texture{Name: name, Format: f, Width: 2048, Height: 2048}
		for i := range assets.MaxMips(2048, 2048) {
			w, h := tex.MipSize(i)
			mip := make([]byte, f.MipBytes(w, h))
			for j := range mip {
				mip[j] = byte(j * (i + 1))
			}
			tex.Mips = append(tex.Mips, mip)
		}
		return tex
	}
	meshG, matG, baseG, normalG, gridG := assets.NewGUID(), assets.NewGUID(), assets.NewGUID(), assets.NewGUID(), assets.NewGUID()
	gridN := 800 // 1.28 million triangles
	if raceDetector {
		gridN = 300
	}
	mat := assets.DefaultMaterial()
	mat.Name = "streamed"
	mat.Textures[assets.SlotBaseColor].Texture = baseG
	mat.Textures[assets.SlotNormal].Texture = normalG
	mat.Features = mat.DerivedFeatures()
	mem := assetsplugin.NewMemSource()
	for _, b := range [][]byte{
		assets.EncodeMesh(meshG, triangle()),
		assets.EncodeMaterial(matG, &mat),
		assets.EncodeTexture(baseG, big("base", assets.TexRGBA8SRGB)),
		assets.EncodeTexture(normalG, big("normal", assets.TexRGBA8)),
		assets.EncodeMesh(gridG, gridMesh(gridN, matG)),
	} {
		if err := mem.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	src := &slowSource{inner: mem, delay: assetDelay}

	// Shader compiles turn slow once the built-in passes are built.
	var slow atomic.Bool
	var slowCompiles atomic.Int32
	dev := null.NewPlugin(null.Config{RejectShader: func(string) error {
		if slow.Load() {
			slowCompiles.Add(1)
			time.Sleep(shaderDelay)
		}
		return nil
	}})
	probes := &probesPlugin{}
	app := core.NewApp(dev, render.NewPlugin(render.Config{}), store.NewPlugin(),
		assetsplugin.NewPlugin(assetsplugin.Config{Source: src}), scenerender.NewPlugin(scenerender.Config{Width: 64, Height: 36}), probes)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	w, err := app.CreateWorld(core.WorldConfig{Name: "edit:responsive", Mode: core.WorldEdit})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := world.StoreOf(w)
	spawn := func(n int, z float32) world.Entity {
		e, err := s.Spawn(id(n))
		if err != nil {
			t.Fatal(err)
		}
		p, err := s.Add(e, world.TransformComponentID)
		if err != nil {
			t.Fatal(err)
		}
		tr := world.IdentityTransform()
		tr.Position = mgl32.Vec3{0, 0, z}
		*p.(*world.Transform) = tr
		return e
	}
	if _, err := s.Add(spawn(1, 2), gfx.CameraComponentID); err != nil {
		t.Fatal(err)
	}
	r := app.MustResource[gfx.Renderer]()
	packets := app.MustResource[*gfx.Packets]()

	// The built-in passes build at normal speed on the background builder,
	// where the renderer queues them when it starts (nothing calls
	// PrewarmBuiltins); frames keep coming meanwhile, and then an empty
	// view settles.
	deadline := time.Now().Add(time.Minute)
	for {
		if err := app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
		if pk, ok := packets.Front(); ok && len(pk.Views) == 1 && r.Settled(pk.Revision).Settled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the empty scene did not settle")
		}
		time.Sleep(time.Millisecond)
	}
	stats0 := r.Stats()
	before := stats0.Pipelines
	slow.Store(true)
	probes.create(t, r)

	// The streamed entities: their meshes, material and textures load
	// slowly, the material's pipelines compile slowly, and the grid's BVH
	// takes long to build.
	for i, mesh := range []assets.GUID{meshG, gridG} {
		e := spawn(2+i, -4)
		p, err := s.Add(e, gfx.MeshInstanceComponentID)
		if err != nil {
			t.Fatal(err)
		}
		mi := gfx.MeshInstance{Mesh: uuid.UUID(mesh), Color: mgl32.Vec4{1, 1, 1, 1}}
		if mesh == meshG {
			mi.Material = uuid.UUID(matG) // the grid draws with its own, the same
		}
		*p.(*gfx.MeshInstance) = mi
	}

	reg := app.MustResource[assets.Registry]()
	loaded := func(g assets.GUID) bool {
		h, ok := reg.Lookup(g)
		if !ok {
			return false
		}
		_, ok = reg.Texture(h)
		return ok
	}
	start := time.Now()
	var frames int
	var longest time.Duration
	var longestAt int
	var captures, mostCaptures uint64
	deadline = start.Add(2 * time.Minute)
	for {
		t0 := time.Now()
		c0 := r.Stats().ProbeCaptures
		if err := app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(t0); d > longest {
			longest, longestAt = d, frames
		}
		rs := r.Stats()
		captures += rs.ProbeCaptures - c0
		mostCaptures = max(mostCaptures, rs.ProbeCaptures-c0)
		frames++
		if pk, ok := packets.Front(); ok && len(pk.Instances) == 2 && pk.Instances[0].Material != 0 && pk.Instances[1].Material != 0 &&
			loaded(baseG) && loaded(normalG) && reg.Pending() == 0 && r.Settled(pk.Revision).Settled &&
			rs.PendingBVHs == 0 && rs.MeshBVHs >= stats0.MeshBVHs+2 {
			break // drawn with its textures, its pipelines, BVHs and probes built
		}
		if time.Now().After(deadline) {
			t.Fatalf("the streamed entity was not drawn with its material in time (%d frames)", frames)
		}
	}
	elapsed := time.Since(start)
	after := r.Stats().Pipelines
	t.Logf("%d frames in %v while %d assets streamed, %d shaders compiled slowly, %d BVHs were built and %d probes captured; longest frame %v (frame %d); pipelines built in the background %d",
		frames, elapsed.Round(time.Millisecond), src.opens.Load(), slowCompiles.Load(), r.Stats().MeshBVHs-stats0.MeshBVHs,
		captures, longest, longestAt, after.Background-before.Background)

	// No frame waited on a load or a build...
	if longest > frameBound {
		t.Errorf("a frame took %v (frame %d of %d), over the %v bound: the loop waited on a load or a build", longest, longestAt, frames, frameBound)
	}
	if after.InFrame != before.InFrame {
		t.Errorf("%d pipelines were compiled inside a frame", after.InFrame-before.InFrame)
	}
	if n := r.Stats().Pipelines.InFrame; n != 0 {
		t.Errorf("%d pipelines were compiled inside a frame since the start", n)
	}
	if mostCaptures > 1 {
		t.Errorf("a frame captured %d room probes; they must be spread, one a frame", mostCaptures)
	}
	// ... frames kept coming, at the bound's pace at the very least ...
	if want := int(elapsed / frameBound); frames < want {
		t.Errorf("%d frames in %v, fewer than %d", frames, elapsed, want)
	}
	// ... while the slow work really happened, and took its time.
	if captures < render.MaxProbes {
		t.Errorf("%d probe captures, want the %d placed", captures, render.MaxProbes)
	}
	if n := src.opens.Load(); n < 5 {
		t.Errorf("only %d assets were read from the slow source", n)
	}
	if slowCompiles.Load() == 0 || after.Background == before.Background {
		t.Errorf("no pipeline was built in the background after the switch: %d slow compiles, stats %+v", slowCompiles.Load(), after)
	}
	if elapsed < 2*assetDelay {
		t.Errorf("the loads finished in %v, faster than the source can serve them: the test did not wait on them", elapsed)
	}
}
