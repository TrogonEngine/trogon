package render

import (
	"bytes"
	"errors"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestPlumeVariation(t *testing.T) {
	for _, tt := range []struct {
		a, b, want uint32
	}{
		{0xdeadbeef, 0xdeadbeef, 0},
		{0, 1, 1},
		{0xffff, 0, 255},
		{0x00410000, 0x00010000, 64},
		{0x10100000, 0xff230000, 239},
		{0xff00ffff, 0xfeffffff, 255},
	} {
		if got := plumeVariation([]uint32{tt.a, tt.b, tt.a}); got != tt.want {
			t.Errorf("range for %08x and %08x = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestVolumesNeedCompute(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, d)
	if _, err := r.CreateVolume(block(t, 1, gfx.VolumePoint{Density: 1})); !errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := r.NewSmoke(SmokeConfig{}); !errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := r.NewSmoke(SmokeConfig{Grid: 4}); err == nil || errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal(err)
	}
}

// Freed ranges join, so that the pool does not break up into pieces.
func TestVolumePoolRanges(t *testing.T) {
	r := &Renderer{}
	r.limits.MaxStorageBufferBindingSize, r.limits.MaxBufferSize = 1<<30, 1<<30
	s := &plumeState{words: 1000, free: []plumeRange{{0, 1000}}}
	var got []plumeRange
	for _, n := range []uint32{100, 99, 301, 400} {
		a, err := s.reserve(r, n)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, a)
	}
	for i, a := range got[1:] {
		if a.first != got[i].first+got[i].words || a.words%4 != 0 {
			t.Fatal(got)
		}
	}
	for _, i := range []int{1, 3, 0, 2} {
		s.release(got[i])
	}
	if !slices.Equal(s.free, []plumeRange{{0, 1000}}) {
		t.Fatal(s.free)
	}
}

// block is a volume with the same value everywhere, from -1 to 1.
func block(t *testing.T, bricks uint32, v gfx.VolumePoint) *gfx.VolumeData {
	t.Helper()
	d, err := gfx.NewVolumeData("block", [3]uint32{bricks, bricks, bricks}, mgl32.Vec3{-1, -1, -1}, mgl32.Vec3{1, 1, 1}, func(_ [3]uint32, p *[gfx.VolumeBrickPoints]gfx.VolumePoint) bool {
		for i := range p {
			p[i] = v
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

type readableStorage struct{ gfx.Device }

func (d readableStorage) CreateBuffer(desc *gfx.BufferDesc) (gfx.BufferID, error) {
	c := *desc
	if c.Usage&gfx.BufferStorage != 0 {
		c.Usage |= gfx.BufferCopySrc
	}
	return d.Device.CreateBuffer(&c)
}

func volumeStage(t *testing.T, cfg Config) *stage {
	t.Helper()
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	cfg.NoBackgroundPrewarm, cfg.DisableRayTracing = true, true
	s := newStage(t, 64, 64, cfg)
	s.p.Environment.Exposure = 1
	return s
}

func (s *stage) volume(d *gfx.VolumeData) gfx.VolumeID {
	s.t.Helper()
	id, err := s.r.CreateVolume(d)
	if err != nil {
		s.t.Fatal(err)
	}
	return id
}

func within(a, b, within float32) bool { return mgl32.Abs(a-b) <= within }

// Light through volumes follows Beer's law, whatever overlaps, however a
// volume is turned, and in any order. A pane inside is dimmed by what is
// in front of it, and what is behind shows through it.
func TestVulkanVolumeAbsorption(t *testing.T) {
	for _, aa := range []AntiAliasing{AAOff, AAMSAA4x, AATemporal} {
		s := volumeStage(t, Config{AntiAliasing: aa})
		wall := gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{1, 1, 1, 1}), Color: mgl32.Vec4{1, 1, 1, 1},
			Transform: mgl32.Translate3D(0, 0, -12).Mul4(mgl32.Scale3D(30, 30, .1))}
		pane, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "pane", Features: []string{"UNLIT"}, Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 0, 0, .5}, Roughness: 1}})
		if err != nil {
			t.Fatal(err)
		}
		id := s.volume(block(t, 3, gfx.VolumePoint{Density: .5}))
		at := func(z, scale float32) gfx.Volume {
			return gfx.Volume{Volume: id, Albedo: mgl32.Vec3{1e-6, 1e-6, 1e-6}, Transform: mgl32.Translate3D(0, 0, z).Mul4(mgl32.Scale3D(1, 1, scale))}
		}
		look := func(v ...gfx.Volume) mgl32.Vec3 {
			t.Helper()
			s.p.Volumes = v
			return s.settle(3)[32*64+32]
		}
		s.p.Instances = []gfx.Instance{wall}
		clear := look()
		for _, c := range []struct {
			name  string
			v     []gfx.Volume
			depth float64 // optical
		}{
			{"one", []gfx.Volume{at(-6, 1)}, 1},
			{"deep", []gfx.Volume{at(-6, 2)}, 2},
			{"apart", []gfx.Volume{at(-4, 1), at(-8, 1)}, 2},
			{"overlapping", []gfx.Volume{at(-6, 1), at(-7, 1)}, 2},
			{"other order", []gfx.Volume{at(-7, 1), at(-6, 1)}, 2},
			{"behind the wall", []gfx.Volume{at(-14, 1)}, 0},
			{"half in the wall", []gfx.Volume{at(-11.9, 1)}, .5},
			{"around the camera", []gfx.Volume{at(0, 2)}, 1},
		} {
			got, want := look(c.v...)[0], clear[0]*float32(math.Exp(-c.depth))
			if !within(got, want, .02) {
				t.Errorf("%v %s: %v, want %v", aa, c.name, got, want)
			}
		}
		s.p.Instances = append(s.p.Instances, gfx.Instance{Mesh: wall.Mesh, Material: pane, Color: mgl32.Vec4{1, 1, 1, 1},
			Transform: mgl32.Translate3D(0, 0, -6).Mul4(mgl32.Scale3D(5, 5, .001))})
		bare := look()
		got := look(at(-6, 2))
		// Depth 1 in front of the pane and 1 behind it.
		half := float32(math.Exp(-1))
		red := bare[0] - bare[1] // the pane's own light; the rest comes from the wall
		if want := (mgl32.Vec3{(red + bare[1]*half) * half, bare[1] * half * half, bare[2] * half * half}); got.Sub(want).Len() > .03 {
			t.Errorf("%v pane: %v, want %v without volume %v", aa, got, want, bare)
		}
		if st := s.r.stats.Volumes; st.Drawn != 1 || st.Overflow != 0 || st.Bytes == 0 {
			t.Errorf("%+v", st)
		}
	}
}

