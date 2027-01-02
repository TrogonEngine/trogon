package render

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestHalfBits(t *testing.T) {
	for _, x := range []float32{0, 1, -1, .5, .33325195, -.0001, 6e-8, 1.9990234, 65504} {
		if got := halfFloat(halfBits(x)); mgl32.Abs(got-x) > mgl32.Abs(x)*.0005+3e-8 {
			t.Errorf("%v becomes %v", x, got)
		}
	}
}

// grassWalk moves a body along X at a metre a second, for a time, and lets
// the plants swing for the rest. It returns how they lean at a place.
func grassWalk(t *testing.T, rate, walk, total float64) (*Renderer, *gfx.FramePacket, func(x, z float64) mgl32.Vec2) {
	t.Helper()
	r, dev := newRenderer(t, null.Config{}, Config{GrassGrid: 128})
	t.Cleanup(func() { closeAll(t, r, dev) })
	p := &gfx.FramePacket{Grass: gfx.GrassField{Size: 12.8}}
	for k := 0; float64(k)/rate <= total+1e-9; k++ {
		at := float64(k) / rate
		p.Grass.Seconds = at
		p.GrassPushers = p.GrassPushers[:0]
		if at <= walk+1e-9 {
			p.GrassPushers = append(p.GrassPushers, gfx.GrassPusher{ID: 1, At: mgl32.Vec3{float32(at) - 1, 0, 0}, Radius: .3})
		}
		if err := r.grass.prepare(r, p); err != nil {
			t.Fatal(err)
		}
	}
	return r, p, func(x, z float64) mgl32.Vec2 {
		g := &r.grass
		n := int64(g.side)
		cx, cz := int64(math.Floor((x+g.origin[0])/g.cell())), int64(math.Floor((z+g.origin[2])/g.cell()))
		if cx < g.first[0] || cz < g.first[1] || cx >= g.first[0]+n || cz >= g.first[1]+n {
			return mgl32.Vec2{}
		}
		return g.cells[(cz&(n-1))*n+cx&(n-1)].lean
	}
}

func TestGrassSpringsBack(t *testing.T) {
	_, _, lean := grassWalk(t, 60, 1, 1)
	if a, b := lean(0, .25), lean(0, -.25); a[1] < .4 || b[1] > -.4 {
		t.Errorf("beside the body the plants lean %v and %v", a, b)
	}
	if a := lean(.25, 0); a[0] < .4 {
		t.Errorf("before the body the plants lean %v", a)
	}
	if a := lean(0, .7); a != (mgl32.Vec2{}) {
		t.Errorf("far from the body the plants lean %v", a)
	}
	// They come back past the resting place, and stop in the end.
	_, _, soon := grassWalk(t, 60, 1, 1.25)
	if a, b := lean(0, .25)[1], soon(0, .25)[1]; b > a-.05 {
		t.Errorf("a quarter of a second later the lean is still %v, from %v", b, a)
	}
	r, p, late := grassWalk(t, 60, 1, 20)
	if len(r.grass.active) != 0 || late(0, .25) != (mgl32.Vec2{}) {
		t.Errorf("after 19 seconds %d places still move", len(r.grass.active))
	}
	var f gpuFrame
	r.grass.fill(&f)
	if p.Grass.Seconds += .1; r.grass.prepare(r, p) != nil || r.grass.moved || f.GrassInfo[2] != 0 {
		t.Error("a field at rest still costs something")
	}
}

func TestGrassFrameRate(t *testing.T) {
	_, _, a := grassWalk(t, 120, 1, 1.5)
	_, _, b := grassWalk(t, 10, 1, 1.5)
	var worst float32
	for x := -1.2; x < .5; x += .1 {
		for z := -.45; z < .5; z += .1 {
			worst = max(worst, a(x, z).Sub(b(x, z)).Len())
		}
	}
	if worst > .22 {
		t.Errorf("at 10 and 120 frames a second the plants lean differently by %v", worst)
	}
}

