package render

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// boxMesh is a cube of side 1 whose faces share no vertex and have texture
// coordinates that do not meet at the edges.
func boxMesh() *gfx.MeshData {
	m := &gfx.MeshData{Label: "box", Format: gfx.MeshPosNormalUVTangent}
	for i, f := range [][3]mgl32.Vec3{{{0, 0, 1}, {1, 0, 0}, {0, 1, 0}}, {{0, 0, -1}, {-1, 0, 0}, {0, 1, 0}}, {{1, 0, 0}, {0, 0, -1}, {0, 1, 0}},
		{{-1, 0, 0}, {0, 0, 1}, {0, 1, 0}}, {{0, 1, 0}, {1, 0, 0}, {0, 0, -1}}, {{0, -1, 0}, {1, 0, 0}, {0, 0, 1}}} {
		first := uint32(4 * i)
		for _, c := range [4][2]float32{{-.5, -.5}, {.5, -.5}, {.5, .5}, {-.5, .5}} {
			p := f[0].Mul(.5).Add(f[1].Mul(c[0])).Add(f[2].Mul(c[1]))
			m.Vertices = append(m.Vertices, p[0], p[1], p[2], f[0][0], f[0][1], f[0][2], c[0]+.31*float32(i), .5-c[1], f[1][0], f[1][1], f[1][2], 1)
		}
		m.Indices = append(m.Indices, first, first+1, first+2, first, first+2, first+3)
	}
	return m
}

func displacedBox(texels float32) *displacedMesh {
	d := boxMesh()
	return newDisplacedMesh(wordsOf(floatBytes(d.Vertices)), 12, 6, d.Indices, texels, 0)
}

func TestDisplacedMeshIsClosed(t *testing.T) {
	for _, texels := range []float32{64, 300, 1024, 1 << 20} {
		m := displacedBox(texels)
		shared := make([]int, len(m.edges))
		var area float32
		for _, f := range m.faces {
			for _, e := range f.edge {
				shared[e]++
			}
			a, b, c := m.vec(f.corner[0], 0), m.vec(f.corner[1], 0), m.vec(f.corner[2], 0)
			area += b.Sub(a).Cross(c.Sub(a)).Dot(m.vec(f.corner[0], 3)) / 2
		}
		longest := float32(0)
		for i, e := range m.edges {
			if shared[i] != 2 {
				t.Fatalf("%v texels: an edge of a closed box has %d faces", texels, shared[i])
			}
			longest = max(longest, e.span*texels)
		}
		if math.Abs(float64(area-6)) > 1e-3 {
			t.Errorf("%v texels: the cut faces cover %v, want 6", texels, area)
		}
		if n := len(m.faces); n > 4*displacedFaces || texels <= 1024 && longest > displacedTexels {
			t.Errorf("%v texels: %d faces, the longest edge has %v texels", texels, n, longest)
		}
	}
}

func TestDisplacedLevels(t *testing.T) {
	m := displacedBox(1024)
	view := func(dist float32) []displacedView {
		v := gfx.View{View: mgl32.LookAtV(mgl32.Vec3{0, 0, dist}, mgl32.Vec3{}, mgl32.Vec3{0, 1, 0}), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}
		id := mgl32.Ident4()
		return []displacedView{newDisplacedView(&v, 1080, &id)}
	}
	levels := make([]uint8, len(m.edges))
	last := uint64(math.MaxUint64)
	for _, dist := range []float32{1.5, 4, 12, 40} {
		visible, _ := m.levels(view(dist), mgl32.Vec3{1, 1, 1}, .1, 1024, 6, false, nil, levels, nil)
		_, n := m.size(levels)
		if !visible || n >= last {
			t.Errorf("from %v m: visible %v, %d triangles after %d", dist, visible, n, last)
		}
		last = n
	}
	if visible, _ := m.levels(view(4000), mgl32.Vec3{1, 1, 1}, .1, 1024, 6, false, nil, levels, nil); visible {
		t.Error("a relief of a fraction of a pixel is still drawn")
	}
	// Small steps of the camera leave the cut alone.
	m.levels(view(4), mgl32.Vec3{1, 1, 1}, .1, 1024, 6, false, nil, levels, nil)
	next := make([]uint8, len(levels))
	if _, changed := m.levels(view(4.02), mgl32.Vec3{1, 1, 1}, .1, 1024, 6, true, levels, next, nil); changed {
		t.Error("two centimetres change the cut")
	}
	if _, changed := m.levels(view(9), mgl32.Vec3{1, 1, 1}, .1, 1024, 6, true, levels, next, nil); !changed {
		t.Error("five metres leave the cut as it was")
	}
	// A mesh made small and drawn large is cut like a large one.
	var small [2]uint64
	for i, axes := range []mgl32.Vec3{{1, 1, 1}, {2, 2, 2}} {
		m.levels(view(8*axes[0]/2), axes, .1, 1024, 6, false, nil, next, nil)
		_, small[i] = m.size(next)
	}
	if small[0] != small[1] {
		t.Errorf("the same picture at two scales takes %v triangles", small)
	}
	// A second camera close by adds triangles, it takes none away.
	both := append(view(12), view(1.5)...)
	m.levels(both, mgl32.Vec3{1, 1, 1}, .1, 1024, 6, false, nil, next, nil)
	m.levels(view(1.5), mgl32.Vec3{1, 1, 1}, .1, 1024, 6, false, nil, levels, nil)
	for i := range next {
		if next[i] < levels[i] {
			t.Fatal("two cameras get a coarser edge than one")
		}
	}
}