// One volume shades another and the floor from the sun, and fire lights the
// smoke beside it.
func TestVulkanVolumesLightEachOther(t *testing.T) {
	s := volumeStage(t, Config{AntiAliasing: AAOff})
	s.p.Environment.Intensity = .00001
	s.looksDown(8)
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, -.5, 0}, mgl32.Vec3{20, .5, 20})
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{1, -1, 0}, Color: mgl32.Vec3{3, 3, 3}}
	smoke := s.volume(block(t, 2, gfx.VolumePoint{Density: 1}))
	fire := s.volume(block(t, 2, gfx.VolumePoint{Emission: 1}))
	put := func(id gfx.VolumeID, x, y, size float32) gfx.Volume {
		return gfx.Volume{Volume: id, Transform: mgl32.Translate3D(x, y, 0).Mul4(mgl32.Scale3D(size, size, size)), Density: 2}
	}
	draw := func(v ...gfx.Volume) []mgl32.Vec3 {
		s.p.Volumes = v
		return s.settle(2)
	}
	lum := func(px []mgl32.Vec3, x float32) float32 { return around(px, s.floorPixel(x, 0), s.w, 1)[1] }

	bare := draw()
	low := put(smoke, 1, .5, .4)
	one := draw(low)
	// The sun comes down along +x: the shadow is beyond the smoke.
	if got, was := lum(one, 2.1), lum(bare, 2.1); got > .6*was {
		t.Fatal("no shadow on the floor", got, was)
	}
	if got, was := lum(one, -1), lum(bare, -1); !within(got, was, .01*was) {
		t.Fatal("shadow towards the sun", got, was)
	}
	high := put(smoke, -.5, 2, .5) // up the sun's ray through the low one
	if a, b := lum(one, 1), lum(draw(low, high), 1); b > .6*a {
		t.Fatal("no shadow on the other volume", a, b)
	}

	s.p.Sun = gfx.DirectionalLight{}
	dark := lum(draw(low), 1)
	flame := put(fire, -.3, .5, .4)
	flame.Emission = mgl32.Vec3{30, 10, 2}
	lit := around(draw(low, flame), s.floorPixel(1, 0), s.w, 1)
	if lit[1] < dark+.02 || lit[0] < 2*lit[1] {
		t.Fatal("fire does not light the smoke", dark, lit)
	}
	s.p.Lights = []gfx.Light{{Position: mgl32.Vec3{1, 2, 0}, Color: mgl32.Vec3{0, 1, 0}, Intensity: 10, Range: 6}}
	if a := lum(draw(low), 1); a < dark+.05 {
		t.Fatal("a lamp does not light the smoke", dark, a)
	}
}