// The map stays in the world when the camera and the origin move.
func TestGrassFollows(t *testing.T) {
	r, p, lean := grassWalk(t, 60, 1, 1)
	want := lean(0, .25)
	p.Grass.Origin, p.Grass.Center = [3]float64{1000, 0, -500}, mgl32.Vec3{-996, 0, 502}
	if err := r.grass.prepare(r, p); err != nil {
		t.Fatal(err)
	}
	if got := lean(-1000, 500.25); got.Sub(want).Len() > .1 {
		t.Errorf("after a move the plants lean %v, want %v", got, want)
	}
	var f gpuFrame
	r.grass.fill(&f)
	if d := f.GrassArea.Vec2().Sub(f.GrassPrior.Vec2()); d.Sub(mgl32.Vec2{-1000, 500}).Len() > .01 {
		t.Errorf("the last frame's origin was %v away", d)
	}
	p.Grass.Center = mgl32.Vec3{-950, 0, 500}
	if err := r.grass.prepare(r, p); err != nil || len(r.grass.active) != 0 {
		t.Errorf("%d places outside the square are kept, %v", len(r.grass.active), err)
	}
	p.Grass.Damping = 2
	if r.grass.prepare(r, p) == nil {
		t.Error("a wrong damping is accepted")
	}
}

// A shadow is drawn again when its plant stands up, whatever let it go.
func TestGrassTouchesWhatStandsAgain(t *testing.T) {
	blade := &mesh{center: mgl32.Vec3{0, .25, 0}, radius: .3}
	for name, change := range map[string]func(*gfx.FramePacket){
		"rewind": func(p *gfx.FramePacket) { p.Grass.Seconds = 0 },
		"size":   func(p *gfx.FramePacket) { p.Grass.Size = 25.6 },
		"away":   func(p *gfx.FramePacket) { p.Grass.Center[0] = 50 },
		"off":    func(p *gfx.FramePacket) { p.Grass.Size = 0 },
		"origin": func(p *gfx.FramePacket) { p.Grass.Seconds, p.Grass.Origin = 0, [3]float64{100, 0, 0} },
	} {
		r, dev := newRenderer(t, null.Config{}, Config{GrassGrid: 128})
		p := &gfx.FramePacket{Grass: gfx.GrassField{Size: 12.8, Seconds: 5}, GrassPushers: []gfx.GrassPusher{{ID: 1, Radius: .3}}}
		if err := r.grass.prepare(r, p); err != nil {
			t.Fatal(err)
		}
		p.GrassPushers = nil
		change(p)
		if err := r.grass.prepare(r, p); err != nil {
			t.Fatal(err)
		}
		at := mgl32.Translate3D(-float32(p.Grass.Origin[0]), 0, 0)
		if !r.grass.moved || !r.grass.touches(&at, blade) {
			t.Errorf("%s: the plants moved %v, near the blade %v", name, r.grass.moved, r.grass.touches(&at, blade))
		}
		if err := r.grass.prepare(r, p); err != nil {
			t.Fatal(err)
		}
		if r.grass.moved {
			t.Errorf("%s: the plants still move", name)
		}
		closeAll(t, r, dev)
	}
}

// bladeMesh is an upright strip, half a metre tall.
func bladeMesh() *gfx.MeshData {
	m := &gfx.MeshData{Label: "blade", Format: gfx.MeshPosNormalUVTangent}
	for i := range 11 {
		y := float32(i) * .05
		m.Vertices = append(m.Vertices, -.05, y, 0, 0, 0, 1, 0, y*2, 1, 0, 0, 1, .05, y, 0, 0, 0, 1, 1, y*2, 1, 0, 0, 1)
		if i > 0 {
			a := uint32(2 * i)
			m.Indices = append(m.Indices, a-2, a-1, a+1, a-2, a+1, a)
		}
	}
	return m
}

