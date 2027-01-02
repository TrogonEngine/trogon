package render

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/lighting/dynamicgi"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestAutomaticGISettings(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	defaults := GIConfig{Quality: "medium", Rays: 64, Bounces: 3, Sweeps: 32, ProbeBudget: 32}
	if r.DynamicGI() != defaults || r.autoGI.src.Meshes != nil {
		t.Fatal("unexpected default cost", r.DynamicGI())
	}
	for _, bad := range []GIConfig{{Rays: 7}, {Rays: 4097}, {Bounces: 9}, {Sweeps: -1}, {Sweeps: 33}, {ProbeBudget: -1}, {Quality: "wrong"}} {
		if r.SetDynamicGI(bad) == nil || r.DynamicGI() != defaults {
			t.Fatalf("accepted %+v", bad)
		}
	}
	id, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	if r.SetDynamicGI(GIConfig{Enabled: true}) == nil {
		t.Fatal("enabled without retained mesh")
	}
	if err := r.DestroyMesh(id); err != nil {
		t.Fatal(err)
	}
	if err := r.SetDynamicGI(GIConfig{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := r.Render(packet(nil, 0)); err != nil {
		t.Fatal(err)
	}
	if n, active := r.GIProgress(); active || n != 0 {
		t.Fatal("empty null frame reported active", n)
	}
}

func TestAutomaticGIAssets(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{RetainGISources: true})
	defer closeAll(t, r, dev)
	m := cube()
	mesh, err := r.CreateMesh(m)
	if err != nil {
		t.Fatal(err)
	}
	src := &r.autoGI.src
	m.Vertices[0], m.Indices[0] = 9, 1
	if src.Meshes[mesh].Vertices[0] != 0 || src.Meshes[mesh].Indices[0] != 0 {
		t.Fatal("borrowed mutable mesh")
	}
	pixel := []byte{10, 80, 255, 255}
	tex, err := r.UploadTexture(&gfx.TextureData{Width: 1, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{pixel}})
	if err != nil {
		t.Fatal(err)
	}
	pixel[0] = 255
	if src.Textures[tex].Mips[0][0] != 10 {
		t.Fatal("borrowed mutable texture")
	}
	d := defaultMaterialDesc()
	d.Alpha = gfx.AlphaBlend
	d.Params.GlassIOR = 1.5
	d.Textures.BaseColor = tex
	mat, err := r.CreateMaterial(&d)
	if err != nil {
		t.Fatal(err)
	}
	d.Textures.BaseColor = 0
	if src.Materials[mat].Textures.BaseColor != tex {
		t.Fatal("borrowed material")
	}
	if err := r.SetDynamicGI(GIConfig{Enabled: true, Specular: true}); err != nil {
		t.Fatal(err)
	}
	if r.SetGIAbsorption(mat, mgl32.Vec3{float32(math.NaN())}) == nil {
		t.Fatal("accepted NaN")
	}
	if err := r.SetGIAbsorption(mat, mgl32.Vec3{1, 0, 0}); err != nil {
		t.Fatal(err)
	}
	if src.Absorption[mat][0] != 1 {
		t.Fatal("absorption not registered")
	}
	if err := r.Render(packet([]gfx.MeshID{mesh}, 1)); err != nil {
		t.Fatal(err)
	}
	if _, active := r.GIProgress(); active {
		t.Fatal("unsupported device")
	}
	if err := r.DestroyMaterial(mat); err != nil {
		t.Fatal(err)
	}
	if err := r.DestroyTexture(tex); err != nil {
		t.Fatal(err)
	}
	if err := r.DestroyMesh(mesh); err != nil {
		t.Fatal(err)
	}
	if len(src.Meshes)+len(src.Materials)+len(src.Textures)+len(src.Absorption) != 0 {
		t.Fatal("retained destroyed assets")
	}
}