// A larger volume in place of a small one, past the pool's first size, keeps
// what the other volumes hold. A budget that is spent is an error.
func TestVulkanVolumeBudget(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := volumeStage(t, Config{AntiAliasing: AAOff, VolumeMemory: 40 << 20})
	dev := s.r.dev
	s.r.dev = readableStorage{dev}
	defer func() { s.r.dev = dev }()
	small := s.volume(block(t, 2, gfx.VolumePoint{Density: 1}))
	read := func() []byte {
		v, _ := s.r.plumes.volumes.Get(volumeHandle(small))
		out := make([]byte, v.at.words*4)
		if err := dev.(gfx.BufferReader).ReadBuffer(s.r.plumes.pool, uint64(v.at.first)*4, out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := read()
	if len(bytes.Trim(before, "\x00")) == 0 {
		t.Fatal("empty volume")
	}
	other := s.volume(block(t, 1, gfx.VolumePoint{Density: 1}))
	if err := s.r.UpdateVolume(other, block(t, 18, gfx.VolumePoint{Density: 1})); err != nil { // 17 MB
		t.Fatal(err)
	}
	if s.r.plumes.words <= firstPlumePool/4 || !bytes.Equal(before, read()) {
		t.Fatal("the pool lost a volume", s.r.plumes.words)
	}
	if _, err := s.r.CreateVolume(block(t, 24, gfx.VolumePoint{Density: 1})); err == nil || !strings.Contains(err.Error(), "VolumeMemory") {
		t.Fatal(err)
	}
	if err := errors.Join(s.r.DestroyVolume(small), s.r.DestroyVolume(other)); err != nil {
		t.Fatal(err)
	}
	if len(s.r.plumes.free) != 1 || s.r.plumes.free[0].words != s.r.plumes.words {
		t.Fatal("leaked", s.r.plumes.free)
	}
	if err := s.r.DestroyVolume(other); !errors.Is(err, gfx.ErrInvalidHandle) {
		t.Fatal(err)
	}
	s.p.Volumes = []gfx.Volume{{Volume: other, Transform: mgl32.Ident4()}}
	s.draw() // a stale volume is left out
}

func TestVulkanSmokeVolumes(t *testing.T) {
	s := volumeStage(t, Config{AntiAliasing: AAOff})
	dev := s.r.dev
	s.r.dev = readableStorage{dev}
	defer func() { s.r.dev = dev }()
	const n = 33
	step := func(x float32) SmokeStep {
		return SmokeStep{Min: mgl32.Vec3{x - 1.5, -1.5, -7}, Width: 3, Seconds: 1. / 30, Sources: []SmokeSource{{Position: mgl32.Vec3{x, -.9, -5.5}, Radius: .4, Heat: 20, Density: 9, Updraft: 5}}}
	}
	var smoke [3]*Smoke
	for i := range smoke {
		var err error
		if smoke[i], err = s.r.NewSmoke(SmokeConfig{Grid: n}); err != nil {
			t.Fatal(err)
		}
	}
	read := func(k *Smoke) ([]byte, float64, float64) {
		v, _ := s.r.plumes.volumes.Get(volumeHandle(k.id))
		out := make([]byte, n*n*n*4)
		if err := dev.(gfx.BufferReader).ReadBuffer(s.r.plumes.pool, uint64(v.at.first+64)*4, out); err != nil {
			t.Fatal(err)
		}
		var mass, high float64
		for i := range n * n * n {
			d := float64(uint32(out[4*i]) | uint32(out[4*i+1])<<8)
			mass += d
			high += d * float64(i/n%n)
		}
		return out, mass, high / max(mass, 1)
	}
	if err := smoke[0].Step(SmokeStep{Width: 3}); err == nil {
		t.Fatal("accepted a step of no time")
	}
	run := func(k *Smoke, x float32, steps int) {
		for range steps {
			if err := k.Step(step(x)); err != nil {
				t.Fatal(err)
			}
		}
	}
	run(smoke[0], -1, 10)
	_, early, low := read(smoke[0])
	run(smoke[0], -1, 30)
	run(smoke[1], 1, 40)
	a, mass, high := read(smoke[0])
	b, _, _ := read(smoke[1])
	if c, none, _ := read(smoke[2]); none != 0 || len(c) == 0 {
		t.Fatal("smoke in a field that has not run")
	}
	if early <= 0 || mass <= early || high < low+3 {
		t.Fatal("smoke does not rise", early, mass, low, high)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("the same steps gave different smoke")
	}
	// Both show, the one that has not run does not.
	for _, k := range smoke {
		k.Append(s.p)
	}
	if len(s.p.Volumes) != 2 {
		t.Fatal(len(s.p.Volumes))
	}
	px := s.settle(1)
	bright := func(x float32) float32 {
		c := s.p.Views[0].Proj.Mul4x1(mgl32.Vec4{x, -.7, -5.5, 1})
		return around(px, int((.5-.5*c[1]/c[3])*64)*64+int((.5+.5*c[0]/c[3])*64), 64, 1)[0]
	}
	if l, r := bright(-1), bright(1); l < .5 || r < .5 || bright(0) > .5*l {
		t.Fatal("two fires do not show", l, bright(0), r)
	}
	// Smoke leaves a box without sources.
	calm := step(-1)
	calm.Sources = nil
	for range 240 {
		if err := smoke[0].Step(calm); err != nil {
			t.Fatal(err)
		}
	}
	if _, left, _ := read(smoke[0]); left > .1*mass {
		t.Fatal("smoke does not clear", left, mass)
	}
	s.p.Volumes = nil
	for _, k := range smoke {
		if err := k.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if s.r.plumes.simulated != 0 || s.r.plumes.volumes.Len() != 0 {
		t.Fatal("leaked smoke")
	}
	if err := smoke[0].Step(step(0)); !errors.Is(err, gfx.ErrClosed) {
		t.Fatal(err)
	}
}

// A mirror shows the volume that floats in front of it, behind the camera.
func TestVulkanVolumeInMirror(t *testing.T) {
	s := volumeStage(t, Config{AntiAliasing: AAOff})
	s.p.Environment.Intensity = .00001
	s.p.Portals = []gfx.Portal{{Transform: mgl32.Translate3D(0, 0, -3), Size: mgl32.Vec2{4, 4}}}
	fire := s.volume(block(t, 2, gfx.VolumePoint{Emission: 1}))
	put := func(z float32) []gfx.Volume {
		return []gfx.Volume{{Volume: fire, Transform: mgl32.Translate3D(0, 0, z), Emission: mgl32.Vec3{2, 0, 0}}}
	}
	dark := s.settle(3)[32*64+32]
	s.p.Volumes = put(3)
	if got := s.settle(3)[32*64+32]; got[0] < dark[0]+.5 {
		t.Fatal("not in the mirror", dark, got)
	}
	s.p.Volumes = put(-6)
	if got := s.settle(3)[32*64+32]; got[0] > dark[0]+.05 {
		t.Fatal("shows from behind the mirror", dark, got)
	}
}

// The camera looks through the centre of a uniform slab. A short-range
// lamp can only reach this ray by scattering in the slab a second time.
func TestVulkanVolumeMultipleScattering(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	for _, enabled := range []bool{false, true} {
		s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, VolumeMultipleScattering: enabled})
		s.looksDown(5)
		s.p.Environment.Intensity = .00001
		s.p.Environment.Exposure = 1
		s.p.Sun = gfx.DirectionalLight{}
		s.put(shapes.CubeMesh(), matte(.01), mgl32.Vec3{2, 0, 0}, mgl32.Vec3{.04, 2, 2})
		smoke := s.volume(block(t, 2, gfx.VolumePoint{Density: 1}))
		s.p.Volumes = []gfx.Volume{{Volume: smoke, Transform: mgl32.Ident4(), Density: 2}}
		s.p.Lights = []gfx.Light{{Position: mgl32.Vec3{.8, 0, 0}, Color: mgl32.Vec3{0, 1, 0}, Intensity: 4, Range: .48}}
		read := func(albedo, wall float32) float32 {
			s.p.Instances[0].Transform[12] = wall
			s.p.Volumes[0].Albedo = mgl32.Vec3{1, albedo, 1}
			c := s.settle(2)[32*64+32]
			return c[1] - c[0]
		}
		lit, half := read(1, 2), read(.5, 2)
		blocked, again := read(1, .22), read(1, 2)
		s.p.Lights = nil
		off := read(1, 2)
		t.Logf("second scatter %v green %.5f half %.5f blocked %.5f restored %.5f off %.5f", enabled, lit, half, blocked, again, off)
		if enabled {
			if lit < .005 || !within(half, .25*lit, .02*lit) || !within(again, lit, .02*lit) {
				t.Error("second scatter failed albedo or moving wall check")
			}
		} else if lit > .001 || half > .001 {
			t.Error("light outside its range")
		}
		if mgl32.Abs(blocked) > .001 || mgl32.Abs(off) > .001 {
			t.Error("blocked or stale light", blocked, off)
		}
		// An emissive volume also reaches the camera by a direct scatter.
		// That part is linear in the green albedo, the bounce is quadratic.
		fire := gfx.Volume{Volume: s.volume(block(t, 1, gfx.VolumePoint{Emission: 1})),
			Transform: mgl32.Translate3D(.85, 0, 0).Mul4(mgl32.Scale3D(.12, .12, .12)), Emission: mgl32.Vec3{0, 200, 0}}
		s.p.Volumes = append(s.p.Volumes, fire)
		fullFire, halfFire := read(1, 2), read(.5, 2)
		t.Logf("second scatter %v fire %.5f half %.5f", enabled, fullFire, halfFire)
		if fullFire < .001 || enabled && fullFire < 2.05*halfFire || !enabled && !within(fullFire, 2*halfFire, .01*fullFire) {
			t.Error("fire scattering did not track albedo")
		}
	}
}

func TestVulkanVolumeLampShadow(t *testing.T) {
	for _, paged := range []bool{false, true} {
		s := volumeStage(t, Config{AntiAliasing: AAOff, VirtualShadows: paged})
		s.looksDown(8)
		s.p.Environment.Intensity = .00001
		s.p.Sun = gfx.DirectionalLight{}
		s.put(shapes.CubeMesh(), matte(.01), mgl32.Vec3{0, -.5, 0}, mgl32.Vec3{20, .5, 20})
		s.put(shapes.CubeMesh(), matte(.01), mgl32.Vec3{1.3, 1, 0}, mgl32.Vec3{.1, 2, 2})
		smoke := s.volume(block(t, 2, gfx.VolumePoint{Density: 1}))
		s.p.Volumes = []gfx.Volume{{Volume: smoke, Transform: mgl32.Translate3D(0, 1, 0).Mul4(mgl32.Scale3D(.6, .6, .6)), Density: 2}}
		s.p.Lights = []gfx.Light{{Position: mgl32.Vec3{2.5, 1, 0}, Color: mgl32.Vec3{0, 1, 0}, Intensity: 30, Range: 8, Shadows: true}}
		read := func(x float32) float32 {
			s.p.Instances[1].Transform[12] = x
			px := around(s.settle(2), s.floorPixel(0, 0), s.w, 1)
			return px[1]
		}
		lit, blocked, again := read(6), read(1.3), read(6)
		t.Logf("paged %v smoke %.4f covered %.4f restored %.4f", paged, lit, blocked, again)
		if !(min(lit, again) > blocked+.03) {
			t.Error("volume lamp passed through wall")
		}
	}
}

func TestVulkanFireOnSolids(t *testing.T) {
	s := volumeStage(t, Config{AntiAliasing: AAOff})
	s.looksDown(8)
	s.p.Environment.Intensity = .00001
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, -.5, 0}, mgl32.Vec3{20, .5, 20})
	fire := s.volume(block(t, 2, gfx.VolumePoint{Emission: 1}))
	read := func(x, power float32) float32 {
		s.p.Volumes = []gfx.Volume{{Volume: fire, Transform: mgl32.Translate3D(x, 1, 0).Mul4(mgl32.Scale3D(.5, .5, .5)), Emission: mgl32.Vec3{power, 0, 0}}}
		c := around(s.settle(2), s.floorPixel(-.5, 0), s.w, 1)
		return c[0] - c[1]
	}
	dark, dim, bright, away, off := read(-1.6, 0), read(-1.6, 8), read(-1.6, 32), read(2, 32), read(-1.6, 0)
	t.Logf("floor red %.4f dim %.4f bright %.4f moved %.4f off %.4f", dark, dim, bright, away, off)
	if dark > .001 || dim < .005 || bright < dim*3.5 || away > bright*.4 || off > .001 || len(s.p.Lights) != 0 {
		t.Fatal("floor did not track fire")
	}
}

