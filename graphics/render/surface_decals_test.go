package render

import (
	"bytes"
	"image"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Compare with the result of editing the receiver's own material. A
// shaded overlay would replace the receiver's green albedo and emission.
func TestSurfaceDecals(t *testing.T) {
	s := newStage(t, 48, 48, Config{AntiAliasing: AAOff})
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.28, -1, .1}, Color: mgl32.Vec3{1, 1, 1}}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 10, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.45, 1, .1)
	makeMat := func(p gfx.MaterialParams) gfx.MaterialID {
		id, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: p})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	original := gfx.MaterialParams{BaseColor: mgl32.Vec4{.05, .65, .2, 1}, Metallic: .25, Roughness: .9, Emissive: mgl32.Vec3{0, .02, .02}}
	paint := gfx.MaterialParams{BaseColor: mgl32.Vec4{.8, 0, 0, 1}, Roughness: .1, Metallic: .95, Emissive: mgl32.Vec3{.15, 0, 0}}
	receiver, coat := makeMat(original), makeMat(paint)
	box := s.mesh(solid())
	floor := gfx.Instance{Mesh: box, Material: receiver, Color: white, Transform: mgl32.Translate3D(-2, -1, -2).Mul4(mgl32.Scale3D(4, 1, 4))}
	s.p.Instances = []gfx.Instance{floor}
	d := gfx.Decal{Transform: mgl32.HomogRotate3DX(-math.Pi / 2).Mul4(mgl32.Scale3D(5, 5, .2)), Color: white, Material: coat}
	d.Color[3] = .5
	before := s.draw()
	if err := s.r.SetSurfaceDecals(func(d gfx.Decal) bool { return d.Order >= 0 }); err != nil {
		t.Fatal(err)
	}
	for _, c := range []DecalChannels{DecalRoughness, DecalMetallic, DecalBaseColor, DecalEmissive, DecalMetallic | DecalRoughness} {
		if err := s.r.SetDecalChannels(func(gfx.Decal) DecalChannels { return c }); err != nil {
			t.Fatal(err)
		}
		s.p.Decals = []gfx.Decal{d}
		s.p.Instances[0].Material = receiver
		got := s.draw()
		if s.r.stats.Decals.Drawn != 1 || s.r.decals.buf != 0 {
			t.Fatal("projection drawn twice")
		}
		want := original
		if c&DecalRoughness != 0 {
			want.Roughness = (want.Roughness + paint.Roughness) * .5
		}
		if c&DecalMetallic != 0 {
			want.Metallic = (want.Metallic + paint.Metallic) * .5
		}
		if c&DecalBaseColor != 0 {
			want.BaseColor = want.BaseColor.Add(paint.BaseColor).Mul(.5)
		}
		if c&DecalEmissive != 0 {
			want.Emissive = want.Emissive.Add(paint.Emissive).Mul(.5)
		}
		s.p.Instances[0].Material = makeMat(want)
		s.p.Decals = nil
		ref := s.draw()
		if bytes.Equal(ref.Pix, before.Pix) {
			t.Fatalf("ineffective fixture for %d", c)
		}
		for i, v := range got.Pix {
			if delta := int(v) - int(ref.Pix[i]); delta > 1 || delta < -1 {
				t.Fatalf("channels %d pixel byte %d got %d want %d", c, i, v, ref.Pix[i])
			}
		}
	}
	// A normal-only decal with no base map must sample the two halves
	// of its own texture independently. Mirroring the light changes the
	// bright side while leaving emission and base color intact.
	tex, err := s.r.UploadTexture(&gfx.TextureData{Width: 2, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{{24, 128, 202, 255, 232, 128, 202, 255}}})
	if err != nil {
		t.Fatal(err)
	}
	normal, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: paint, Textures: gfx.MaterialTextures{Normal: tex}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.r.SetDecalChannels(func(gfx.Decal) DecalChannels { return DecalNormal }); err != nil {
		t.Fatal(err)
	}
	normalDecal := d
	normalDecal.Material = normal
	normalDecal.Color[3] = 1
	s.p.Decals = []gfx.Decal{normalDecal}
	s.p.Instances[0] = floor
	s.p.Sun.Direction = mgl32.Vec3{1, -1, 0}
	leftLit := s.draw()
	s.p.Sun.Direction[0] = -1
	rightLit := s.draw()
	if leftLit.NRGBAAt(8, 24).G <= leftLit.NRGBAAt(40, 24).G || rightLit.NRGBAAt(8, 24).G >= rightLit.NRGBAAt(40, 24).G {
		t.Fatalf("projected normals not lit independently: %v %v %v %v", leftLit.NRGBAAt(8, 24), leftLit.NRGBAAt(40, 24), rightLit.NRGBAAt(8, 24), rightLit.NRGBAAt(40, 24))
	}
	if err := s.r.DestroyMaterial(normal); err != nil || len(s.r.decals.surface.groups) != 0 {
		t.Fatal("stale projection", err)
	}
	if err := s.r.DestroyTexture(tex); err != nil {
		t.Fatal(err)
	}
	s.p.Sun.Direction = mgl32.Vec3{.28, -1, .1}
	// Two instances in one batch, only the first gets the restricted layer.
	floor.Transform = mgl32.Translate3D(-2, -1, -2).Mul4(mgl32.Scale3D(2, 1, 4))
	right := floor
	right.Transform[12] = 0
	right.MotionID = 1
	s.p.Instances = []gfx.Instance{floor, right}
	if err := s.r.SetDecalFilter(DecalFilter{Receiver: func(_ int, i gfx.Instance) bool { return i.MotionID == 0 }, Projector: func(d gfx.Decal) bool { return d.Order == 1 }}); err != nil {
		t.Fatal(err)
	}
	if err := s.r.SetDecalChannels(func(d gfx.Decal) DecalChannels {
		if d.Order == 1 {
			return DecalBaseColor
		}
		return DecalRoughness
	}); err != nil {
		t.Fatal(err)
	}
	s.p.Decals = []gfx.Decal{d}
	first := s.draw()
	top := d
	top.Order = 1
	s.p.Decals = []gfx.Decal{top, d}
	mixed := s.draw()
	if first.NRGBAAt(36, 24) != mixed.NRGBAAt(36, 24) || first.NRGBAAt(12, 24) == mixed.NRGBAAt(12, 24) {
		t.Fatal("receiver selection lost")
	}
	s.p.Decals[0].Material = receiver
	if err := s.r.Render(s.p); err != nil {
		t.Fatal("mixed source materials", err)
	}
	s.p.Decals = make([]gfx.Decal, MaxSurfaceDecals+1)
	for i := range s.p.Decals {
		s.p.Decals[i] = d
	}
	if err := s.r.Render(s.p); err != nil || s.r.stats.Decals.Overflow != 1 {
		t.Fatal("overflow", err, s.r.stats.Decals)
	}
	if err := s.r.SetSurfaceDecals(nil); err != nil || len(s.r.decals.surface.groups) != 0 || s.r.decals.surface.buffer != 0 {
		t.Fatal("reset", err)
	}
}