func TestAutomaticGIGrid(t *testing.T) {
	p := packet(nil, 0)
	for quality, res := range map[string][3]int{"low": {7, 4, 7}, "medium": {11, 6, 11}, "high": {17, 9, 17}} {
		v := giGrid(p, quality, giCenter(p, quality, nil))
		if v.Res != res {
			t.Fatal(quality, v.Res)
		}
		p.Views[0].View = mgl32.Translate3D(1, 0, 0)
		if giGrid(p, quality, giCenter(p, quality, nil)).Min != v.Min {
			t.Fatal("camera motion reset grid")
		}
	}
	baked := &gfx.IrradianceVolume{Max: mgl32.Vec3{2, 1, 2}, Res: [3]int{2, 1, 2}, SH: make([][4][3]float32, 4)}
	baked.SH[3][0][0] = 9
	p.Environment.Irradiance = baked
	v := giGrid(p, "medium", giCenter(p, "medium", nil))
	if v.Min != baked.Min || v.Max != baked.Max || v.SH != nil {
		t.Fatal("incorrect room bounds or doubled baseline")
	}
	last := v.Res[0]*v.Res[1]*v.Res[2] - 1
	if seedProbe(&v, baked, last)[0][0] != 9 || seedProbe(&v, baked, 0)[0][0] != 0 {
		t.Fatal("seed mapping")
	}
}

func TestAutomaticGISettleAndUnload(t *testing.T) {
	if !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("select Vulkan, DX12 or Metal")
	}
	r := cloudRenderer(t)
	checkComputeBackend(t, r.Caps())
	if err := r.SetDynamicGI(GIConfig{Enabled: true, Rays: 8, ProbeBudget: 1}); err != nil {
		t.Fatal(err)
	}
	id, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	stale, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	d := defaultMaterialDesc()
	material, err := r.CreateMaterial(&d)
	if err != nil {
		t.Fatal(err)
	}
	p := packet([]gfx.MeshID{stale, id, id}, 3)
	p.Instances[1].Material = material
	room := &gfx.IrradianceVolume{Res: [3]int{1, 1, 1}, SH: make([][4][3]float32, 1)}
	p.Environment.Irradiance = room
	if err := r.DestroyMesh(stale); err != nil {
		t.Fatal(err)
	}
	if err := r.DestroyMaterial(material); err != nil {
		t.Fatal(err)
	}
	for left := 31; left >= 0; left-- {
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		if p.Environment.Irradiance != room || len(p.Instances) != 3 {
			t.Fatal("renderer changed packet")
		}
		if n, active := r.GIProgress(); !active || n != left {
			t.Fatal("unexpected progress", n, active)
		}
		if s := r.Settled(0); s.PendingProbes != left || left > 0 && s.Settled {
			t.Fatal("wrong probe count", s)
		}
	}
	if !r.autoGI.src.Sky || r.autoGI.src.Sweeps != 32 {
		t.Fatal("automatic sky or default sweep count was not forwarded")
	}
	if err := r.SetDynamicGI(GIConfig{Enabled: true, Rays: 8, ProbeBudget: 1, Sweeps: 2, DisableSky: true}); err != nil {
		t.Fatal(err)
	}
	for left := 1; left >= 0; left-- {
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		if n, active := r.GIProgress(); !active || n != left || r.autoGI.src.Sky {
			t.Fatalf("two sweeps with sky disabled: pending %d active %t sky %t", n, active, r.autoGI.src.Sky)
		}
	}
	if err := r.SetDynamicGI(GIConfig{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Render(p); err != nil {
		t.Fatal(err)
	}
	if _, active := r.GIProgress(); active || r.gi.vol != room || r.gi.filtered {
		t.Fatal("did not return to room lighting")
	}
}

func TestAutomaticGIOceanPositions(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{RetainGISources: true})
	defer closeAll(t, r, dev)
	ocean, err := r.NewOcean(OceanConfig{Grid: 16, WindAngle: -2})
	if err != nil {
		t.Fatal(err)
	}
	id := ocean.mesh
	g := &r.autoGI
	if !g.src.Deform {
		t.Fatal("automatic GI did not request GPU deformation")
	}
	p := packet(nil, 0)
	for i := range 2 {
		p.Instances = p.Instances[:0]
		if err := ocean.Append(p, OceanFrame{Seconds: float64(i)}); err != nil {
			t.Fatal(err)
		}
		stream := g.src.Positions[id]
		if stream.Buffer == 0 || stream.Stride != meshVertexStride || stream.Revision != uint64(i+1) || !stream.IgnoreTint {
			t.Fatal(stream)
		}
		original := p.Instances
		g.hostPositions(p)
		if p.Instances[0].Color != (mgl32.Vec4{1, 1, 1, 1}) || original[0].Color == p.Instances[0].Color {
			t.Fatal("incorrect ocean tint")
		}
		if !bytes.Equal(uploadBytes(g.src.Meshes[id].Vertices), ocean.data) {
			t.Fatal("host tree would use stale wave heights")
		}
		p.Instances = original
	}
	if err := ocean.Close(); err != nil {
		t.Fatal(err)
	}
	if g.src.Positions[id].Buffer != 0 || g.live[id] != nil {
		t.Fatal("retained a destroyed ocean")
	}
}