// Two narrow jets straddle a post in front of a matte wall. Measure
// outside the volume silhouettes so only the wall lighting contributes.
func TestVulkanFireSeparated(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 96, 96, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	s.look(mgl32.Vec3{0, 0, 8}, mgl32.Vec3{})
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.8, 1, .05)
	s.p.Environment.Intensity = .00001
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, 0, -.1}, mgl32.Vec3{10, 10, .1})
	s.put(shapes.CubeMesh(), matte(.1), mgl32.Vec3{0, 0, .4}, mgl32.Vec3{.08, .3, .2})
	data, err := gfx.NewVolumeData("twin jets", [3]uint32{4, 1, 1}, mgl32.Vec3{-2, -.2, -.1}, mgl32.Vec3{2, .2, .1},
		func(b [3]uint32, p *[gfx.VolumeBrickPoints]gfx.VolumePoint) bool {
			for i := range p {
				x := int(b[0])*8 + i%9
				if x >= 1 && x <= 7 || x >= 25 && x <= 31 {
					p[i].Emission = 1
				}
			}
			return true
		})
	if err != nil {
		t.Fatal(err)
	}
	fire := s.volume(data)
	read := func(dx, power float32) (out [3]float32) {
		s.p.Volumes = []gfx.Volume{{Volume: fire, Transform: mgl32.Translate3D(dx, 0, .65), Emission: mgl32.Vec3{100 * power, 0, 0}}}
		img := s.settle(3)
		for i, x := range []float32{-1.5, 0, 1.5} {
			clip := s.p.Views[0].Proj.Mul4x1(mgl32.Vec4{x + dx, .5, -8, 1})
			at := int(48*(1-clip[1]/clip[3]))*s.w + int(48*(1+clip[0]/clip[3]))
			c := around(img, at, s.w, 1)
			out[i] = c[0] - c[1]
		}
		return
	}
	full, half, moved, off := read(0, 1), read(0, .5), read(.55, 1), read(0, 0)
	t.Log("wall pools left/gap/right full, half, moved, off", full, half, moved, off)
	for _, v := range [][3]float32{full, moved} {
		if min(v[0], v[2]) < .02 || v[1] > .4*min(v[0], v[2]) {
			t.Fatal("fire collapsed into the post")
		}
	}
	for _, i := range []int{0, 2} {
		if mgl32.Abs(2*half[i]/full[i]-1) > .03 || mgl32.Abs(off[i]) > .001 {
			t.Fatal("lost energy or stale light", i)
		}
	}
}