// heightMap makes the metallic/roughness texture of a relief.
func heightMap(t *testing.T, r *Renderer, n int, h func(x, y int) byte) gfx.TextureID {
	t.Helper()
	pix := make([]byte, 4*n*n)
	for y := range n {
		for x := range n {
			copy(pix[4*(y*n+x):], []byte{h(x, y), 255, 0, 255})
		}
	}
	id, err := r.UploadTexture(&gfx.TextureData{Label: "height", Width: uint32(n), Height: uint32(n), Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{pix}})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func reliefMaterial(t *testing.T, r *Renderer, height gfx.TextureID, g gfx.SurfaceGraph) gfx.MaterialID {
	t.Helper()
	id, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "relief", Surface: &g, Textures: gfx.MaterialTextures{MetallicRoughness: height},
		Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{.5, .5, .5, 1}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func needsCompute(t *testing.T, r *Renderer) {
	t.Helper()
	if !r.dev.Caps().Backend.DesktopCompute() {
		t.Skip("displacement needs a desktop GPU")
	}
}

// No gap opens at the hard edges, the texture seams or between two levels:
// every edge of the finished geometry has a triangle on both sides, with the
// same bits at both ends.
func TestDisplacementHasNoCracks(t *testing.T) {
	for _, g := range []gfx.SurfaceGraph{{}, {Stochastic: true}, {Triplanar: true}, {Triplanar: true, Stochastic: true}} {
		testClosedDisplacement(t, g)
	}
}

func testClosedDisplacement(t *testing.T, g gfx.SurfaceGraph) {
	t.Helper()
	s := pictured(t)
	needsCompute(t, s.r)
	box, err := s.r.CreateMesh(boxMesh())
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(1, 2))
	height := heightMap(t, s.r, 128, func(x, y int) byte { return byte(rng.Uint32()) })
	in := s.add(0, 0, 0, 1, 1)
	g.Displacement, g.Midlevel, g.UVScale = .2, .5, 1.7
	in.Mesh, in.Material = box, reliefMaterial(t, s.r, height, g)
	in.Transform = mgl32.HomogRotate3D(.7, mgl32.Vec3{1, 2, 3}.Normalize())
	s.p.Views[0].Height, s.p.Views[0].Width = 200, 200
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{.3, .75, .3}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	relieved(t, s)
	st := s.r.Stats().Displacement
	if st.Instances != 1 || st.Triangles < 5000 {
		t.Fatalf("stats %+v", st)
	}
	var d *displacedDraw
	for _, d = range s.r.displaced.live {
	}
	seen := map[uint8]bool{}
	for _, l := range d.levels {
		seen[l] = true
	}
	if len(seen) < 3 {
		t.Fatalf("the view gives only the levels %v; the test needs steps between them", seen)
	}
	m, _ := s.r.meshes.Get(meshHandle(d.mesh))
	points, triangles := d.base.mesh.size(d.levels)
	vertices, indices := make([]byte, points*48), make([]byte, triangles*12)
	dev := s.r.dev.(gfx.BufferReader)
	if err := dev.ReadBuffer(m.vbuf, 0, vertices); err != nil {
		t.Fatal(err)
	}
	if err := dev.ReadBuffer(m.ibuf, 0, indices); err != nil {
		t.Fatal(err)
	}
	v, idx := wordsOf(vertices), wordsOf(indices)
	at := func(i uint32) [3]uint32 { return [3]uint32(v[12*i:]) }
	open := map[[2][3]uint32]int{}
	drawn := 0
	for i := 0; i < len(idx); i += 3 {
		a, b, c := at(idx[i]), at(idx[i+1]), at(idx[i+2])
		if a == b || b == c || a == c {
			continue
		}
		drawn++
		for _, e := range [][2][3]uint32{{a, b}, {b, c}, {c, a}} {
			open[e]++
			open[[2][3]uint32{e[1], e[0]}]--
		}
	}
	gaps := 0
	for _, n := range open {
		if n != 0 {
			gaps++
		}
	}
	if gaps != 0 || drawn < 5000 {
		t.Errorf("%d of the edges of %d triangles are open", gaps, drawn)
	}
	// The relief stays within the bounds that culling uses.
	for i := range uint32(points) {
		p := mgl32.Vec3{math.Float32frombits(v[12*i]), math.Float32frombits(v[12*i+1]), math.Float32frombits(v[12*i+2])}
		for k := range 3 {
			if !(math.Abs(float64(p[k]-m.center[k])) <= float64(m.half[k])+1e-5) {
				t.Fatalf("vertex %v lies outside the bounds %v ± %v", p, m.center, m.half)
			}
		}
	}
}

// relieved draws until the displaced meshes are prepared.
func relieved(t *testing.T, s *lightStage) func(x, y int) [3]byte {
	t.Helper()
	if err := s.r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); ; time.Sleep(time.Millisecond) {
		softwareView(t, s.r, s.p)
		if s.r.Stats().Displacement.Waiting == 0 {
			return softwareView(t, s.r, s.p)
		}
		if time.Since(start) > time.Minute {
			t.Fatal("the displaced meshes are not prepared")
		}
	}
}