func TestSurfaceDecalLimitsAndRecovery(t *testing.T) {
	s := newStage(t, 32, 32, Config{AntiAliasing: AAOff})
	all := func(gfx.Decal) bool { return true }
	if err := s.r.SetSurfaceDecals(all); err != nil {
		t.Fatal(err)
	}
	coat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: .4}})
	if err != nil {
		t.Fatal(err)
	}
	d := gfx.Decal{Transform: mgl32.Ident4(), Color: mgl32.Vec4{1, 1, 1, 1}, Material: coat}
	for range MaxSurfaceDecals + 1 {
		s.p.Decals = append(s.p.Decals, d)
	}
	if err := s.r.prepareDecals(s.p); err != nil || s.r.stats.Decals.Overflow != 1 || s.r.decals.surface.count != MaxSurfaceDecals {
		t.Fatal("projector overflow", s.r.stats.Decals, err)
	}
	s.p.Decals = s.p.Decals[:MaxSurfaceDecals]
	s.p.Decals[0].Material = 0 // the renderer's default material
	if err := s.r.prepareDecals(s.p); err != nil {
		t.Fatal(err)
	}
	s.p.Decals[0].Region = mgl32.Vec4{.5, .5, .6, .5}
	if err := s.r.prepareDecals(s.p); err == nil {
		t.Fatal("out of bounds atlas accepted")
	}
	s.p.Decals[0] = d
	for range 3 {
		if err := s.r.SetSurfaceDecals(all); err != nil {
			t.Fatal(err)
		}
		if err := s.r.prepareDecals(s.p); err != nil || s.r.decals.surface.count != MaxSurfaceDecals || len(s.r.decals.order) != 0 {
			t.Fatal("projectors did not recover", err)
		}
		if err := s.r.SetSurfaceDecals(nil); err != nil {
			t.Fatal(err)
		}
		if err := s.r.prepareDecals(s.p); err != nil || s.r.decals.surface.count != 0 || len(s.r.decals.order) != MaxSurfaceDecals {
			t.Fatal("conventional pass did not resume", err)
		}
	}
}