func TestVulkanFireRailing(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 160, 160, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	s.looksDown(4)
	s.p.Environment.Intensity = .00001
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, -.5, 0}, mgl32.Vec3{20, .5, 20})
	src := mgl32.Vec3{-1.6, 1, 0}
	fire := s.volume(block(t, 2, gfx.VolumePoint{Emission: 1}))
	s.p.Volumes = []gfx.Volume{{Volume: fire, Transform: mgl32.Translate3D(src.Elem()).Mul4(mgl32.Scale3D(.5, .5, .5)), Emission: mgl32.Vec3{32, 0, 0}}}
	open := s.settle(3)
	// A dark rail surrounded by a narrow uniform sleeve of smoke.
	// Exact transmittance follows from the length of the clipped segment.
	rail := mgl32.Vec3{.014, .43, .021}
	haze := mgl32.Vec3{.055, .4, .065}
	const density = 17
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{}, rail)
	smoke := s.volume(block(t, 2, gfx.VolumePoint{Density: 1}))
	s.p.Volumes = append(s.p.Volumes, gfx.Volume{Volume: smoke, Density: density})
	pitch := 2 * float32(4) / s.p.Views[0].Proj[5] / float32(s.w)
	prev := make([]float64, len(open))
	var sum, step float64
	samples := 0
	for frame := range 12 {
		at := mgl32.Vec3{-.78, .5, float32(frame)*.007 - .04}
		s.p.Instances[1].Transform = mgl32.Translate3D(at.Elem()).Mul4(mgl32.Scale3D(rail.Elem()))
		s.p.Volumes[1].Transform = mgl32.Translate3D(at.Elem()).Mul4(mgl32.Scale3D(haze.Elem()))
		img := s.settle(1)
		for y := 60; y < 100; y++ {
			for x := 75; x < 96; x++ {
				i := y*s.w + x
				d := mgl32.Vec3{(float32(x) - 79.5) * pitch, 0, (float32(y) - 79.5) * pitch}.Sub(src)
				span := func(half mgl32.Vec3) float32 {
					lo, hi := float32(0), float32(1)
					for k := range d {
						a, b := (at[k]-half[k]-src[k])/d[k], (at[k]+half[k]-src[k])/d[k]
						lo, hi = max(lo, min(a, b)), min(hi, max(a, b))
					}
					return max(0, hi-lo) * d.Len()
				}
				want := math.Exp(-density * float64(span(haze)))
				if span(rail) > 0 {
					want = 0
				}
				got := float64((img[i][0] - img[i][1]) / (open[i][0] - open[i][1]))
				delta := got - want
				sum += delta * delta
				if frame > 0 {
					step += (delta - prev[i]) * (delta - prev[i])
				}
				prev[i] = delta
				samples++
			}
		}
	}
	rms, temporal := math.Sqrt(sum/float64(samples)), math.Sqrt(step/float64(samples))
	t.Logf("fire visibility %d samples, %d bytes per source, edge RMS %.5f, temporal %.5f", samples, fireRows*16, rms, temporal)
	if !(rms < .185 && temporal < .148) || fireRows*16 > 32768 {
		t.Fatal("blurred or unstable fire visibility")
	}
}