// The relief moves the outline, casts its shadow and is lit by its slope.
func TestDisplacementMovesTheOutline(t *testing.T) {
	s := pictured(t)
	needsCompute(t, s.r)
	// A block stands on the right half of the plate.
	height := heightMap(t, s.r, 64, func(x, y int) byte {
		if x >= 32 {
			return 255
		}
		return 0
	})
	in := s.add(0, 0, 0, 1, 1)
	in.Transform = mgl32.Scale3D(4, 4, 4)
	in.Material = reliefMaterial(t, s.r, height, gfx.SurfaceGraph{Displacement: .25})
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-1, -1, 0}, Color: mgl32.Vec3{2, 2, 2}, Shadows: true}
	s.p.Environment.Sky = weather.Sky{Zenith: mgl32.Vec3{0, 0, .4}, Horizon: mgl32.Vec3{0, 0, .4}, Ground: mgl32.Vec3{0, 0, .4}}
	v := &s.p.Views[0]
	v.View = mgl32.LookAtV(mgl32.Vec3{-6, .1, 0}, mgl32.Vec3{0, .1, 0}, mgl32.Vec3{0, 1, 0})
	v.Proj = gfx.PerspectiveReverseZ(.7, 1, .1)
	at := relieved(t, s)
	// The block is a metre high and six metres away: up to row 19.
	if above, side := at(32, 14), at(32, 25); above[2] < 150 || side[2] > above[2]-40 {
		t.Errorf("the sky is %v and the block's side %v", above, side)
	}
	if st := s.r.Stats().Displacement; st.Instances != 1 || st.Updates != 0 || st.Waiting != 0 {
		t.Errorf("a still picture: %+v", st)
	}
	// From above: the block's shadow lies on the left half beside it.
	v.View = mgl32.LookAtV(mgl32.Vec3{0, 8, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	at = relieved(t, s)
	if far, near := at(18, 32), at(27, 32); int(far[0]) < int(near[0])+40 {
		t.Errorf("the plate is %v far from the block and %v in its shadow", far, near)
	}
	// A level height map takes the block away, and its shadow.
	flat := heightMap(t, s.r, 64, func(x, y int) byte { return 0 })
	s.p.Instances[0].Material = reliefMaterial(t, s.r, flat, gfx.SurfaceGraph{Displacement: .25})
	at = relieved(t, s)
	if far, near := at(18, 32), at(27, 32); int(far[0]) > int(near[0])+4 {
		t.Errorf("without the block the plate is %v and %v", far, near)
	}
}

// A slope without a normal map is lit as a slope.
func TestDisplacementNormals(t *testing.T) {
	s := pictured(t)
	needsCompute(t, s.r)
	ramp := heightMap(t, s.r, 64, func(x, y int) byte { return byte(x * 4) })
	in := s.add(0, 0, 0, 1, 1)
	in.Transform = mgl32.Scale3D(4, 4, 4)
	in.Material = reliefMaterial(t, s.r, ramp, gfx.SurfaceGraph{Displacement: 1})
	s.p.Environment.Intensity = 0
	light := func(x float32) byte {
		s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{x, -1, 0}, Color: mgl32.Vec3{1, 1, 1}}
		return relieved(t, s)(32, 32)[0]
	}
	// The ramp climbs 45 degrees to the right, so it faces up and left.
	if left, right := light(1), light(-1); left < right+60 {
		t.Errorf("the ramp gets %d from its own side and %d from behind", left, right)
	}
}

