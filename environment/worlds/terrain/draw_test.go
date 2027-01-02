package terrain

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func (g *rig) packets() *gfx.Packets { return g.app.MustResource[*gfx.Packets]() }

// drawn is the ground of the published packet by patch; the water apart.
// It fails on an instance of something that is not uploaded.
func (g *rig) drawn(size int32) (ground, water map[procedural.Cell]gfx.Instance) {
	g.t.Helper()
	ground, water = map[procedural.Cell]gfx.Instance{}, map[procedural.Cell]gfx.Instance{}
	pk, _ := g.packets().Front()
	for _, in := range pk.Instances {
		_, mesh := g.r.meshes[in.Mesh]
		mat, ok := g.r.materials[in.Material]
		if !mesh || !ok {
			g.t.Fatalf("drawn mesh %d with material %d, which are not both uploaded", in.Mesh, in.Material)
		}
		c := procedural.Cell{X: int32(in.Transform[12]) / size, Z: int32(in.Transform[14]) / size}
		to := ground
		if mat.Textures.BaseColor == 0 {
			to = water
		}
		if _, twice := to[c]; twice {
			g.t.Fatalf("patch %v is drawn twice", c)
		}
		to[c] = in
	}
	return ground, water
}

func (g *rig) settle() int {
	g.t.Helper()
	for n := range 500 {
		g.frame()
		if !g.p.draw.busy() {
			return n + 1
		}
	}
	g.t.Fatal("still uploading after 500 frames")
	return 0
}

// A window that draws on demand learns from Uploads when to: it moves while
// ground is still coming, and then stays. Only the first frame, which
// starts making the uploads, uploads nothing.
func TestUploadsCount(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{render: true})
	g.terrain(terrainID, small())
	still := 0
	for last := g.p.Uploads(); ; last = g.p.Uploads() {
		g.frame()
		if g.p.Uploads() == last {
			if still++; still > 1 || !g.p.draw.busy() {
				break
			}
		}
	}
	if still != 2 {
		t.Errorf("%d frames uploaded nothing while ground was coming", still-1)
	}
	ground, _ := g.drawn(small().PatchSize)
	if n := uint64(len(ground)); n == 0 || g.p.Uploads() != n || g.p.draw.busy() {
		t.Errorf("%d uploads for %d patches, busy %v", g.p.Uploads(), n, g.p.draw.busy())
	}
	if g.frame(); g.p.Uploads() != uint64(len(ground)) {
		t.Error("uploads go on")
	}
}

type edgePoint struct{ at, height, nx, ny, nz float32 }

// edge lists the vertices that the triangles of a mesh have on one side of
// its patch.
func edge(m gfx.MeshData, side int, size float32) (out []edgePoint) {
	axis, along, at := 0, 2, float32(side&1)*size
	if side >= 2 {
		axis, along = 2, 0
	}
	for _, i := range m.Indices {
		v := m.Vertices[i*gfx.MeshFullVertexFloats:]
		if v[axis] == at {
			out = append(out, edgePoint{v[along], v[1], v[3], v[4], v[5]})
		}
	}
	slices.SortFunc(out, func(a, b edgePoint) int { return cmp.Compare(a.at, b.at) })
	return slices.Compact(out)
}

// fitted fails when two patches drawn side by side do not share all the
// vertices along their edge: that is a crack.
func (g *rig) fitted(ground map[procedural.Cell]gfx.Instance, size int32) {
	g.t.Helper()
	for c, in := range ground {
		for _, side := range []int{1, 3} {
			n, ok := ground[procedural.Cell{X: c.X + sides[side].X, Z: c.Z + sides[side].Z}]
			if !ok {
				continue
			}
			a, b := edge(g.r.meshes[in.Mesh], side, float32(size)), edge(g.r.meshes[n.Mesh], side^1, float32(size))
			if len(a) < 2 || !slices.Equal(a, b) {
				g.t.Fatalf("a crack between %v and its neighbour on side %d: %d and %d vertices", c, side, len(a), len(b))
			}
		}
	}
}