func TestVulkanFireVisibility(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	s.looksDown(8)
	s.p.Environment.Intensity = .00001
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, -.5, 0}, mgl32.Vec3{20, .5, 20})
	fire := s.volume(block(t, 2, gfx.VolumePoint{Emission: 1}))
	s.p.Volumes = []gfx.Volume{{Volume: fire, Transform: mgl32.Translate3D(-1.6, 1, 0).Mul4(mgl32.Scale3D(.5, .5, .5)), Emission: mgl32.Vec3{32, 0, 0}}}
	read := func() float32 {
		c := around(s.settle(3), s.floorPixel(-.5, 0), s.w, 1)
		return c[0] - c[1]
	}
	lit := read()
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{-1.06, .5, 0}, mgl32.Vec3{.09, .45, .8})
	blocked := read()
	s.p.Instances[1].Transform[14] = 2
	clear := read()
	smoke := s.volume(block(t, 2, gfx.VolumePoint{Density: 1}))
	s.p.Volumes = append(s.p.Volumes, gfx.Volume{Volume: smoke, Density: 12, Transform: mgl32.Translate3D(-1.06, .5, 0).Mul4(mgl32.Scale3D(.24, .5, .7))})
	dim := read()
	s.p.Volumes[1].Transform[14] = 2
	moved := read()
	t.Log("lit, blocked, clear, smoke, moved", lit, blocked, clear, dim, moved)
	if lit < .05 || blocked > lit*.1 || clear < lit*.95 || dim > lit*.6 || moved < lit*.95 {
		t.Fatal("fire shadow did not follow the blocker")
	}
}