// floorGrid is a level floor of n by n cells around the origin.
func floorGrid(n int, size, tile float32) *gfx.MeshData {
	m := &gfx.MeshData{Label: "floor", Format: gfx.MeshPosNormalUVTangent}
	for z := range n + 1 {
		for x := range n + 1 {
			u, v := float32(x)/float32(n), float32(z)/float32(n)
			m.Vertices = append(m.Vertices, (u-.5)*size, 0, (v-.5)*size, 0, 1, 0, u*tile, v*tile, 1, 0, 0, 1)
			if x < n && z < n {
				a := uint32(z*(n+1) + x)
				b := a + uint32(n+1)
				m.Indices = append(m.Indices, a, b, b+1, a, b+1, a+1)
			}
		}
	}
	return m
}

// Edges of one length all want the same level, so the cut shrinks and grows
// in large steps. It must still fit at once, and settle.
func TestDisplacementBudgetHolds(t *testing.T) {
	d := floorGrid(40, 40, 40)
	m := newDisplacedMesh(wordsOf(floatBytes(d.Vertices)), 12, 6, d.Indices, 1024, 0)
	for half := float32(3); half < 14; half *= 1.05 {
		r := &Renderer{}
		r.limits.MaxComputeWorkgroupsPerDimension = 65535
		r.limits.MaxStorageBufferBindingSize = 1 << 30
		r.limits.MaxBufferSize = 1 << 30
		s := &r.displaced
		v := gfx.View{View: mgl32.LookAtV(mgl32.Vec3{0, 20, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1}), Proj: mgl32.Ident4()}
		v.Proj[0], v.Proj[5], v.Proj[10], v.Proj[14] = 1/(half*1.78), 1/half, .01, 1
		s.views, s.heights, s.epoch = []gfx.View{v}, []uint32{2160}, 1
		draw := &displacedDraw{base: &displacedBase{mesh: m}, texels: 1024, relief: displacedSurface{amplitude: .1, scale: 1}, model: mgl32.Ident4()}
		s.draws = []*displacedDraw{draw}
		for frame := range 60 {
			draw.changed = false
			if err := s.fit(r); err != nil {
				t.Fatal(err)
			}
			_, n := m.size(draw.levels)
			if !draw.raised || n > DefaultDisplacementTriangles {
				t.Fatalf("half height %.2f, frame %d: raised %v with %d triangles", half, frame, draw.raised, n)
			}
			if frame > 40 && draw.changed {
				t.Errorf("half height %.2f, frame %d: the cut still changes", half, frame)
			}
		}
		// Only meshes that do not fit uncut are drawn flat, for as long as
		// they do not.
		r.cfg.DisplacementTriangles = len(m.faces)
		if err := s.fit(r); err != nil || draw.raised {
			t.Fatalf("half height %.2f: raised %v over the limit, %v", half, draw.raised, err)
		}
		r.cfg.DisplacementTriangles = 0
		if err := s.fit(r); err != nil || !draw.raised {
			t.Fatalf("half height %.2f: raised %v with room again, %v", half, draw.raised, err)
		}
	}
}

func TestDisplacementBudget(t *testing.T) {
	s := pictured(t)
	needsCompute(t, s.r)
	height := heightMap(t, s.r, 256, func(x, y int) byte { return byte(x ^ y) })
	mat := reliefMaterial(t, s.r, height, gfx.SurfaceGraph{Displacement: .1})
	for i := range 4 {
		s.add(float32(i%2)*2-1, 0, float32(i/2)*2-1, 1.8, 1.8).Material = mat
	}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1.5, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	s.p.Views[0].Width, s.p.Views[0].Height = 512, 512
	relieved(t, s)
	full := s.r.Stats().Displacement
	s.r.cfg.DisplacementTriangles = int(full.Triangles / 5)
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1.51, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	relieved(t, s)
	less := s.r.Stats().Displacement
	if full.Instances != 4 || less.Instances != 4 || less.Triangles > full.Triangles/5 || less.Triangles < full.Triangles/50 {
		t.Errorf("full %+v, with a fifth of the triangles %+v", full, less)
	}
	s.r.cfg.DisplacementTriangles = -1
	relieved(t, s)
	if st := s.r.Stats().Displacement; st.Instances != 0 || st.Flat != 4 {
		t.Errorf("turned off: %+v", st)
	}
	if err := s.r.DestroyMesh(s.plate); err != nil {
		t.Fatal(err)
	}
	if n := len(s.r.displaced.live) + len(s.r.displaced.bases); n != 0 {
		t.Errorf("%d objects outlive their mesh", n)
	}
}