func TestGrassReturn(t *testing.T) {
	a, pa, always := grassWalk(t, 60, 1, 1)
	b, pb, back := grassWalk(t, 60, 1, 1)
	pa.GrassPushers, pb.GrassPushers = nil, nil
	for i := 1; i <= 120; i++ {
		pa.Grass.Seconds = 1 + float64(i)/60
		pb.Grass = pa.Grass
		pb.Grass.Origin = [3]float64{1000, 20, -500}
		pb.Grass.Center = mgl32.Vec3{-950, -20, 500}
		if i%24 == 0 {
			pb.Grass.Center[0] = -1000
		}
		if err := a.grass.prepare(a, pa); err != nil {
			t.Fatal(err)
		}
		if err := b.grass.prepare(b, pb); err != nil {
			t.Fatal(err)
		}
		if i%24 != 0 {
			if len(b.grass.active) != 0 || len(b.grass.outside) == 0 {
				t.Fatal("unexpected offscreen footprint")
			}
			continue
		}
		want, got := always(0, .25), back(-1000, 500.25)
		t.Logf("after %.1fs reference %.5f recovered %.5f", float64(i)/60, want[1], got[1])
		if got != want || len(a.grass.active) != len(b.grass.active) || len(b.grass.outside) != 0 {
			t.Fatal("residual mismatch")
		}
		for _, j := range a.grass.active {
			if a.grass.cells[j] != b.grass.cells[j] {
				t.Fatal("velocity or contact changed")
			}
		}
	}
	pb.Grass.Center[0] += 50
	if err := b.grass.prepare(b, pb); err != nil {
		t.Fatal(err)
	}
	pb.Grass.Seconds = 0
	if err := b.grass.prepare(b, pb); err != nil || len(b.grass.outside) > 0 {
		t.Fatal("cached future after rewind", err)
	}
}

// A blade bends to the side in the picture and in the shadow map, and the
// velocity says so.
func TestGrassIsDrawn(t *testing.T) {
	sideBySide(t)
	const w, h = 128, 128
	s := newStage(t, w, h, Config{AntiAliasing: AATemporal, DisableRayTracing: true, GrassGrid: 64})
	mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "blade", DoubleSided: true, Wind: gfx.WindBend{Push: 3}, Features: []string{"UNLIT"},
		Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	floor, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "floor", Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{.2, .2, .2, 1}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, -1}, Color: mgl32.Vec3{2, 2, 2}, Shadows: true, ShadowDistance: 10}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(bladeMesh()), Material: mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Ident4(), MotionID: 1},
		{Mesh: s.mesh(sheetMesh(4, 4, 4, 4)), Material: floor, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Ident4(), MotionID: 2}}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, .8, 1.3}, mgl32.Vec3{0, .1, 0}, mgl32.Vec3{0, 1, 0})
	count := func(px []uint8, from, to int, test func(v uint8) bool) (n int) {
		for y := 36; y < h; y++ { // below the horizon
			for x := from; x < to; x++ {
				if test(px[4*(y*w+x)]) {
					n++
				}
			}
		}
		return n
	}
	before := append([]uint8(nil), s.draw().Pix...)
	floorLight := before[4*(100*w+20)]
	bright, dark := func(v uint8) bool { return v > 222 }, func(v uint8) bool { return v+12 < floorLight }
	if l, r := count(before, 0, w/2, bright), count(before, w/2, w, bright); l < 40 || mgl32.Abs(float32(l-r)) > 20 {
		t.Fatalf("the upright blade has %d and %d pixels", l, r)
	}
	step := func(x float32, seconds float64) []uint8 {
		s.p.Frame++
		s.p.Grass = gfx.GrassField{Size: 8, Seconds: seconds}
		s.p.GrassPushers = []gfx.GrassPusher{{ID: 1, At: mgl32.Vec3{x, 0, 0}, Radius: .2}}
		return append([]uint8(nil), s.draw().Pix...)
	}
	step(-.6, 0)
	bent := step(-.2, .2)
	if l, r := count(bent, 0, w/2, bright), count(bent, w/2+4, w, bright); r < 2*l || r < 40 {
		t.Errorf("the pushed blade has %d pixels on the left and %d on the right", l, r)
	}
	if a, b := count(before, w/2+12, w, dark), count(bent, w/2+12, w, dark); b < a+6 {
		t.Errorf("the shadow does not follow: %d dark pixels, %d before", b, a)
	}

	// One more frame, without waiting for anything.
	s.p.Frame++
	s.p.Grass.Seconds, s.p.GrassPushers[0].At = .23, mgl32.Vec3{-.14, 0, 0}
	if err := s.r.Render(s.p); err != nil {
		t.Fatal(err)
	}
	velocity := make([]byte, w*h*8)
	if err := s.r.dev.ReadTextureRegion(s.r.views[0].taa.velocity, w, h, velocity); err != nil {
		t.Skip("the velocity cannot be read here: ", err)
	}
	var back float32
	for i := 0; i < len(velocity); i += 8 {
		if v := halfFloat(binary.LittleEndian.Uint16(velocity[i:])); v < back {
			back = v
		}
	}
	if back > -.005 || back < -.3 {
		t.Errorf("the blade moves right, and its way back is %v", back)
	}
}