// A frame that draws nothing, as in a minimised window, does not lose the
// light of a volume that is new or lit anew in it.
func TestVulkanVolumeSkippedFrame(t *testing.T) {
	picture := func(skip, fresh bool) mgl32.Vec3 {
		s := volumeStage(t, Config{AntiAliasing: AAOff})
		s.p.Environment.Intensity = .00001
		volumes := []gfx.Volume{{Volume: s.volume(block(t, 3, gfx.VolumePoint{Density: 2})), Albedo: mgl32.Vec3{1, 1, 1}, Transform: mgl32.Translate3D(0, 0, -5)}}
		s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, 0, 1}, Color: mgl32.Vec3{3, 3, 3}}
		if !fresh {
			s.p.Volumes = volumes
		}
		s.settle(3)
		s.p.Volumes = volumes
		s.p.Sun.Direction = mgl32.Vec3{0, 0, -1}
		if skip {
			w := s.p.Views[0].Width
			s.p.Views[0].Width = 0
			if err := s.r.Render(s.p); err != nil {
				t.Fatal(err)
			}
			s.p.Views[0].Width = w
		}
		return s.settle(3)[32*64+32]
	}
	for _, fresh := range []bool{false, true} {
		want, got := picture(false, fresh), picture(true, fresh)
		if want[0] < .3 || !within(got[0], want[0], .005) {
			t.Errorf("new volume %v: after a skipped frame it shows %v, want %v", fresh, got, want)
		}
	}
}