func TestAnimatedGraphDecals(t *testing.T) {
	s := newStage(t, 48, 48, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 5, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	mesh := solid()
	mesh.Skin = make([]gfx.Influence, len(mesh.Vertices)/mesh.Format.Floats())
	for i := range mesh.Skin {
		mesh.Skin[i].Weights[0] = 1
	}
	mesh.Morphs = []gfx.MorphTarget{{Vertices: []uint32{0}, Position: [][3]float32{{.02, 0, 0}}}}
	pal, j := s.p.AddPalette(1)
	j[0] = mgl32.Translate3D(.02, 0, 0)
	d := defaultMaterialDesc()
	d.Surface = &gfx.SurfaceGraph{Detail: .2}
	mat, err := s.r.CreateMaterial(&d)
	if err != nil {
		t.Fatal(err)
	}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(mesh), Material: mat, Color: white, Palette: pal, Morphs: s.p.AddMorphs([]float32{.5}), Transform: mgl32.Translate3D(-2, -1, -2).Mul4(mgl32.Scale3D(4, 1, 4))}}
	if err = s.r.SetSurfaceDecals(func(gfx.Decal) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if err = s.r.SetDecalChannels(func(gfx.Decal) DecalChannels { return DecalEmissive }); err != nil {
		t.Fatal(err)
	}
	before := s.draw().NRGBAAt(24, 24)
	paint := s.surface(gfx.MaterialParams{BaseColor: white, Roughness: 1, Emissive: mgl32.Vec3{2, 0, 0}})
	s.p.Decals = []gfx.Decal{{Transform: mgl32.HomogRotate3DX(-math.Pi / 2).Mul4(mgl32.Scale3D(2, 2, .2)), Color: white, Material: paint}}
	after := s.draw().NRGBAAt(24, 24)
	if int(after.R) < int(before.R)+40 || after.G != before.G || len(s.r.decals.surface.groups) != 1 {
		t.Fatal("animated decal", before, after)
	}
	stamp := func(x float32, n int, color []byte) gfx.Decal {
		tex, err := s.r.UploadTexture(&gfx.TextureData{Width: uint32(n), Height: uint32(n), Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{bytes.Repeat(color, n*n)}})
		if err != nil {
			t.Fatal(err)
		}
		id, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Roughness: 1, Emissive: mgl32.Vec3{2, 2, 2}}, Textures: gfx.MaterialTextures{Emissive: tex}})
		if err != nil {
			t.Fatal(err)
		}
		return gfx.Decal{Transform: mgl32.Translate3D(x, 0, 0).Mul4(mgl32.HomogRotate3DX(-math.Pi / 2)).Mul4(mgl32.Scale3D(1.9, 2, .2)), Color: white, Material: id}
	}
	s.p.Decals = []gfx.Decal{stamp(-1, 16, []byte{255, 0, 0, 255}), stamp(1, 3, []byte{0, 0, 255, 255})}
	frame := s.draw()
	a, b := frame.NRGBAAt(14, 24), frame.NRGBAAt(34, 24)
	t.Logf("independent emission: %v and %v", a, b)
	if int(a.R) < int(a.B)+40 || int(b.B) < int(b.R)+40 {
		t.Fatal("tiles bled into each other")
	}
	tiles := s.r.decals.surface.sheet.maps
	j[0] = mgl32.Translate3D(.05, 0, 0)
	s.draw()
	if s.r.decals.surface.sheet.pending || tiles != s.r.decals.surface.sheet.maps {
		t.Fatal("pose change rebuilt projector maps")
	}
}