func TestGrassBridge(t *testing.T) {
	sideBySide(t)
	const size = 128
	s := newStage(t, size, size, Config{AntiAliasing: AAOff, DisableRayTracing: true, GrassGrid: 64})
	mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "test blade", DoubleSided: true, Wind: gfx.WindBend{Push: 3}, Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(bladeMesh()), Material: mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Ident4()}}
	s.p.Sun = gfx.DirectionalLight{}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, .8, 1.3}, mgl32.Vec3{0, .1, 0}, mgl32.Vec3{0, 1, 0})
	middle := func(y float32) float32 {
		s.p.Grass = gfx.GrassField{Size: 8, Seconds: float64(s.p.Frame) * .1, Origin: [3]float64{0, 35000, 0}}
		s.p.GrassPushers = nil
		if y >= 0 {
			s.p.GrassPushers = []gfx.GrassPusher{{ID: 1, At: mgl32.Vec3{-.16, y, 0}, Radius: .22}}
		}
		s.p.Frame++
		img := s.draw()
		var total, n int
		for i := 0; i < size*size; i++ {
			if img.Pix[i*4] > 222 {
				total += i % size
				n++
			}
		}
		if n < 25 {
			t.Fatal("blade is missing")
		}
		return float32(total) / float32(n)
	}
	clear, over, ground := middle(-1), middle(5), middle(0)
	t.Logf("blade centre standing %.2f bridge %.2f contact %.2f px", clear, over, ground)
	if mgl32.Abs(clear-over) > .1 || ground-clear < 4 {
		t.Fatal("the blade should only bend on contact")
	}
}

// The kept shadow of a trodden blade goes when the time goes back.
func TestGrassShadowAfterRewind(t *testing.T) {
	s := newStage(t, 128, 128, Config{AntiAliasing: AAOff, DisableRayTracing: true, GrassGrid: 64, VirtualSunShadows: true, ShadowSize: 1024})
	needsCompute(t, s.r)
	mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "blade", DoubleSided: true, Wind: gfx.WindBend{Push: 3}, Features: []string{"UNLIT"},
		Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	floor, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "floor", Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{.2, .2, .2, 1}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, -1}, Color: mgl32.Vec3{2, 2, 2}, Shadows: true, ShadowDistance: 10}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(bladeMesh()), Material: mat, Color: white, Transform: mgl32.Ident4()},
		{Mesh: s.mesh(sheetMesh(4, 4, 4, 4)), Material: floor, Color: white, Transform: mgl32.Ident4()}}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, .8, 1.3}, mgl32.Vec3{0, .1, 0}, mgl32.Vec3{0, 1, 0})
	shot := func(seconds float64, push ...gfx.GrassPusher) []uint8 {
		s.p.Frame++
		s.p.Grass = gfx.GrassField{Size: 8, Seconds: seconds}
		s.p.GrassPushers = push
		return slices.Clone(s.draw().Pix)
	}
	differ := func(a, b []uint8) (n int) {
		for i := 0; i < len(a); i += 4 {
			if d := int(a[i]) - int(b[i]); max(d, -d) > 12 {
				n++
			}
		}
		return n
	}
	shot(5)
	before := shot(5)
	bent := shot(5.1, gfx.GrassPusher{ID: 1, At: mgl32.Vec3{-.16, 0, 0}, Radius: .22})
	shot(0)
	if pressed, after := differ(before, bent), differ(before, shot(.1)); pressed < 20 || after > 4 {
		t.Errorf("the pressed blade changes %d pixels, and after the rewind %d stay so", pressed, after)
	}
}