func TestIndirectPacketIsolation(t *testing.T) {
	var p gfx.FramePacket
	p.GIProxies = []gfx.Instance{{Mesh: 1}}
	p.Instances = []gfx.Instance{{Mesh: 2}}
	p.Lights = []gfx.Light{{Intensity: 2}}
	p.AddPalette(2)
	q, err := indirectPacket(&p)
	if err != nil || q.Instances[0].Mesh != 1 || len(q.Joints)+len(q.Palettes) != 0 || q.Lights[0].Intensity != 2 || len(p.Joints) != 2 || p.Instances[0].Mesh != 2 {
		t.Fatalf("proxy selection: %v", err)
	}
	var s Scene
	s.Replace(&p)
	p.GIProxies[0].Palette = 1
	if _, err := indirectPacket(&p); err == nil {
		t.Fatal("accepted animated proxy")
	}
	p.Reset()
	if len(p.GIProxies) != 0 || s.packet.GIProxies[0].Palette != 0 {
		t.Fatal("proxy storage shared or stale")
	}
	s.Replace(&p)
	if len(s.packet.GIProxies) != 0 {
		t.Fatal("disabled proxies still resident")
	}
}

// Only the indirect geometry emits. The camera sees a plain white receiver.
// A seed, a CPU light list or a stale storage binding cannot explain both
// the on-device coefficients and the colour change on the receiver.
func checkAutomaticGI(t *testing.T) {
	const count = 7 // low quality splits the longest axis into six intervals
	cfg := GIConfig{Enabled: true, Quality: "low", Rays: 16, Bounces: 1, Sweeps: 2, ProbeBudget: count, DisableSky: true}
	s, d := newParityStage(t, 64, 64, Config{DynamicGI: cfg, AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	white := mgl32.Vec4{1, 1, 1, 1}
	center := mgl32.Vec3{0, 0, -3}
	seed := &gfx.IrradianceVolume{Min: center.Sub(mgl32.Vec3{.25, 0, 0}), Max: center.Add(mgl32.Vec3{.25, 0, 0}), Res: [3]int{1, 1, 1}, SH: make([][4][3]float32, 1)}
	seed.SH[0][0][2] = 3
	p.Environment.Irradiance = seed
	p.Environment.Intensity = .001
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.QuadMesh()), Transform: mgl32.Translate3D(0, 0, -3).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)), Color: white}}
	p.GIProxies = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Transform: mgl32.Translate3D(0, 0, -3), Color: white}}
	for channel := range 2 {
		mat := defaultMaterialDesc()
		mat.Params.Emissive[channel] = 1
		id, err := r.CreateMaterial(&mat)
		if err != nil {
			t.Fatal(err)
		}
		p.GIProxies[0].Material = id
		prior := d.dispatches[d.probes]
		for range 2 {
			p.Frame++
			s.draw()
		}
		if pending, active := r.GIProgress(); !active || pending != 0 || !r.gi.filtered || r.gi.vol == seed || r.autoGI.hostDeformation || p.Environment.Irradiance != seed {
			t.Fatalf("automatic GI pending %d active %t filtered %t host %t", pending, active, r.gi.filtered, r.autoGI.hostDeformation)
		}
		if d.probes == 0 || d.dispatches[d.probes]-prior != 2 || d.tree == 0 || d.dispatches[d.tree] == 0 {
			t.Fatalf("probe sweeps %d, GPU tree builds %d", d.dispatches[d.probes]-prior, d.dispatches[d.tree])
		}
		// Filtered probes use twelve float32 SH coefficients followed
		// by a separate array of twelve-word visibility/history records.
		data := make([]byte, dynamicgi.FilteredProbeBytes*count)
		if err := d.ReadBuffer(r.gi.buf, 0, data); err != nil {
			t.Fatal(err)
		}
		word := func(record, k int) float32 {
			return math.Float32frombits(binary.LittleEndian.Uint32(data[48*record+4*k:]))
		}
		for i := range count {
			if visits := word(count+i, 3); visits != 2 {
				t.Fatalf("probe %d visits %g", i, visits)
			}
			for c := range 3 {
				want := float32(0)
				if c == channel {
					want = float32(math.Sqrt(4 * math.Pi))
				}
				if dc := word(i, c*4); !finite(dc) || mgl32.Abs(dc-want) > .001 {
					t.Fatalf("channel %d probe %d DC %g, want %g", c, i, dc, want)
				}
			}
		}
		pixel := s.read().NRGBAAt(32, 32)
		t.Logf("emission %v receiver %v", mat.Params.Emissive, pixel)
		rgb := [3]uint8{pixel.R, pixel.G, pixel.B}
		if rgb[channel] < 130 || rgb[1-channel] > 30 || rgb[2] > 30 {
			t.Fatal("receiver did not consume traced probes", pixel)
		}
	}
	if err := r.SetDynamicGI(GIConfig{}); err != nil {
		t.Fatal(err)
	}
	p.Frame++
	if pixel := s.draw().NRGBAAt(32, 32); pixel.B < 130 || pixel.R > 30 || pixel.G > 30 {
		t.Fatal("receiver did not return to authored probes", pixel)
	}
}