func TestSurfaceGridAndCameras(t *testing.T) {
	var u gpuSurfaceDecals
	var boxes [64]projectionBounds
	for i := range boxes {
		boxes[i] = projectionBox(mgl32.Translate3D(float32(i*8), 0, -2))
	}
	indexProjections(&u, boxes[:])
	if u.Cells[0][0]&1 == 0 || u.Cells[0][1] != 0 || u.Cells[7][1]&(1<<31) == 0 || u.Cells[7][0] != 0 {
		t.Fatal("spatial masks", u.Cells[0], u.Cells[7])
	}
	p := &gfx.FramePacket{Views: []gfx.View{{Proj: gfx.PerspectiveReverseZ(1, 1, .1), View: mgl32.Ident4()}}}
	if boxes[63].visible(p) || !boxes[0].visible(p) {
		t.Fatal("first camera")
	}
	p.Views = append(p.Views, gfx.View{View: mgl32.Translate3D(-504, 0, 0), Proj: p.Views[0].Proj})
	if !boxes[63].visible(p) {
		t.Fatal("second camera")
	}
	p.Views = p.Views[:1]
	p.Probes = []gfx.ProbePlacement{{BoxMin: mgl32.Vec3{500, -1, -3}, BoxMax: mgl32.Vec3{510, 1, 0}}}
	if !boxes[63].visible(p) || boxes[40].visible(p) {
		t.Fatal("probe box")
	}
}

// Sixty-four boxes with their own maps each reach the floor below them, and
// a camera that turns away from some of them keeps the sheet.
func TestSurfaceDecalGridPicture(t *testing.T) {
	s := newStage(t, 96, 96, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 10, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(2*float32(math.Atan(.4)), 1, .1) // 8 m on the floor
	floor := s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Roughness: 1})
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(solid()), Material: floor, Color: white, Transform: mgl32.Translate3D(-4, -1, -4).Mul4(mgl32.Scale3D(8, 1, 8))}}
	s.allSurfaceDecals()
	if err := s.r.SetDecalChannels(func(gfx.Decal) DecalChannels { return DecalEmissive }); err != nil {
		t.Fatal(err)
	}
	for i := range MaxSurfaceDecals {
		color := []byte{0, 0, 0, 255}
		color[i%3] = 255
		tex, err := s.r.UploadTexture(&gfx.TextureData{Width: 1, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{color}})
		if err != nil {
			t.Fatal(err)
		}
		m, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Roughness: 1, Emissive: mgl32.Vec3{2, 2, 2}}, Textures: gfx.MaterialTextures{Emissive: tex}})
		if err != nil {
			t.Fatal(err)
		}
		at := mgl32.Translate3D(float32(i%8)-3.5, 0, float32(i/8)-3.5)
		s.p.Decals = append(s.p.Decals, gfx.Decal{Transform: at.Mul4(mgl32.HomogRotate3DX(-math.Pi / 2)).Mul4(mgl32.Scale3D(.8, .8, .2)), Color: white, Material: m})
	}
	pic := s.draw()
	for i := range MaxSurfaceDecals {
		c := pic.NRGBAAt(i%8*12+6, i/8*12+6)
		got := [3]uint8{c.R, c.G, c.B}
		if got[i%3] < 100 || got[(i+1)%3] > 20 || got[(i+2)%3] > 20 {
			t.Fatalf("box %d shows %v", i, got)
		}
		if c := pic.NRGBAAt(i%8*12, i/8*12); c.R > 20 || c.G > 20 || c.B > 20 {
			t.Fatalf("beside box %d: %v", i, c)
		}
	}
	maps := s.r.decals.surface.sheet.maps
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{8, 10, 0}, mgl32.Vec3{8, 0, 0}, mgl32.Vec3{0, 0, -1})
	s.draw()
	if n := s.r.decals.surface.count; n == 0 || n >= MaxSurfaceDecals || s.r.decals.surface.sheet.maps != maps {
		t.Fatal("the camera rebuilt the sheet", n)
	}
}