// A camera flies over the ground. In every frame of it at most the budget
// is uploaded, nothing drawn near the camera goes missing, and everything
// drawn fits.
func TestDrawWhileMoving(t *testing.T) {
	cfg := DefaultConfig()
	cfg.DetailDistance, cfg.Uploads = 24, 3
	g := newRig(t, cfg, parts{render: true})
	c := small()
	c.Roads = true
	g.terrain(terrainID, c)
	g.scene.eye = mgl32.Vec3{8, 20, 8}

	// First the nearest, then outwards, over many frames.
	far := 0.0
	for g.frame(); g.p.draw.busy(); g.frame() {
		ground, _ := g.drawn(16)
		now := 0.0
		for c := range ground {
			now = max(now, math.Hypot(float64(c.X), float64(c.Z)))
		}
		if now < far || len(ground) != g.r.made-len(waterMeshes(g.r)) {
			t.Fatalf("%d patches drawn of %d, out to %v after %v", len(ground), g.r.made, now, far)
		}
		far = now
		g.fitted(ground, 16)
	}
	all, _ := g.drawn(16)
	if len(all) != 109 {
		t.Errorf("%d patches within 80 m", len(all))
	}

	rings := map[int]bool{}
	x, z := float32(8), float32(8)
	for frame := range 260 {
		x, z = x+1.1, z+0.35*float32(frame%7-2)
		if frame == 200 {
			x += 400 // a jump
		}
		g.scene.eye = mgl32.Vec3{x, 20, z}
		made := g.r.made
		g.app.MustResource[*gfx.Packets]().Invalidate()
		g.frame()
		if n := g.r.made - made; n > cfg.Uploads+1 { // and the water once
			t.Fatalf("frame %d uploaded %d meshes", frame, n)
		}
		ground, water := g.drawn(16)
		for c := range water {
			if _, ok := ground[c]; !ok {
				t.Fatalf("water without a bed at %v", c)
			}
		}
		g.fitted(ground, 16)
		if frame < 200 {
			at := procedural.Cell{X: int32(math.Floor(float64(x) / 16)), Z: int32(math.Floor(float64(z) / 16))}
			for _, c := range square(at.X, at.Z, 2) {
				if _, ok := ground[c]; !ok {
					t.Fatalf("frame %d: a hole at %v, the camera is over %v", frame, c, at)
				}
			}
		}
		for _, in := range ground {
			rings[len(g.r.meshes[in.Mesh].Indices)] = true
		}
	}
	if len(rings) < 4 {
		t.Errorf("only %d shapes of mesh were drawn", len(rings))
	}
	// Once it stops, the ground catches up with the jump.
	g.settle()
	ground, _ := g.drawn(16)
	g.fitted(ground, 16)
	if len(ground) != 109 || len(g.r.textures) != len(ground) || len(g.r.meshes) != len(ground)+len(waterMeshes(g.r)) || len(g.p.draw.tiles) != len(ground) {
		t.Errorf("%d patches drawn; %d meshes, %d textures uploaded", len(ground), len(g.r.meshes), len(g.r.textures))
	}
}

// Frames that do not wait for the uploads to be made draw no less well:
// what is drawn fits and is uploaded, even while the camera moves on and
// the terrain changes under a job, and the ground catches up.
func TestDrawWithoutWaiting(t *testing.T) {
	cfg := DefaultConfig()
	cfg.DetailDistance, cfg.Uploads = 24, 3
	g := newRig(t, cfg, parts{render: true})
	c := small()
	c.Roads = true
	g.terrain(terrainID, c)
	x := float32(8)
	for frame := range 300 {
		x += 2.5
		g.scene.eye = mgl32.Vec3{x, 20, 8}
		g.packets().Invalidate()
		if frame == 150 {
			g.edit().Seed++ // drops the job and what it makes
		}
		g.frameOnly()
		ground, water := g.drawn(16)
		for c := range water {
			if _, ok := ground[c]; !ok {
				t.Fatalf("water without a bed at %v", c)
			}
		}
		g.fitted(ground, 16)
	}
	g.settle()
	ground, _ := g.drawn(16)
	g.fitted(ground, 16)
	if len(ground) != 109 || len(g.r.textures) != len(ground) || len(g.p.draw.tiles) != len(ground) {
		t.Errorf("%d patches drawn; %d textures uploaded", len(ground), len(g.r.textures))
	}
	// Shutting down while a job runs leaves nothing behind (see newRig).
	g.scene.eye[0] += 400
	g.packets().Invalidate()
	g.frameOnly()
}

func waterMeshes(r *fakeRenderer) (out []gfx.MeshID) {
	for id, m := range r.meshes {
		if m.Label == "terrain water" {
			out = append(out, id)
		}
	}
	return out
}