// A displaced limb has the same motion vectors as one without relief, also
// when it carries the extra attributes, and none once it rests.
func TestDisplacementPoseMotion(t *testing.T) {
	const w, h = 96, 64
	for _, c := range []struct{ morph, extra bool }{{}, {morph: true}, {extra: true}} {
		s := newStage(t, w, h, Config{AntiAliasing: AATemporal, NoBackgroundPrewarm: true})
		r, p := s.r, s.p
		needsCompute(t, r)
		if err := r.PrewarmBuiltins(); err != nil {
			t.Fatal(err)
		}
		d := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
		if c.extra {
			d.Format = gfx.MeshPosNormalUVTangentUV1Color
		}
		var shift gfx.MorphTarget
		for i, at := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
			d.Vertices = append(d.Vertices, at[0], at[1], 0, 0, 0, 1, at[0]/2+.5, at[1]/2+.5, 1, 0, 0, 1)
			if c.extra {
				d.Vertices = append(d.Vertices, 0, 0, 1, 1, 1, 1)
			}
			d.Skin = append(d.Skin, gfx.Influence{Weights: [4]float32{1}})
			shift.Vertices, shift.Position = append(shift.Vertices, uint32(i)), append(shift.Position, [3]float32{1})
		}
		if c.morph {
			d.Skin, d.Morphs = nil, []gfx.MorphTarget{shift}
		}
		mat := reliefMaterial(t, r, heightMap(t, r, 64, func(x, y int) byte { return byte(x * 8) }), gfx.SurfaceGraph{Displacement: .05})
		if err := r.PrewarmMaterials(); err != nil {
			t.Fatal(err)
		}
		p.Instances = []gfx.Instance{{Mesh: s.mesh(d), Material: mat, MotionID: 1, Transform: mgl32.Translate3D(0, 0, -2), Color: mgl32.Vec4{1, 1, 1, 1}}}
		if c.morph {
			p.Instances[0].Morphs = p.AddMorphs([]float32{1e-6})
		} else {
			p.Instances[0].Palette, _ = p.AddPalette(1)
		}
		pose := func(x float32) {
			if c.morph {
				p.Morphs[0].Weight = x
			} else {
				p.Joints[0] = mgl32.Translate3D(x, 0, 0)
			}
			p.Frame++
			s.draw()
		}
		// Let the pipelines of a moving pose build before measuring.
		for i := range 6 {
			pose(float32(i%2)*.001 + 1e-6)
		}
		pose(1e-6)
		step := float32(.125) / p.Views[0].Proj[0]
		velocity := make([]byte, w*h*8)
		for _, m := range []struct{ to, x float32 }{{2 * step, -.125}, {step, .0625}, {step, 0}, {1e-6, .0625}} {
			pose(m.to)
			if n := r.Stats().Displacement.Instances; n != 1 {
				t.Fatalf("%+v: %d displaced", c, n)
			}
			if err := r.dev.ReadTextureRegion(r.views[0].taa.velocity, w, h, velocity); err != nil {
				t.Fatal(err)
			}
			at := velocity[8*(32*w+48):]
			x, tag := halfFloat(binary.LittleEndian.Uint16(at)), halfFloat(binary.LittleEndian.Uint16(at[6:]))
			// The relief stands up to .05 nearer than the plate.
			if math.Abs(float64(x-m.x)) > .005 || tag <= 0 {
				t.Errorf("%+v, moved to %.3f: velocity %.4f tag %v, want %.4f", c, m.to, x, tag, m.x)
			}
		}
	}
}

// heights reads the lowest and the highest vertex of what was displaced.
func heights(t *testing.T, r *Renderer) (lo, hi float32) {
	t.Helper()
	lo, hi = float32(math.Inf(1)), float32(math.Inf(-1))
	for _, d := range r.displaced.draws {
		if !d.raised {
			lo, hi = min(lo, 0), max(hi, 0)
			continue
		}
		m, _ := r.meshes.Get(meshHandle(d.mesh))
		n, _ := d.base.mesh.size(d.levels)
		b := make([]byte, n*meshVertexStride)
		if err := r.dev.(gfx.BufferReader).ReadBuffer(m.vbuf, 0, b); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(b); i += meshVertexStride {
			y := math.Float32frombits(binary.LittleEndian.Uint32(b[i+4:]))
			lo, hi = min(lo, y), max(hi, y)
		}
	}
	return lo, hi
}