// The camera's grid moves only once it is past the middle between two places,
// and by whole probe distances.
func TestAutomaticGICenter(t *testing.T) {
	p := packet(nil, 0)
	look := func(x float32) { p.Views[0].View = mgl32.Translate3D(-x, 0, 0) }
	for quality, step := range map[string]float32{"low": 8, "medium": 7.2, "high": 7.5} {
		var held []mgl32.Vec3
		moves := 0
		for i := range 40 {
			look(step/2 + .02*float32(i%3-1))
			c := giCenter(p, quality, held)
			if len(held) > 0 && c != held[0] {
				moves++
			}
			held = []mgl32.Vec3{c}
		}
		if moves != 0 {
			t.Errorf("%s: a bobbing head moved the grid %d times", quality, moves)
		}
		look(step * .6)
		if c := giCenter(p, quality, held); mgl32.Abs(c[0]-step) > 1e-4 {
			t.Errorf("%s: centre %v, want %v", quality, c, step)
		}
	}
}

// A floor under a white sky keeps its light while the camera's grid moves
// along, and while the first probes are still to be visited.
func TestAutomaticGIMovesWithCamera(t *testing.T) {
	for name, c := range map[string]GIConfig{"near": {}, "cascades": {Cascades: 3}, "quadratic": {Quadratic: true, AdaptiveRays: true, SelectiveUpdates: true}} {
		t.Run(name, func(t *testing.T) {
			c.Enabled, c.Sweeps = true, 4
			s := newIndirectStage(t, 48, 48, Config{DynamicGI: c, AntiAliasing: AAOff, NoBackgroundPrewarm: true, DisableRayTracing: true})
			s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Transform: mgl32.Translate3D(0, -2, 0).Mul4(mgl32.Scale3D(80, .5, 80)), Color: mgl32.Vec4{.8, .8, .8, 1}}}
			white := mgl32.Vec3{1, 1, 1}
			s.p.Environment.Sky = weather.Sky{Zenith: white, Horizon: white, Ground: white}
			floor := func(x float32) float32 {
				s.p.Views[0].View = mgl32.HomogRotate3DX(.4).Mul4(mgl32.Translate3D(-x, 0, 0))
				return s.settle(1)[39*48+24][0]
			}
			if v := floor(3); v < .7 {
				t.Errorf("floor %v before the first visits", v)
			}
			for range 400 {
				floor(3)
				if n, _ := s.r.GIProgress(); n == 0 {
					break
				}
			}
			want := floor(3)
			before := s.r.autoGI.centers[0]
			for i := range 60 {
				if v := floor(3 + .05*float32(i)); mgl32.Abs(v-want) > .12*want {
					t.Errorf("floor %v at x = %.2f, was %v", v, 3+.05*float32(i), want)
				}
			}
			if s.r.autoGI.centers[0] == before {
				t.Fatal("the grid did not move")
			}
		})
	}
}