func TestReferenceSurfaceProjection(t *testing.T) {
	if !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 33, 33, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 5, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	base := s.surface(gfx.MaterialParams{BaseColor: white, Roughness: 1, Emissive: mgl32.Vec3{0, .25, 0}})
	paint := s.surface(gfx.MaterialParams{BaseColor: white, Roughness: 1, Emissive: mgl32.Vec3{2, 0, 0}})
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(solid()), Material: base, Color: white, Transform: mgl32.Translate3D(-2, -1, -2).Mul4(mgl32.Scale3D(4, 1, 4))}}
	s.allSurfaceDecals()
	if err := s.r.SetDecalChannels(func(gfx.Decal) DecalChannels { return DecalEmissive }); err != nil {
		t.Fatal(err)
	}
	trace := func() ReferencePixel {
		s.p.Frame++
		f, err := s.r.TraceReference(t.Context(), s.p, ReferenceSettings{Centred: true, Samples: 1, Bounces: 1})
		if err != nil {
			t.Fatal(err)
		}
		return f.Pixels[16*33+16]
	}
	before := s.draw().NRGBAAt(16, 16)
	a := trace()
	s.p.Decals = []gfx.Decal{{Transform: mgl32.HomogRotate3DX(-math.Pi / 2).Mul4(mgl32.Scale3D(2, 2, .2)), Color: white, Material: paint}}
	after := s.draw().NRGBAAt(16, 16)
	b := trace()
	if err := s.r.SetDecalFilter(DecalFilter{Receiver: func(_ int, _ gfx.Instance) bool { return false }}); err != nil {
		t.Fatal(err)
	}
	excluded := trace()
	if excluded.Emission != a.Emission {
		t.Fatal("ray ignored decal receiver filter", excluded.Emission)
	}
	s.p.Decals = nil
	s.p.Instances[0].Material = paint
	c := trace()
	t.Logf("raster before/after %v %v, reference emission before/after/direct material %v %v %v", before, after, a.Emission, b.Emission, c.Emission)
	if int(after.R) < int(before.R)+40 || a.Object != 1 || b.Object != 1 || a.Emission[1] < .2 || b.Emission != c.Emission || c.Emission[0] < 1 {
		t.Fatal("check projection controls")
	}
}