// While a new detail level uploads, the meshes of before stay drawn, all of
// them, and then all change in one frame.
func TestDrawSwapsAtOnce(t *testing.T) {
	cfg := DefaultConfig()
	cfg.DetailDistance, cfg.Uploads = 16, 2
	g := newRig(t, cfg, parts{render: true})
	g.terrain(terrainID, small())
	g.scene.eye = mgl32.Vec3{8, 5, 8}
	g.settle()
	g.frame()
	before, _ := g.drawn(16)
	g.scene.eye[0] += 16
	g.packets().Invalidate()
	frames := 0
	for g.frame(); g.p.draw.busy(); g.frame() {
		now, _ := g.drawn(16)
		for c, in := range before {
			if now[c] != in {
				t.Fatalf("patch %v changed before the rest was there", c)
			}
		}
		frames++
	}
	after, _ := g.drawn(16)
	changed := 0
	for c, in := range after {
		if was, ok := before[c]; ok && was != in {
			changed++
			if was.Material != in.Material {
				t.Errorf("patch %v was painted again", c)
			}
		}
	}
	if frames < 3 || changed < 5 {
		t.Errorf("%d patches changed over %d frames", changed, frames)
	}
}

// Detail falls with distance as Config says, on ground that matches what
// the simulation stands on.
func TestDrawnLevels(t *testing.T) {
	cfg := DefaultConfig()
	cfg.DetailDistance, cfg.Uploads = 32, 1000
	g := newRig(t, cfg, parts{render: true})
	g.terrain(terrainID, small())
	g.scene.eye = mgl32.Vec3{-40, 5, 8} // patch -3, 0
	// One frame to make the uploads, one to upload them.
	if n := g.settle(); n != 2 {
		t.Errorf("took %d frames without a budget", n)
	}
	ground, _ := g.drawn(16)
	for x, quads := range map[int32]int{-3: 256, -2: 256, -1: 256, 0: 64, 1: 64} {
		// A stitched edge takes some triangles away.
		n := len(g.r.meshes[ground[procedural.Cell{X: x}].Mesh].Indices) / 6
		if n > quads || n <= quads*3/4 {
			t.Errorf("patch %d,0 has %d quads, want about %d", x, n, quads)
		}
	}
	m := g.r.meshes[ground[procedural.Cell{X: -3}].Mesh]
	for i := 0; i < len(m.Vertices); i += gfx.MeshFullVertexFloats {
		v := m.Vertices[i:]
		if h, ok := g.mapOf().Height(v[0]-48, v[2]); !ok || h != v[1] {
			t.Fatalf("vertex %v is %v high, the ground %v", v[:3], v[1], h)
		}
		n, tan := mgl32.Vec3{v[3], v[4], v[5]}, mgl32.Vec3{v[8], v[9], v[10]}
		if math.Abs(float64(n.Dot(tan))) > 1e-5 || math.Abs(float64(tan.Len()-1)) > 1e-5 || v[11] != 1 {
			t.Fatalf("tangent %v of normal %v", tan, n)
		}
	}
	for c, in := range ground {
		if in.Entity != terrainID || in.Transform != mgl32.Translate3D(float32(c.X)*16, 0, float32(c.Z)*16) || in.Color != (mgl32.Vec4{1, 1, 1, 1}) {
			t.Fatalf("instance %+v", in)
		}
	}
}

func TestWater(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Uploads = 1000
	g := newRig(t, cfg, parts{render: true})
	g.terrain(terrainID, small())
	g.settle()
	ground, water := g.drawn(16)
	if len(water) == 0 || len(water) == len(ground) {
		t.Fatalf("water on %d of %d patches", len(water), len(ground))
	}
	for c := range ground {
		wet := false
		for z := range int32(17) {
			for x := range int32(17) {
				h, _ := g.mapOf().Height(float32(c.X*16+x), float32(c.Z*16+z))
				wet = wet || h <= 0
			}
		}
		if _, ok := water[c]; ok != wet {
			t.Errorf("patch %v: water %v, ground at or below 0 %v", c, ok, wet)
		}
	}
	for _, in := range water {
		m, mat := g.r.meshes[in.Mesh], g.r.materials[in.Material]
		if in.Transform[13] != 0 || m.Vertices[1] != 0 || !mat.NoCastShadows || mat.Params.BaseColor != cfg.WaterColor.Vec4(1) || mat.Params.Roughness != cfg.WaterRoughness {
			t.Fatalf("water %+v of %+v", in, mat)
		}
		for i := 0; i < len(m.Indices); i += 3 {
			p := func(k int) mgl32.Vec3 { v := m.Vertices[m.Indices[i+k]*12:]; return mgl32.Vec3{v[0], v[1], v[2]} }
			if n := p(1).Sub(p(0)).Cross(p(2).Sub(p(0))); n[1] <= 0 {
				t.Errorf("a triangle of the water faces %v", n)
			}
		}
	}
	if len(waterMeshes(g.r)) != 1 {
		t.Error("the water is not shared")
	}
}