// What the raster pass draws or leaves out does not stop the frame, or the
// probes, when dynamic GI is on. Whatever else the probes refuse leaves the
// frame with its own lighting.
func TestAutomaticGIOddScenes(t *testing.T) {
	s := newIndirectStage(t, 48, 48, Config{DynamicGI: GIConfig{Enabled: true, Quality: "low", Rays: 16, Bounces: 1, Sweeps: 2},
		AntiAliasing: AAOff, NoBackgroundPrewarm: true, DisableRayTracing: true})
	floor := gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Transform: mgl32.Translate3D(0, -2, 0).Mul4(mgl32.Scale3D(40, .5, 40)), Color: mgl32.Vec4{.8, .8, .8, 1}}
	d := defaultMaterialDesc()
	d.Params.Emissive = mgl32.Vec3{-1, 0, 0}
	dark, err := s.r.CreateMaterial(&d)
	if err != nil {
		t.Fatal(err)
	}
	lamp := gfx.Light{Position: mgl32.Vec3{0, 1, 0}, Color: mgl32.Vec3{1, 1, 1}, Intensity: 1, Range: 5}
	for _, c := range []struct {
		name string
		set  func(in *gfx.Instance, l *gfx.Light)
		on   bool
	}{
		{"plain", func(*gfx.Instance, *gfx.Light) {}, true},
		{"missing submesh", func(in *gfx.Instance, _ *gfx.Light) { in.Submesh = 1 }, true},
		{"negative tint", func(in *gfx.Instance, _ *gfx.Light) { in.Color[0] = -.1 }, true},
		{"negative emission", func(in *gfx.Instance, _ *gfx.Light) { in.Material = dark }, true},
		{"negative lamp", func(_ *gfx.Instance, l *gfx.Light) { l.Intensity = -1 }, true},
		{"negative lamp colour", func(_ *gfx.Instance, l *gfx.Light) { l.Color[1] = -1 }, true},
		{"negative range", func(_ *gfx.Instance, l *gfx.Light) { l.Range = -1 }, false},
		{"plain again", func(*gfx.Instance, *gfx.Light) {}, true},
	} {
		in, l := floor, lamp
		c.set(&in, &l)
		s.p.Instances, s.p.Lights = []gfx.Instance{floor, in}, []gfx.Light{lamp, l}
		s.settle(24)
		if n, on := s.r.GIProgress(); on != c.on || n != 0 {
			t.Errorf("%s: GI on %v, pending %d", c.name, on, n)
		}
		if s.p.Lights[1] != l || s.p.Instances[1] != in {
			t.Errorf("%s: changed the packet", c.name)
		}
	}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{-1, 0, 0}}
	s.settle(1)
	if _, on := s.r.GIProgress(); !on {
		t.Error("a sun below zero stops the probes")
	}
}