// Every channel of a box looks at a ray hit like the same edit of the
// receiver's material, and so does a box with maps.
func TestReferenceSurfaceChannels(t *testing.T) {
	if !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 33, 33, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.28, -1, .1}, Color: mgl32.Vec3{1, 1, 1}}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 5, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	original := gfx.MaterialParams{BaseColor: mgl32.Vec4{.05, .65, .2, 1}, Metallic: .25, Roughness: .9, Emissive: mgl32.Vec3{0, .02, .02}}
	paint := gfx.MaterialParams{BaseColor: mgl32.Vec4{.8, 0, 0, 1}, Metallic: .95, Roughness: .1, Emissive: mgl32.Vec3{.15, 0, 0}}
	base, coat := s.surface(original), s.surface(paint)
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(solid()), Material: base, Color: white, Transform: mgl32.Translate3D(-2, -1, -2).Mul4(mgl32.Scale3D(4, 1, 4))}}
	s.allSurfaceDecals()
	d := gfx.Decal{Transform: mgl32.HomogRotate3DX(-math.Pi / 2).Mul4(mgl32.Scale3D(2, 2, .2)), Color: mgl32.Vec4{1, 1, 1, .5}, Material: coat}
	trace := func() ReferencePixel {
		s.p.Frame++
		f, err := s.r.TraceReference(t.Context(), s.p, ReferenceSettings{Centred: true, Samples: 16, Bounces: 2})
		if err != nil {
			t.Fatal(err)
		}
		return f.Pixels[16*33+16]
	}
	plain := trace()
	near := func(a, b float32) bool { return mgl32.Abs(a-b) <= .002+.01*mgl32.Abs(b) }
	for _, c := range []DecalChannels{DecalBaseColor, DecalMetallic, DecalRoughness, DecalEmissive, DecalAll &^ DecalNormal} {
		if err := s.r.SetDecalChannels(func(gfx.Decal) DecalChannels { return c }); err != nil {
			t.Fatal(err)
		}
		s.p.Decals, s.p.Instances[0].Material = []gfx.Decal{d}, base
		got := trace()
		want := original
		if c&DecalRoughness != 0 {
			want.Roughness = (want.Roughness + paint.Roughness) * .5
		}
		if c&DecalMetallic != 0 {
			want.Metallic = (want.Metallic + paint.Metallic) * .5
		}
		if c&DecalBaseColor != 0 {
			want.BaseColor = want.BaseColor.Add(paint.BaseColor).Mul(.5)
		}
		if c&DecalEmissive != 0 {
			want.Emissive = want.Emissive.Add(paint.Emissive).Mul(.5)
		}
		s.p.Decals, s.p.Instances[0].Material = nil, s.surface(want)
		ref := trace()
		for k := range 3 {
			if !near(got.Beauty()[k], ref.Beauty()[k]) || !near(got.Emission[k], ref.Emission[k]) || !near(got.Albedo[k], ref.Albedo[k]) {
				t.Fatalf("channels %d: %+v, want %+v", c, got, ref)
			}
		}
		if !near(got.Roughness, ref.Roughness) || got.Beauty() == plain.Beauty() && got.Roughness == plain.Roughness {
			t.Fatalf("channels %d: %+v, want %+v", c, got, ref)
		}
	}
	// The halves of a normal map lean towards the sun and away from it.
	tex, err := s.r.UploadTexture(&gfx.TextureData{Width: 2, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{{24, 128, 202, 255, 232, 128, 202, 255}}})
	if err != nil {
		t.Fatal(err)
	}
	normal, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: paint, Textures: gfx.MaterialTextures{Normal: tex}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.r.SetDecalChannels(func(gfx.Decal) DecalChannels { return DecalNormal }); err != nil {
		t.Fatal(err)
	}
	d.Material, d.Color[3] = normal, 1
	s.p.Instances[0].Material = base
	for _, side := range []float32{-1, 1} {
		// The left or the right half alone.
		d.Region = mgl32.Vec4{.25 + .25*side, 0, .5, 1}
		s.p.Decals = []gfx.Decal{d}
		if n := trace().Normal; n[0]*side < .5 || n[1] < .3 {
			t.Fatal("projected normal", side, n)
		}
	}
}