// Where two patches meet, their textures give the same colour along the
// edge at every level: each border texel shows what its twin does.
func TestTexturesMeet(t *testing.T) {
	w, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	win, err := w.Window(42, 16)
	if err != nil {
		t.Fatal(err)
	}
	cells := square(0, 0, 1)
	if _, err := win.Move(t.Context(), cells, 0); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	tex := map[procedural.Cell]*gfx.TextureData{}
	for _, c := range cells {
		p, _ := win.Patch(c)
		tex[c] = cfg.groundTexture(p, c, 16, 42)
	}
	// sample filters a level as the renderer does.
	sample := func(d *gfx.TextureData, level int, u, v float32) (out [3]float64) {
		n := int(d.Width) >> level
		x, y := float64(u)*float64(n)-0.5, float64(v)*float64(n)-0.5
		x0, y0 := math.Floor(x), math.Floor(y)
		for k := range out {
			for j := range 2 {
				for i := range 2 {
					at := func(a float64) int { return min(max(int(a), 0), n-1) }
					weight := math.Abs(1-float64(i)-(x-x0)) * math.Abs(1-float64(j)-(y-y0))
					out[k] += weight * float64(d.Mips[level][4*(at(y0+float64(j))*n+at(x0+float64(i)))+k])
				}
			}
		}
		return out
	}
	for c, d := range tex {
		seen := map[[3]byte]bool{}
		for i := 0; i < len(d.Mips[0]); i += 4 {
			seen[[3]byte(d.Mips[0][i:])] = true
		}
		if len(seen) < 50 {
			t.Errorf("patch %v has only %d colours", c, len(seen))
		}
		right, up := tex[procedural.Cell{X: c.X + 1, Z: c.Z}], tex[procedural.Cell{X: c.X, Z: c.Z + 1}]
		for level := range d.Mips {
			for i := range 65 {
				at := texcoord(float32(i)/4, 16)
				for _, e := range []struct {
					n            *gfx.TextureData
					u, v, nu, nv float32
				}{{right, texcoord(16, 16), at, texcoord(0, 16), at}, {up, at, texcoord(16, 16), at, texcoord(0, 16)}} {
					if e.n == nil {
						continue
					}
					a, b := sample(d, level, e.u, e.v), sample(e.n, level, e.nu, e.nv)
					for k := range a {
						if math.Abs(a[k]-b[k]) > 0.02 {
							t.Fatalf("patch %v level %d at %d: %v beside %v", c, level, i, a, b)
						}
					}
				}
			}
		}
	}
}

// A frame in which nothing moved draws the last packet again; a moved
// camera alone allocates nothing.
func TestIdleFrames(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{render: true})
	g.terrain(terrainID, small())
	g.settle()
	g.frame()
	pk := g.packets()
	published := pk.Published()
	for range 5 {
		g.frame()
	}
	if n := pk.Published() - published; n != 0 {
		t.Errorf("%d of 5 idle frames extracted", n)
	}
	if n := testing.AllocsPerRun(50, g.frame); n != 0 {
		t.Errorf("an idle frame allocates %v times", n)
	}
	if n := testing.AllocsPerRun(50, func() {
		g.scene.eye[0] += 0.01
		pk.Invalidate()
		g.frame()
	}); n != 0 {
		t.Errorf("a frame with a moved camera allocates %v times", n)
	}
	for name, change := range map[string]func(){
		"a component":     func() { g.edit().Seed++ },
		"a checkpoint":    func() { g.focus(focusID, 0, 0) },
		"a new renderer":  func() { g.r = newRenderer(); g.app.SetResource[gfx.Renderer](g.r) },
		"the world drawn": func() { g.p.SetWorld("play") },
	} {
		g.settle()
		g.frame()
		published = pk.Published()
		change()
		g.frame()
		if pk.Published() == published {
			t.Errorf("%s changed and the frame did not extract", name)
		}
	}
}