// The surface follows a height map that the program writes, in the frame of
// the write and with a still camera.
func TestDisplacementDynamicHeight(t *testing.T) {
	s := pictured(t)
	needsCompute(t, s.r)
	id, err := s.r.CreateDynamicTexture("height", 64, 64)
	if err != nil {
		t.Fatal(err)
	}
	in := s.add(0, 0, 0, 1, 1)
	in.Transform = mgl32.Scale3D(4, 4, 4)
	in.Material = reliefMaterial(t, s.r, id, gfx.SurfaceGraph{Displacement: .25})
	pix := make([]byte, 4*64*64)
	relieved(t, s)
	for _, v := range []byte{0, 255, 0} {
		for i := range pix {
			pix[i] = v
		}
		if err := s.r.WriteDynamicTexture(id, pix); err != nil {
			t.Fatal(err)
		}
		s.one(t)
		want := .25 * float32(v) / 255
		if lo, hi := heights(t, s.r); lo != want || hi != want {
			t.Errorf("a map of %d puts the surface from %v to %v, want %v", v, lo, hi, want)
		}
		s.one(t)
		if n := s.r.Stats().Displacement.Updates; n != 0 {
			t.Errorf("a still map is cut %d times", n)
		}
	}
}

// Tracks leave the surface when their field is turned off.
func TestDisplacementTracksOff(t *testing.T) {
	for _, triplanar := range []bool{false, true} {
		s := pictured(t)
		needsCompute(t, s.r)
		in := s.add(0, 0, 0, 1, 1)
		in.Transform = mgl32.Scale3D(4, 1, 4)
		black := heightMap(t, s.r, 64, func(x, y int) byte { return 0 })
		in.Material = reliefMaterial(t, s.r, black, gfx.SurfaceGraph{Displacement: .1, Triplanar: triplanar, Trail: &gfx.TrailSurface{Depth: .3, Relief: true}})
		s.p.Trails = gfx.TrailField{Size: 20}
		s.p.TrailStamps = []gfx.TrailStamp{{Serial: 1, Shape: gfx.TrailRound, Half: mgl32.Vec2{.5}, Depth: .3}}
		relieved(t, s)
		if lo, _ := heights(t, s.r); lo > -.25 {
			t.Errorf("triplanar %v: the track is %v deep", triplanar, -lo)
		}
		s.p.Trails, s.p.TrailStamps = gfx.TrailField{}, nil
		relieved(t, s)
		if lo, hi := heights(t, s.r); lo != 0 || hi != 0 {
			t.Errorf("triplanar %v: without tracks the surface lies from %v to %v", triplanar, lo, hi)
		}
	}
}

// Where the device cannot displace, the mesh is drawn as it is.
func TestDisplacementFallsBack(t *testing.T) {
	s := pictured(t)
	if s.r.dev.Caps().Backend.DesktopCompute() {
		t.Skip("this device displaces")
	}
	height := heightMap(t, s.r, 16, func(x, y int) byte { return 255 })
	s.add(0, 0, 0, 4, 4).Material = reliefMaterial(t, s.r, height, gfx.SurfaceGraph{Displacement: 1})
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}}
	if c := relieved(t, s)(32, 32); c[0] < 40 {
		t.Errorf("the flat plate is %v", c)
	}
	if st := s.r.Stats().Displacement; st.Flat != 1 || st.Instances != 0 {
		t.Errorf("stats %+v", st)
	}
}