// A box that polishes a rough floor shows what the ray scene reflects there,
// and moving it does so without a change of the scene.
func TestSurfaceDecalReflections(t *testing.T) {
	if !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	s.p.Environment.RayTracing = true
	white := mgl32.Vec4{1, 1, 1, 1}
	s.look(mgl32.Vec3{0, 2, 4}, mgl32.Vec3{})
	floor := s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{.02, .02, .02, 1}, Roughness: 1})
	lamp := s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Roughness: 1, Emissive: mgl32.Vec3{0, 8, 0}})
	mesh := s.mesh(solid())
	s.p.Instances = []gfx.Instance{
		{Mesh: mesh, Material: floor, Color: white, Transform: mgl32.Translate3D(-4, -1, -4).Mul4(mgl32.Scale3D(8, 1, 8))},
		{Mesh: mesh, Material: lamp, Color: white, Transform: mgl32.Translate3D(-4, 0, -4).Mul4(mgl32.Scale3D(8, 6, .5))},
	}
	s.allSurfaceDecals()
	if err := s.r.SetDecalChannels(func(gfx.Decal) DecalChannels { return DecalRoughness | DecalMetallic | DecalBaseColor }); err != nil {
		t.Fatal(err)
	}
	mirror := s.surface(gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .05})
	before := s.draw().NRGBAAt(32, 32)
	d := gfx.Decal{Transform: mgl32.HomogRotate3DX(-math.Pi / 2).Mul4(mgl32.Scale3D(1, 1, .2)), Color: white, Material: mirror}
	s.p.Decals = []gfx.Decal{d}
	after := s.draw().NRGBAAt(32, 32)
	s.p.Decals = []gfx.Decal{d}
	s.p.Decals[0].Transform = mgl32.Translate3D(3, 0, 0).Mul4(d.Transform)
	moved := s.draw().NRGBAAt(32, 32)
	t.Logf("before %v, polished %v, moved away %v", before, after, moved)
	if int(after.G) < int(before.G)+60 || moved != before {
		t.Fatal("the polished floor does not mirror the wall")
	}
}

// A room capture has the decals of its room, for the receivers that the
// filter gives them to.
func TestSurfaceDecalProbe(t *testing.T) {
	s := newStage(t, 48, 48, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	white := mgl32.Vec4{1, 1, 1, 1}
	mesh := s.mesh(solid())
	dark := s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Roughness: 1})
	ball := s.surface(gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .1})
	paint := s.surface(gfx.MaterialParams{BaseColor: white, Roughness: 1, Emissive: mgl32.Vec3{4, 0, 0}})
	// The mirror is at the capture point and the painted wall behind the eye.
	s.look(mgl32.Vec3{0, 0, 3}, mgl32.Vec3{})
	s.p.Instances = []gfx.Instance{
		{Mesh: mesh, Material: dark, Color: white, Transform: mgl32.Translate3D(-6, -6, 5).Mul4(mgl32.Scale3D(6, 12, 1)), MotionID: 1},
		{Mesh: mesh, Material: dark, Color: white, Transform: mgl32.Translate3D(0, -6, 5).Mul4(mgl32.Scale3D(6, 12, 1)), MotionID: 1},
		{Mesh: mesh, Material: ball, Color: white, Transform: mgl32.Translate3D(-1, -1, -1.2).Mul4(mgl32.Scale3D(2, 2, 1))},
	}
	s.allSurfaceDecals()
	if err := s.r.SetDecalChannels(func(gfx.Decal) DecalChannels { return DecalEmissive }); err != nil {
		t.Fatal(err)
	}
	capture := func(name string) (red uint8) {
		pr, err := s.r.CreateProbe(name)
		if err != nil {
			t.Fatal(err)
		}
		s.p.Probes = []gfx.ProbePlacement{{Probe: pr, Position: mgl32.Vec3{0, 0, 1}, BoxMin: mgl32.Vec3{-6, -6, -3}, BoxMax: mgl32.Vec3{6, 6, 5.5}}}
		for range 8 {
			s.p.Frame++
			s.finish()
			if s.r.pendingProbes() == 0 {
				return s.read().NRGBAAt(24, 24).R
			}
		}
		t.Fatal("the capture stays pending")
		return 0
	}
	before := capture("plain")
	s.p.Decals = []gfx.Decal{{Transform: mgl32.Translate3D(0, 0, 5).Mul4(mgl32.HomogRotate3DY(math.Pi)).Mul4(mgl32.Scale3D(10, 10, .2)), Color: white, Material: paint}}
	after := capture("painted")
	if err := s.r.SetDecalFilter(DecalFilter{Receiver: func(_ int, in gfx.Instance) bool { return in.MotionID == 0 }}); err != nil {
		t.Fatal(err)
	}
	excluded := capture("excluded")
	t.Logf("before %d, painted %d, excluded %d", before, after, excluded)
	if int(after) < int(before)+60 || excluded != before {
		t.Fatal("the capture has the wrong decals")
	}
}