// With a new renderer everything is uploaded to it, and the old one, which
// is closed, is left alone. Without one nothing is drawn.
func TestRendererRebuilt(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{render: true})
	g.terrain(terrainID, small())
	g.settle()
	g.frame()
	want, _ := g.drawn(16)
	old, had := g.r, g.r.live()
	g.app.RemoveResource[gfx.Renderer]()
	g.frame()
	if pk, _ := g.packets().Front(); len(pk.Instances) != 0 {
		t.Error("drawn without a renderer")
	}
	g.r = newRenderer()
	g.app.SetResource[gfx.Renderer](g.r)
	g.settle()
	g.frame()
	if got, _ := g.drawn(16); len(got) != len(want) {
		t.Errorf("%d patches on the new renderer, want %d", len(got), len(want))
	}
	if old.live() != had || len(old.errs) != 0 {
		t.Errorf("the closed renderer was used: %v", old.errs)
	}
}

// The uploads go with the world, the terrain, the view distance and the
// choice of another world.
func TestDrawCleansUp(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{render: true})
	g.terrain(terrainID, small())
	g.settle()
	if g.r.live() == 0 {
		t.Fatal("nothing uploaded")
	}
	for name, change := range map[string]func(){
		"view distance": func() { g.edit().ViewDistance = 0 },
		"refused":       func() { g.edit().Layer = 0 },
		"other world":   func() { g.p.SetWorld("nowhere") },
	} {
		change()
		g.settle()
		g.frame()
		// The shared water may stay while there is a terrain.
		if n := len(g.r.textures); n != 0 || len(g.r.meshes) > 1 {
			t.Errorf("%s: %d textures and %d meshes left", name, n, len(g.r.meshes))
		}
		if ground, _ := g.drawn(16); len(ground) != 0 {
			t.Errorf("%s: %d patches still drawn", name, len(ground))
		}
		*g.edit() = small()
		g.p.SetWorld("")
		g.settle()
	}
	if ground, _ := g.drawn(16); len(ground) == 0 {
		t.Fatal("not drawn again")
	}
	if err := g.app.DestroyWorld(g.w); err != nil {
		t.Fatal(err)
	}
	if g.r.live() != 0 {
		t.Errorf("%d uploads of a destroyed world", g.r.live())
	}
	g.frame()

	// An edit world is drawn, though it has no ground to stand on.
	g.use("edit", core.WorldEdit)
	g.terrain(terrainID, small())
	g.settle()
	if ground, _ := g.drawn(16); len(ground) == 0 {
		t.Error("an edit world is not drawn")
	}
}

// Of two worlds only one is drawn, and stays the one.
func TestDrawsOneWorld(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{render: true})
	g.terrain(terrainID, small())
	second := uuid.UUID{0x40, 2}
	g.use("second", core.WorldPlay)
	g.terrain(second, small())
	is := func(want uuid.UUID) {
		t.Helper()
		g.settle()
		g.frame()
		pk, _ := g.packets().Front()
		for _, in := range pk.Instances {
			if in.Entity != want {
				t.Fatalf("drew entity %v, want %v", in.Entity, want)
			}
		}
		if ground, _ := g.drawn(16); len(ground) != 109 || len(g.r.textures) != 109 {
			t.Errorf("%d patches drawn, %d painted", len(ground), len(g.r.textures))
		}
	}
	is(terrainID)
	g.p.SetWorld("second")
	is(second)
	g.p.SetWorld("play")
	is(terrainID)
}

// A refused upload is reported once, what is drawn stays, and the next aim
// tries again.
func TestUploadFails(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{render: true})
	g.terrain(terrainID, small())
	g.scene.eye = mgl32.Vec3{8, 0, 8}
	g.settle()
	g.frame()
	before, _ := g.drawn(16)
	g.r.fail = errors.New("out of memory")
	for range 4 {
		g.scene.eye[0] += 16
		g.packets().Invalidate()
		g.frame()
		g.frame()
	}
	now, _ := g.drawn(16)
	if !maps.Equal(now, before) {
		t.Errorf("%d patches drawn after a failure, want the %d of before", len(now), len(before))
	}
	if n := strings.Count(g.log.String(), "out of memory"); n != 1 {
		t.Errorf("logged %d times:\n%s", n, g.log)
	}
	published := g.packets().Published()
	g.frame()
	if g.packets().Published() != published {
		t.Error("a failed upload keeps the frames busy")
	}
	g.r.fail = nil
	g.scene.eye[0] += 16
	g.packets().Invalidate()
	g.settle()
	g.frame()
	now, _ = g.drawn(16)
	g.fitted(now, 16)
	if _, ok := now[procedural.Cell{X: 10}]; !ok || len(now) != 109 {
		t.Errorf("%d patches drawn once there is room", len(now))
	}
}

