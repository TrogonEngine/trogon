// Go overlay for the integrated terrain package. The renderer, world,
// uploader and GPU are real. Only the controlled camera is supplied here.
package terrain

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/world"
	worldplugin "github.com/trogonengine/core/world"
	"github.com/trogonengine/procedural"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/wgpu"
)

const width, height = 960, 540
const size = 16

type survey struct {
	core.BasePlugin
	gfx.SceneExtractor
	eye mgl32.Vec3
}

func (*survey) ID() string { return "scenerender" }
func (*survey) Requires() []core.Capability {
	return []core.Capability{world.Capability, gfx.CapRenderer}
}
func (c *survey) Build(app *core.App) error {
	app.SetResource[gfx.SceneExtractor](c)
	return app.AddSystem(core.PostUpdate, core.System{Name: systemExtract, Before: []string{systemPublish},
		WritesRes: core.Types(core.T[*gfx.Packets]()), Run: func(ctx *core.SystemCtx) {
			pk := ctx.MustResource[*gfx.Packets]()
			if !pk.Extract(ctx.Time()) {
				return
			}
			p := pk.Back()
			p.Views = append(p.Views, gfx.View{Width: width, Height: height,
				View:  mgl32.LookAtV(c.eye, c.eye.Sub(mgl32.Vec3{0, 1, 0}), mgl32.Vec3{0, 0, -1}),
				Proj:  gfx.PerspectiveReverseZ(.94, float32(width)/height, .1),
				Clear: gfx.Color{R: 1, B: 1, A: 1}})
			p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.35, -.8, .4}.Normalize(), Color: mgl32.Vec3{2, 2, 2}, Ambient: .6}
		}})
}

// Capture exactly the vertices sent to the device. Cache edge positions
// and normals once per upload, then inspect each published frame.
type observer struct {
	gfx.Renderer
	edges map[gfx.MeshID][4][]edgePoint
}

func (o *observer) CreateMesh(m *gfx.MeshData) (gfx.MeshID, error) {
	id, err := o.Renderer.CreateMesh(m)
	if err == nil && m.Label == "terrain" {
		var all [4][]edgePoint
		for side := range all {
			all[side] = edge(*m, side, size)
		}
		o.edges[id] = all
	}
	return id, err
}
func (o *observer) DestroyMesh(id gfx.MeshID) error {
	delete(o.edges, id)
	return o.Renderer.DestroyMesh(id)
}

type measurement struct {
	Frame                                             int
	X, Z, View                                        float32
	Patches, Shared, Mixed, Corners, Holes            int
	Draws, Instances, HeapBytes, TaggedBytes, Uploads uint64
	SubmitNS, ReadbackNS                              int64
}

func checkEdges(t *testing.T, o *observer, packet *gfx.FramePacket, m *measurement) {
	t.Helper()
	ground := make(map[procedural.Cell][4][]edgePoint)
	for _, in := range packet.Instances {
		e, ok := o.edges[in.Mesh]
		if !ok {
			continue
		} // water
		c := procedural.Cell{X: int32(in.Transform[12]) / size, Z: int32(in.Transform[14]) / size}
		if _, dup := ground[c]; dup {
			t.Fatalf("duplicate patch %v", c)
		}
		ground[c] = e
	}
	m.Patches = len(ground)
	centre := procedural.Cell{X: int32(math.Floor(float64(m.X) / size)), Z: int32(math.Floor(float64(m.Z) / size))}
	for _, c := range square(centre.X, centre.Z, 1) {
		if _, ok := ground[c]; !ok {
			t.Fatalf("frame %d missing ground at %v", m.Frame, c)
		}
	}
	for c, e := range ground {
		for _, side := range []int{1, 3} {
			adj, ok := ground[procedural.Cell{X: c.X + sides[side].X, Z: c.Z + sides[side].Z}]
			if !ok {
				continue
			}
			a, b := e[side], adj[side^1]
			if len(a) < 2 || a[0].at != 0 || a[len(a)-1].at != size || !slices.Equal(a, b) {
				t.Fatalf("frame %d mismatched positions or normals at %v side %d", m.Frame, c, side)
			}
			m.Shared++
			if len(e[side^1]) != len(adj[side]) {
				m.Mixed++
			}
		}
		right, r := ground[procedural.Cell{X: c.X + 1, Z: c.Z}]
		down, d := ground[procedural.Cell{X: c.X, Z: c.Z + 1}]
		corner, k := ground[procedural.Cell{X: c.X + 1, Z: c.Z + 1}]
		if r && d && k {
			v := e[1][len(e[1])-1]
			v.at = 0
			b := right[0][len(right[0])-1]
			b.at = 0
			if v != b || v != down[1][0] || v != corner[0][0] {
				t.Fatalf("frame %d four-way corner mismatch at %v", m.Frame, c)
			}
			m.Corners++
		}
	}
}