// A kept scene shows the relief too, in the shape its cameras ask for, and
// goes back to its own records when the relief goes.
func TestDisplacementInScene(t *testing.T) {
	s := pictured(t)
	needsCompute(t, s.r)
	height := heightMap(t, s.r, 64, func(x, y int) byte { return byte(255 * (x / 8 % 2)) })
	relief := reliefMaterial(t, s.r, height, gfx.SurfaceGraph{Displacement: .2})
	in := s.add(0, 0, 0, 4, 4)
	in.Material = relief
	in.MotionID = 7
	scene := NewScene(s.p)
	show := func() gfx.DisplacementStats {
		t.Helper()
		for range 400 {
			if _, err := s.r.RenderScene(scene); err != nil {
				t.Fatal(err)
			}
			waitSettled(t, s.r.Pipelines())
			if st := s.r.Stats().Displacement; st.Waiting == 0 {
				return st
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("the mesh is not prepared")
		return gfx.DisplacementStats{}
	}
	s.p.Views[0].Width, s.p.Views[0].Height = 256, 256
	scene.UpdateFrame(s.p)
	near := show()
	if near.Instances != 1 || s.p.Instances[0].Mesh != s.plate || scene.Instance(0).Mesh != s.plate {
		t.Fatalf("%+v; the packet's own mesh is %v", near, scene.Instance(0).Mesh)
	}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 30, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	scene.UpdateFrame(s.p)
	if far := show(); far.Instances != 1 || far.Triangles >= near.Triangles {
		t.Errorf("from 6 m %+v, from 30 m %+v", near, far)
	}
	scene.SetInstance(0, gfx.Instance{Mesh: s.plate, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Scale3D(4, 4, 4)})
	if st := show(); st.Instances != 0 {
		t.Errorf("without the material: %+v", st)
	}
}

func TestDisplacementTraced(t *testing.T) {
	s := pictured(t)
	needsCompute(t, s.r)
	height := heightMap(t, s.r, 64, func(x, y int) byte {
		if x >= 32 {
			return 255
		}
		return 0
	})
	in := s.add(0, 0, 0, 1, 1)
	in.Transform = mgl32.Scale3D(4, 4, 4)
	in.Material = reliefMaterial(t, s.r, height, gfx.SurfaceGraph{Displacement: .25})
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-1, -1, 0}.Normalize(), Color: mgl32.Vec3{2, 2, 2}, Shadows: true}
	v := &s.p.Views[0]
	v.View = mgl32.LookAtV(mgl32.Vec3{0, 8, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	v.Proj = gfx.PerspectiveReverseZ(.7, 1, .1)
	relieved(t, s) // enable rays after the cut is prepared
	trace := func() *ReferenceFrame {
		f, err := s.r.TraceReference(t.Context(), s.p, ReferenceSettings{Samples: 4, Bounces: 2, Scene: true})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := trace()
	far, near, top := f.Pixels[32*64+18], f.Pixels[32*64+27], f.Pixels[32*64+43]
	t.Logf("surface heights %.3f %.3f %.3f, direct light %.4f %.4f", far.Position[1], near.Position[1], top.Position[1], far.Direct[0], near.Direct[0])
	if math.Abs(float64(top.Position[1]-1)) > .02 || math.Abs(float64(near.Position[1])) > .02 || far.Direct[0] < near.Direct[0]+.05 {
		t.Fatal("ray hits or shadows disagree with the displaced step")
	}
	d := s.r.displaced.draws[0]
	before := s.r.rt.meshes[d.mesh]
	trace()
	if before == nil || before != s.r.rt.meshes[d.mesh] {
		t.Fatal("did not reuse the same cut")
	}
	v.View = mgl32.LookAtV(mgl32.Vec3{-6, .1, 0}, mgl32.Vec3{0, .1, 0}, mgl32.Vec3{0, 1, 0})
	f = trace()
	if f.Pixels[14*64+32].Depth > 0 || f.Pixels[25*64+32].Depth <= 0 {
		t.Fatal("incorrect traced silhouette")
	}
}

func TestDisplacementPose(t *testing.T) {
	checkDisplacementPose(t, false)
}

func TestDisplacementPoseNative(t *testing.T) {
	checkDisplacementPose(t, true)
}

func checkDisplacementPose(t *testing.T, native bool) {
	s := stageOf(t, causticStage(t, 64, 64, Config{HardwareRayQueries: native}).r)
	needsCompute(t, s.r)
	data := &gfx.MeshData{Label: "sleeve", Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	var shape gfx.MorphTarget
	for j, c := range [][2]float32{{-2, 2}, {2, 2}, {2, -2}, {-2, -2}} {
		data.Vertices = append(data.Vertices, c[0], 0, c[1], 0, 1, 0, c[0]/4+.5, c[1]/4+.5, 1, 0, 0, 1)
		data.Skin = append(data.Skin, gfx.Influence{Weights: [4]float32{1}})
		shape.Vertices = append(shape.Vertices, uint32(j))
		shape.Position = append(shape.Position, [3]float32{0, .4, 0})
	}
	data.Morphs = []gfx.MorphTarget{shape}
	id, err := s.r.CreateMesh(data)
	if err != nil {
		t.Fatal(err)
	}
	height := heightMap(t, s.r, 64, func(x, y int) byte {
		if x >= 32 {
			return 255
		}
		return 0
	})
	in := s.add(0, 0, 0, 1, 1)
	in.Mesh, in.Palette, in.Morphs = id, 1, gfx.MorphRange{Count: 1}
	in.Material = reliefMaterial(t, s.r, height, gfx.SurfaceGraph{Displacement: .3})
	s.p.Palettes = []gfx.Palette{{Count: 1}}
	s.p.Joints = []mgl32.Mat4{mgl32.Ident4()}
	s.p.Morphs = []gfx.MorphWeight{{Weight: .5}}
	v := &s.p.Views[0]
	v.View = mgl32.LookAtV(mgl32.Vec3{0, 8, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	v.Proj = gfx.PerspectiveReverseZ(.7, 1, .1)
	for i, step := range [][2]float32{{0, .5}, {.3, 1}, {.3, 0}, {0, 0}} {
		s.p.Joints[0] = mgl32.Translate3D(0, step[0], 0)
		s.p.Morphs[0].Weight = step[1]
		f, err := s.r.TraceReference(t.Context(), s.p, ReferenceSettings{Samples: 1, Bounces: 1, Scene: true})
		if err != nil {
			t.Fatal(err)
		}
		left, right := f.Pixels[32*64+20].Position[1], f.Pixels[32*64+44].Position[1]
		want := step[0] + .4*step[1]
		cut := &s.r.displaced.draws[0].refit
		stats := s.r.stats.Displacement
		t.Logf("native %v, %d builds, %d refits, readback %v", s.r.rt.native.active, cut.builds, cut.refits, time.Duration(stats.RayReadbackNS))
		if cut.builds != 1 || cut.refits != uint64(i) || i > 0 && stats.RayReadbackNS != 0 {
			t.Fatal("changing only the pose caused a cut readback")
		}
		t.Logf("joint %.1f weight %.1f heights %.3f %.3f", step[0], step[1], left, right)
		if math.Abs(float64(left-want)) > .01 || math.Abs(float64(right-want-.3)) > .01 || in.Mesh != id || in.Palette != 1 || in.Morphs.Count != 1 {
			t.Fatal("pose, relief or packet changed incorrectly")
		}
	}
	// Turn on off-screen water reflections after several GPU-only poses.
	// Even with the last pose frozen, the CPU copy still needs a refresh.
	s.p.Liquids = []gfx.Liquid{{}}
	if err := s.r.worldTrace.reserve(s.r, s.p); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		list, err := s.r.displaced.prepare(s.r, s.p)
		if err != nil || len(list) != 1 {
			t.Fatal("prepare for water", err, len(list))
		}
		d := s.r.displaced.draws[0]
		if d.cpuStale || d.refit.builds != 2 {
			t.Fatal("water needs exactly one CPU refresh", d.cpuStale, d.refit.builds)
		}
		m := s.r.rt.meshes[list[0].Mesh]
		for j := 0; j < len(m.tris); j += rayTriangleSize {
			if y := readStreamVec(m.tris[j:])[1]; y < -.01 || y > .31 {
				t.Fatal("water sees an older pose", y)
			}
		}
	}
}

func TestDisplacementStream(t *testing.T) {
	s := pictured(t)
	needsCompute(t, s.r)
	stream, err := s.r.NewDeformationStream(plate(), Deformation{
		MaxDisplacement: 1, Vertex: func(_ uint32, p, n mgl32.Vec3, c mgl32.Vec4) (mgl32.Vec3, mgl32.Vec3) { p[1] += c[0]; return p, n },
	})
	if err != nil {
		t.Fatal(err)
	}
	in := s.add(0, 0, 0, 1, 1)
	in.Mesh = stream.Mesh()
	in.Material = reliefMaterial(t, s.r, heightMap(t, s.r, 32, func(int, int) byte { return 255 }), gfx.SurfaceGraph{Displacement: .25})
	in.Transform = mgl32.Scale3D(4, 1, 4)
	relieved(t, s)
	for i, shift := range []float32{.125, .375, 0} {
		if err := stream.Update(uint64(i+1), mgl32.Vec4{shift}); err != nil {
			t.Fatal(err)
		}
		s.one(t)
		snapshot, err := s.r.DisplacedMesh(0)
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Indices) == 0 {
			t.Fatal("empty displaced cut")
		}
		for j := 1; j < len(snapshot.Vertices); j += snapshot.Format.Floats() {
			if y := snapshot.Vertices[j]; y != shift+.25 {
				t.Fatalf("frame %d at %f, want %f", i, y, shift+.25)
			}
		}
	}
}