// Filtered receivers need original instance order even if all agree.
// Depth may still use the compacted camera command in every case.
func TestSurfaceDecalCameraCompaction(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("set GOD3_GFX_BACKEND=vulkan")
	}
	s := newStage(t, 48, 48, Config{AntiAliasing: AAOff, GPUInstances: true})
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.28, -1, .1}, Color: white.Vec3()}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 10, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.45, 1, .1)
	material := func(c mgl32.Vec4) gfx.MaterialID {
		id, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: c, Roughness: 1}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	floor := gfx.Instance{Mesh: s.mesh(solid()), Material: material(white), Color: white,
		Transform: mgl32.Translate3D(-2, -1, -2).Mul4(mgl32.Scale3D(2, 1, 4))}
	s.p.Instances = make([]gfx.Instance, gpuCasterMinBatch+1)
	for i := range s.p.Instances {
		s.p.Instances[i] = floor
		s.p.Instances[i].Transform[12] = 100
	}
	s.p.Instances[0] = floor
	last := &s.p.Instances[len(s.p.Instances)-1]
	last.Transform[12], last.MotionID = 0, 1
	if err := s.r.SetSurfaceDecals(func(gfx.Decal) bool { return true }); err != nil {
		t.Fatal(err)
	}
	s.p.Decals = []gfx.Decal{{Transform: mgl32.HomogRotate3DX(-math.Pi / 2).Mul4(mgl32.Scale3D(5, 5, .2)), Color: white, Material: material(mgl32.Vec4{1, 0, 0, 1})}}
	draw := func(filter DecalFilter) (*image.NRGBA, int) {
		t.Helper()
		if err := s.r.SetDecalFilter(filter); err != nil {
			t.Fatal(err)
		}
		frame := s.draw()
		if s.r.GPUInstanceStats().Candidates != uint32(len(s.p.Instances)) {
			t.Fatal("camera compaction inactive")
		}
		n := 0
		for _, c := range s.r.cmds.Cmds {
			if c.Op == gfx.OpDrawIndexedIndirect && c.ID == uint64(s.r.resident.stream.args) {
				n++
			}
		}
		return frame, n
	}
	ref, full := draw(DecalFilter{})
	yes, accepted := draw(DecalFilter{Receiver: func(int, gfx.Instance) bool { return true }})
	no, excluded := draw(DecalFilter{Receiver: func(int, gfx.Instance) bool { return false }})
	mixed, split := draw(DecalFilter{Receiver: func(_ int, i gfx.Instance) bool { return i.MotionID == 0 }})
	if full == 0 || accepted != full-1 || excluded != full-1 || split != full-1 {
		t.Fatalf("camera draws unfiltered %d, accepted %d, excluded %d, split %d", full, accepted, excluded, split)
	}
	if !bytes.Equal(yes.Pix, ref.Pix) || yes.NRGBAAt(36, 24) == no.NRGBAAt(36, 24) ||
		mixed.NRGBAAt(12, 24) != yes.NRGBAAt(12, 24) || mixed.NRGBAAt(36, 24) != no.NRGBAAt(36, 24) {
		t.Fatal("filtered draw changed receiver pixels")
	}
}