func holes(p []byte) int {
	n := 0
	for len(p) >= 4 {
		if p[0] > 120 && p[2] > 120 && p[1] < 80 {
			n++
		}
		p = p[4:]
	}
	return n
}

func writePNG(t *testing.T, path string, img *image.RGBA) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDiagonalSeams(t *testing.T) {
	out := os.Getenv("TROGON_SEAM_OUTPUT")
	if out == "" {
		t.Fatal("set TROGON_SEAM_OUTPUT to a new directory")
	}
	if err := os.Mkdir(filepath.Join(out, "frames"), 0755); err != nil {
		t.Fatal(err)
	}
	driver := render.NewPlugin(render.Config{})
	camera := &survey{eye: mgl32.Vec3{-32, 36, -32}}
	cfg := DefaultConfig()
	cfg.DetailDistance, cfg.Uploads, cfg.Workers = 16, 5, 4
	land := New(cfg)
	app := core.NewApp(wgpu.NewPlugin(wgpu.Config{}), driver, worldplugin.New(), camera, land)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	app.Clock().SetPaused(true)
	o := &observer{Renderer: app.MustResource[gfx.Renderer](), edges: map[gfx.MeshID][4][]edgePoint{}}
	app.SetResource[gfx.Renderer](o)
	caps := o.Caps()
	t.Logf("adapter %s backend %v driver %s", caps.Adapter, caps.Backend, caps.Driver)
	w, err := app.CreateWorld(core.WorldConfig{Name: "seams", Mode: core.WorldPlay, Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := world.StoreOf(w)
	g := &rig{t: t, app: app, p: land, w: w, store: store}
	c := small()
	c.ViewDistance = 64
	g.terrain(terrainID, c)
	packets := app.MustResource[*gfx.Packets]()
	step := func() {
		packets.Invalidate()
		g.frame()
		if driver.Failures() != 0 {
			t.Fatal(driver.Err())
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	read := func() {
		if err := o.ReadView(0, img.Pix); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 240 {
		step()
		read()
		pk, _ := packets.Front()
		if !land.draw.busy() && o.Settled(pk.Revision).Settled {
			break
		}
		if i == 239 {
			t.Fatal("initial terrain never settled", o.Settled(pk.Revision))
		}
	}
	// Negative control. Remove one of the four patches meeting below the
	// initial camera, including its water surface, from one copied packet.
	front, _ := packets.Front()
	broken := *front
	broken.Instances = nil
	for _, in := range front.Instances {
		if in.Transform[12] == -32 && in.Transform[14] == -32 {
			continue
		}
		broken.Instances = append(broken.Instances, in)
	}
	if err := o.Render(&broken); err != nil {
		t.Fatal(err)
	}
	read()
	writePNG(t, filepath.Join(out, "control.png"), img)
	if n := holes(img.Pix); n < 1000 {
		t.Fatal("missing-patch control was invisible", n)
	} else {
		t.Logf("missing-patch control exposed %d pixels", n)
	}
	stats := o.Stats()
	t.Logf("target %dx%d samples %d", stats.OutputWidth, stats.OutputHeight, stats.SceneSamples)
	f, err := os.Create(filepath.Join(out, "frames.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	write := json.NewEncoder(f)
	for i := range 257 {
		x := float32(32) - float32(math.Abs(float64(i-128)))/2
		camera.eye = mgl32.Vec3{x, 36, x}
		view := float32(64 + 32*((i/32)%2))
		g.edit().ViewDistance = view
		m := measurement{Frame: i, X: x, Z: x, View: view}
		last, uploads := o.Stats(), land.Uploads()
		start := time.Now()
		step()
		m.SubmitNS = time.Since(start).Nanoseconds()
		start = time.Now()
		read()
		m.ReadbackNS = time.Since(start).Nanoseconds()
		now := o.Stats()
		m.Draws, m.Instances = now.Draws-last.Draws, now.Instances-last.Instances
		m.HeapBytes, m.TaggedBytes = uint64(now.Device.HeapUsage), uint64(now.Device.Memory.Total())
		m.Uploads = land.Uploads() - uploads
		pk, _ := packets.Front()
		checkEdges(t, o, pk, &m)
		m.Holes = holes(img.Pix)
		if err := write.Encode(m); err != nil {
			t.Fatal(err)
		}
		writePNG(t, filepath.Join(out, "frames", fmt.Sprintf("%03d.png", i)), img)
		if m.Holes != 0 || m.Uploads > uint64(cfg.Uploads) || m.Corners == 0 || m.Draws == 0 || now.Frames != last.Frames+1 || o.Settled(pk.Revision).Incomplete {
			t.Fatalf("incomplete frame %+v", m)
		}
	}
}