func TestVulkanSmokeThroughGlass(t *testing.T) {
	s := volumeStage(t, Config{AntiAliasing: AAOff})
	white := mgl32.Vec4{1, 1, 1, 1}
	wall := gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(white), Color: white, Transform: mgl32.Translate3D(0, 0, -12).Mul4(mgl32.Scale3D(30, 30, .1))}
	glass := gfx.Instance{Mesh: s.mesh(shapes.QuadMesh()), Material: s.surface(gfx.MaterialParams{BaseColor: white, GlassIOR: 1.5, Thickness: .1}), Color: white, Transform: mgl32.Translate3D(0, 0, -5).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)).Mul4(mgl32.Scale3D(4, 1, 4))}
	s.p.Instances = []gfx.Instance{wall, glass}
	id := s.volume(block(t, 3, gfx.VolumePoint{Density: .5}))
	clear := s.settle(3)[32*64+32][0]
	for _, z := range []float32{-8, -2} {
		s.p.Volumes = []gfx.Volume{{Volume: id, Albedo: mgl32.Vec3{1e-6, 1e-6, 1e-6}, Transform: mgl32.Translate3D(0, 0, z)}}
		red := s.settle(3)[32*64+32][0]
		copies := 0
		for _, pass := range s.r.cmds.Passes {
			if pass.Label == "refraction" {
				copies++
			}
		}
		t.Logf("smoke z=%g, copies=%d, red=%g (clear %g)", z, copies, red, clear)
		want := 1
		if z < -5 {
			want = 2
		}
		if copies != want || red >= .6*clear || red <= .2*clear {
			t.Error("wrong smoke transmission")
		}
	}
}