// Without a camera the ground is drawn around a focus.
func TestDrawAroundFocus(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{render: true})
	g.scene.blind = true
	g.terrain(terrainID, small())
	g.tick()
	if n := g.r.live(); n != 0 {
		t.Errorf("%d uploads with nowhere to look", n)
	}
	g.focus(focusID, 200, -90)
	g.tick()
	g.settle()
	g.frame()
	ground, _ := g.drawn(16)
	if _, ok := ground[procedural.Cell{X: 12, Z: -6}]; !ok || len(ground) != 109 {
		t.Errorf("%d patches drawn", len(ground))
	}
}

// What is drawn never reaches the simulation.
func TestDrawingLeavesTheStateAlone(t *testing.T) {
	run := func(render bool) (out []uint64) {
		g := newRig(t, DefaultConfig(), parts{physics: true, render: render})
		g.terrain(terrainID, small())
		g.focus(focusID, 0, 0)
		for i := range 20 {
			g.walk(focusID, float32(i*5), 0)
			g.scene.eye = mgl32.Vec3{float32(i * -9), 0, 0}
			g.tick()
			out = append(out, g.w.StateHash())
		}
		return out
	}
	if !slices.Equal(run(true), run(false)) {
		t.Error("the state differs with a renderer")
	}
}

func TestConfigErrors(t *testing.T) {
	nan := float32(math.NaN())
	for want, change := range map[string]func(*Config){
		"variation":         func(c *Config) { c.Variation = 1.5 },
		"water roughness":   func(c *Config) { c.WaterRoughness = nan },
		"grass colour":      func(c *Config) { c.Colors[worlds.Grass][1] = -1 },
		"water surface col": func(c *Config) { c.WaterColor[0] = nan },
		"detail distance":   func(c *Config) { c.DetailDistance = 0 },
		"uploads":           func(c *Config) { c.Uploads = 0 },
		`prop "bush"`:       func(c *Config) { c.Props = map[string]Prop{"bush": {}} },
	} {
		cfg := DefaultConfig()
		change(&cfg)
		if err := NewPlugin(cfg).Build(nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want one about %q", err, want)
		}
	}
}

// Walking one patch further: the grounds that come in, generated and set.
func BenchmarkGroundTick(b *testing.B) {
	for _, moving := range []bool{false, true} {
		b.Run(fmt.Sprintf("newPatch=%v", moving), func(b *testing.B) {
			g := newRig(b, DefaultConfig(), parts{physics: true})
			t := DefaultTerrain()
			g.terrain(terrainID, t)
			g.focus(focusID, 0, 0)
			g.tick()
			b.ReportAllocs()
			x := float32(0)
			for b.Loop() {
				if moving {
					x += 32
				}
				g.walk(focusID, x, 0)
				g.tick()
			}
		})
	}
}

// BenchmarkDrawStep is all the frames it takes to follow the camera one
// patch, with the default distances and budget. µs/frame and max-frame-µs
// time the frames without making the uploads, which no frame waits for.
func BenchmarkDrawStep(b *testing.B) {
	g := newRig(b, DefaultConfig(), parts{render: true})
	g.terrain(terrainID, DefaultTerrain())
	g.settle()
	b.ReportAllocs()
	made, frames, worst, all := g.r.made, 0, time.Duration(0), time.Duration(0)
	for b.Loop() {
		g.scene.eye[0] += 32
		g.packets().Invalidate()
		for busy := true; busy; {
			start := time.Now()
			g.frameOnly()
			took := time.Since(start)
			worst, all = max(worst, took), all+took
			g.p.draw.wait() // as a frame lasts
			frames++
			busy = g.p.draw.busy()
		}
	}
	b.ReportMetric(float64(g.r.made-made)/float64(b.N), "uploads/op")
	b.ReportMetric(float64(frames)/float64(b.N), "frames/op")
	b.ReportMetric(float64(all.Microseconds())/float64(frames), "µs/frame")
	b.ReportMetric(float64(worst.Microseconds()), "max-frame-µs")
}

func BenchmarkDrawIdle(b *testing.B) {
	g := newRig(b, DefaultConfig(), parts{render: true})
	g.terrain(terrainID, DefaultTerrain())
	g.settle()
	b.ReportAllocs()
	for b.Loop() {
		g.packets().Invalidate()
		g.frame()
	}
}