// Under the physical sky the sun is a little different at every height. A
// head that bobs does not start the probes anew, but a real climb does.
func TestAutomaticGIHoldsAirLight(t *testing.T) {
	s := newIndirectStage(t, 48, 48, Config{DynamicGI: GIConfig{Enabled: true, Quality: "low", Rays: 16, Bounces: 1, Sweeps: 2, ProbeBudget: 256},
		AntiAliasing: AAOff, NoBackgroundPrewarm: true, DisableRayTracing: true})
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Transform: mgl32.Translate3D(0, -2, 0).Mul4(mgl32.Scale3D(40, .5, 40)), Color: mgl32.Vec4{.8, .8, .8, 1}}}
	s.p.Environment.Air.Density = 1
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.3, -1, .2}, Color: mgl32.Vec3{2, 2, 2}}
	s.p.Moon = gfx.DirectionalLight{Direction: mgl32.Vec3{-.3, -1, .2}, Color: mgl32.Vec3{.1, .1, .2}}
	s.settle(12)
	if n, on := s.r.GIProgress(); !on || n != 0 {
		t.Fatal("not settled", on, n)
	}
	given := s.p.Sun
	for i := range 20 {
		s.p.Views[0].View = mgl32.Translate3D(0, -.04*float32(math.Sin(float64(i)*.4)), 0)
		s.settle(1)
		if n, _ := s.r.GIProgress(); n != 0 {
			t.Fatalf("frame %d: %d probes start anew", i, n)
		}
	}
	if s.p.Sun != given {
		t.Error("changed the packet")
	}
	g := &s.r.autoGI
	low := g.sun
	p := *s.p
	p.Sun.Color = low.Mul(1.005)
	if g.holdAir(&p); p.Sun.Color != low {
		t.Error("a change nobody sees passes")
	}
	p.Sun.Color = low.Mul(1.02)
	if g.holdAir(&p); p.Sun.Color == low || g.sun != p.Sun.Color {
		t.Error("the light no longer follows")
	}
}

func TestProxyBatches(t *testing.T) {
	c := GIConfig{ProxyBatchFrames: 4, ProbeBudget: 16, BurstProbeBudget: 32}
	g := automaticGI{}
	for i, want := range []int{16, 0, 0, 0, 64, 0, 0, 0, 64} {
		if got := g.proxyBudget(c, 16, 165, i != 0); got != want {
			t.Fatalf("submission %d got %d, want %d", i, got, want)
		}
	}
	if g.proxyBudget(c, 16, 165, true) != 0 || g.proxyBudget(c, 32, 165, true) != 48 || g.deferredProbes != 0 {
		t.Fatal("a lighting burst must flush the outstanding work")
	}
	g.remaining = 24
	if g.proxyBudget(c, 16, 165, true) != 0 || g.proxyBudget(c, 16, 165, true) != 32 {
		t.Fatal("late partial batch")
	}
	g.remaining = 0
	if g.proxyBudget(c, 16, 20, true) != 16 || g.proxyBudget(c, 16, 165, true) != 0 || g.proxyBudget(c, 16, 165, false) != 16 {
		t.Fatal("small grid or stale work in replacement grid")
	}
	c.ProxyBatchFrames = 5
	if _, err := c.normalized(); err == nil {
		t.Fatal("unbounded lighting delay")
	}
}
