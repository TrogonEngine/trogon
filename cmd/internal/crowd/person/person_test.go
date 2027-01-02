package person_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

var everyone = sync.OnceValues(person.Make)

func people(t testing.TB) *person.People {
	t.Helper()
	p, err := everyone()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// sitter is somebody to draw, who plays a script.
type sitter struct {
	preset, script string
	yaw            float32
}

// studio draws people on a floor. Each stands at its index in metres along X.
func studio(t *testing.T, file string, scripts map[string]characters.Script, eye, at mgl32.Vec3, fov float32, width, height uint32, who ...sitter) {
	t.Helper()
	dir := os.Getenv("TROGON_CROWD_OUT")
	if dir == "" {
		t.Skip("set TROGON_CROWD_OUT to a directory for the pictures")
	}
	p := people(t)
	src := assetsplugin.NewMemSource()
	for _, b := range append(shapes.Assets(), p.Assets...) {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	cfg := p.Config()
	cfg.Scripts = scripts
	app := core.NewApp(wgpu.NewPlugin(wgpu.Config{}), render.NewPlugin(render.Config{}), store.NewPlugin(),
		assetsplugin.NewPlugin(assetsplugin.Config{Source: src}), scenerender.NewPlugin(scenerender.Config{Width: width, Height: height}), presence.NewPlugin(cfg))
	if err := app.Start(); err != nil {
		if errors.Is(err, gfx.ErrNoAdapter) {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	defer app.Shutdown()
	w, err := app.CreateWorld(core.WorldConfig{Name: "studio", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := world.StoreOf(w)
	spawn := func(n byte, at world.Transform, c core.ComponentID) any {
		e, err := s.Spawn(uuid.UUID{9, n})
		if err != nil {
			t.Fatal(err)
		}
		tr, _ := s.Add(e, world.TransformComponentID)
		*tr.(*world.Transform) = at
		v, err := s.Add(e, c)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	one := mgl32.Vec3{1, 1, 1}
	cam := spawn(1, world.Transform{Position: eye, Rotation: testscene.LookRotation(eye, at), Scale: one}, gfx.CameraComponentID).(*gfx.Camera)
	cam.FovY, cam.Near, cam.Clear = mgl32.DegToRad(fov), .05, mgl32.Vec4{.45, .62, .8, 1}
	light := testscene.Sun()
	sun := spawn(2, world.Transform{Rotation: mgl32.QuatBetweenVectors(mgl32.Vec3{0, 0, -1}, mgl32.Vec3{-.45, -1, -.55}.Normalize()), Scale: one}, gfx.SunComponentID).(*gfx.Sun)
	sun.Color, sun.Ambient, sun.Shadows = light.Color, light.Ambient*2.5, true
	floor := spawn(3, world.Transform{Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{20, 1, 20}}, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
	floor.Mesh, floor.Color = uuid.UUID(shapes.MeshGUID(shapes.Floor)), mgl32.Vec4{.3, .3, .3, 1}
	for i, k := range who {
		c := spawn(byte(10+i), world.Transform{Position: mgl32.Vec3{float32(i)}, Rotation: mgl32.QuatRotate(k.yaw, mgl32.Vec3{0, 1, 0}), Scale: one}, presence.CharacterComponentID).(*presence.Character)
		c.Preset, c.Script = core.MustText(k.preset), core.MustText(k.script)
	}
	app.Clock().SetPaused(true)
	r := app.MustResource[gfx.Renderer]()
	for range 40 {
		app.Clock().RequestTicks(1)
		if err := app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	cast, _ := presence.Of(w)
	for i := range who {
		if err := cast.Err(uuid.UUID{9, byte(10 + i)}); err != nil {
			t.Error(err)
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, int(width), int(height)))
	if err := r.ReadView(0, img.Pix); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, file+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// hold is a face that does one thing.
func hold(morphs ...string) characters.Script {
	var s characters.Script
	for _, m := range morphs {
		s.Expression = append(s.Expression, characters.Track{Morph: m, Keys: []characters.Key{{Value: 1}}})
	}
	return s
}

// TestPictures makes pictures for a person to look at: everybody, and each
// shape of a face.
func TestPictures(t *testing.T) {
	scripts := map[string]characters.Script{"rest": {}}
	for _, m := range person.Morphs() {
		scripts[m] = hold(m)
	}
	var all []sitter
	for i, n := range people(t).Names() {
		all = append(all, sitter{n, "rest", float32(i%3-1) * .4})
		studio(t, "who."+n, scripts, mgl32.Vec3{.2, 1.68, .9}, mgl32.Vec3{0, 1.60, 0}, 30, 480, 480, sitter{n, "rest", 0})
	}
	studio(t, "everyone", scripts, mgl32.Vec3{3.5, 1.5, 8}, mgl32.Vec3{3.5, .95, 0}, 32, 1920, 720, all...)
	for _, m := range append([]string{"rest"}, person.Morphs()...) {
		studio(t, "face."+m, scripts, mgl32.Vec3{.18, 1.67, .70}, mgl32.Vec3{0, 1.645, 0}, 24, 700, 700, sitter{"ana", m, 0})
	}
}

// Everything in the catalog is whole: the meshes are closed enough to be
// seen, every vertex hangs on a joint, and the mouth does what its shapes
// are called.
func TestMake(t *testing.T) {
	p := people(t)
	if n := p.Names(); len(n) < 6 {
		t.Errorf("only %v", n)
	}
	parts := make([]characters.Part, len(p.Parts))
	for i, q := range p.Parts {
		parts[i] = q.Part
	}
	for _, q := range p.Presets {
		if _, err := characters.Assemble(p.Rig.Rig, parts, q.Preset); err != nil {
			t.Errorf("%s: %v", q.ID, err)
		}
	}
	mm := func(v string) float64 { return p.Opening([]characters.Weight{{Morph: v, Value: 1}}) * 1000 }
	for _, c := range []struct {
		viseme     string
		least, top float64
	}{
		{person.VisemeOpen, 20, 32}, {person.VisemeRound, 12, 22}, {person.VisemeWide, 8, 16}, {person.VisemeSmall, 4, 12},
		{person.VisemeRest, 5, 12}, {person.VisemeTeeth, 1, 7}, {person.VisemeShut, 0, .5}, {person.Blink, 0, .5}, {person.Brows, 0, .5},
	} {
		if got := mm(c.viseme); got < c.least || got > c.top {
			t.Errorf("%s opens the lips by %.1f mm, want %v to %v", c.viseme, got, c.least, c.top)
		}
	}
	again, err := person.Make()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.EqualFunc(p.Assets, again.Assets, bytes.Equal) {
		t.Error("made twice, they differ")
	}
}

// still is somebody who stands on flat ground.
func still() person.Moment {
	up := mgl32.Vec3{0, 1, 0}
	return person.Moment{Soles: [2]person.Sole{{X: person.HipSide, Normal: up, Part: .05}, {X: -person.HipSide, Normal: up, Part: .55}}}
}

// find returns where a joint is.
func find(p *person.People, pose []world.GlobalTransform, name string) world.GlobalTransform {
	return pose[slices.IndexFunc(p.Rig.Joints, func(j presence.Joint) bool { return j.Name == name })]
}

func TestPose(t *testing.T) {
	p := people(t)
	b, err := p.Poser()
	if err != nil {
		t.Fatal(err)
	}
	pose := make([]world.GlobalTransform, len(p.Rig.Joints))
	one := world.Transform{Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}
	for i, name := range p.Names() {
		m := still()
		b.Pose(pose, one, i, &m)
		for _, j := range p.Rig.Joints {
			g := find(p, pose, j.Name)
			if d := g.Position.Len(); !(d < 2) || math.Abs(float64(g.Rotation.Len()-1)) > 1e-4 {
				t.Errorf("%s: %s is at %v, turned by %v", name, j.Name, g.Position, g.Rotation)
			}
		}
		l, r := find(p, pose, "foot.l").Position, find(p, pose, "foot.r").Position
		if !l.ApproxEqualThreshold(mgl32.Vec3{person.HipSide, person.Ankle, 0}, 2e-3) || !r.ApproxEqualThreshold(mgl32.Vec3{-person.HipSide, person.Ankle, 0}, 2e-3) {
			t.Errorf("%s: the feet are at %v and %v", name, l, r)
		}
		// Hands hang beside the body, not in it.
		if h := find(p, pose, "hand.l").Position; h[0] < .19 || h[0] > .36 || h[1] > 1.02 {
			t.Errorf("%s: the left hand is at %v", name, h)
		}
	}

	// Each foot is on its own ground and turns with it, whatever the slope,
	// and the body is where the transform has it.
	away := world.Transform{Position: mgl32.Vec3{30, 4, -7}, Rotation: mgl32.QuatRotate(2, mgl32.Vec3{0, 1, 0}), Scale: mgl32.Vec3{.95, .95, .95}}
	for _, slope := range []float32{-.4, -.15, 0, .2, .4} {
		m := still()
		n := mgl32.Vec3{0, 1, -slope}.Normalize()
		m.Soles[0].Z, m.Soles[1].Z = .2, -.25
		for i := range m.Soles {
			m.Soles[i].Height, m.Soles[i].Normal = slope*m.Soles[i].Z, n
		}
		b.Pose(pose, away, 0, &m)
		for i, name := range []string{"foot.l", "foot.r"} {
			g, s := find(p, pose, name), m.Soles[i]
			sole := g.Rotation.Rotate(mgl32.Vec3{0, -person.Ankle * .95, 0}).Add(g.Position)
			want := away.Rotation.Rotate(mgl32.Vec3{s.X, s.Height, s.Z}.Mul(.95)).Add(away.Position)
			if !sole.ApproxEqualThreshold(want, 4e-3) {
				t.Errorf("slope %v: the sole of %s is %v off", slope, name, sole.Sub(want))
			}
			if up := away.Rotation.Conjugate().Rotate(g.Rotation.Rotate(mgl32.Vec3{0, 1, 0})); !up.ApproxEqualThreshold(n, 1e-3) {
				t.Errorf("slope %v: %s has its top towards %v, want %v", slope, name, up, n)
			}
		}
	}
}

// A gesture takes the hand it is made with, and a nod the head.
func TestGestures(t *testing.T) {
	p := people(t)
	b, _ := p.Poser()
	pose := make([]world.GlobalTransform, len(p.Rig.Joints))
	one := world.Transform{Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}
	for _, c := range []struct {
		gesture     int
		left, right bool // is up
	}{{person.Hail, false, true}, {person.Aside, true, false}, {person.Self, false, true}, {person.Open, true, true}} {
		m := still()
		m.Hold[c.gesture], m.Pulse = 1, 1
		b.Pose(pose, one, 0, &m)
		for hand, up := range map[string]bool{"hand.l": c.left, "hand.r": c.right} {
			if at := find(p, pose, hand).Position; at[1] > 1.1 != up {
				t.Errorf("gesture %d: %s is at %v", c.gesture, hand, at)
			}
		}
	}
	m := still()
	m.Eyes, m.Head = mgl32.Vec2{.2, 0}, mgl32.Vec2{.5, 0}
	b.Pose(pose, one, 0, &m)
	ahead := find(p, pose, "eye.l").Rotation.Rotate(mgl32.Vec3{0, 0, 1})
	if yaw := math.Atan2(float64(ahead[0]), float64(ahead[2])); math.Abs(yaw-.7) > .02 {
		t.Errorf("the eyes look %.3f to the left, want .7", yaw)
	}
	if n := testing.AllocsPerRun(100, func() { b.Pose(pose, one, 0, &m) }); n != 0 {
		t.Errorf("%v allocations for a pose", n)
	}
}

func BenchmarkPose(b *testing.B) {
	p := people(b)
	poser, err := p.Poser()
	if err != nil {
		b.Fatal(err)
	}
	pose, m := make([]world.GlobalTransform, len(p.Rig.Joints)), still()
	m.Walk = 1
	b.ReportAllocs()
	for b.Loop() {
		poser.Pose(pose, world.Transform{Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}, 0, &m)
	}
}
