package presence

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// skinPoint is where an instance puts a point bound to one joint, in the
// world.
func skinPoint(p *gfx.FramePacket, in gfx.Instance, joint int, v mgl32.Vec3) mgl32.Vec3 {
	return in.Transform.Mul4(p.Joints[p.Palettes[in.Palette-1].First+uint32(joint)]).Mul4x1(v.Vec4(1)).Vec3()
}

func TestSkinsReachThePacket(t *testing.T) {
	g := newTestRig(t, testConfig(t), screen)
	g.add(2, "guide", "rise")
	g.add(5, "guard", "rise")
	turn := mgl32.QuatRotate(math.Pi/2, mgl32.Vec3{0, 1, 0})
	place := getAs[*world.Transform](g, charID(2), world.TransformComponentID)
	place.Rotation, place.Scale = turn, mgl32.Vec3{2, 2, 2}
	g.tick(31)

	p := g.packet()
	if len(p.Palettes) != 2 || len(p.Instances) != 2*(4+3) {
		t.Fatalf("%d palettes and %d instances", len(p.Palettes), len(p.Instances))
	}
	body, head, hat := g.instances(2, "body"), g.instances(2, "plain"), g.instances(2, "hat")
	if len(body) != 2 || len(head) != 2 || len(hat) != 2 {
		t.Fatalf("%d, %d and %d instances", len(body), len(head), len(hat))
	}
	// The parts of one character share a palette; a rigid one has none.
	if body[0].Palette == 0 || head[1].Palette != body[0].Palette || body[1].Palette != body[0].Palette || g.instances(5, "frill")[0].Palette == body[0].Palette {
		t.Errorf("palettes %d, %d and %d", body[0].Palette, body[1].Palette, head[1].Palette)
	}
	if hat[0].Palette != 0 || hat[0].Mesh != rigid(hatMesh) {
		t.Errorf("the hat has mesh %d and palette %d", hat[0].Mesh, hat[0].Palette)
	}
	if g.r.meshes[body[0].Mesh].Label != "body" || g.r.meshes[head[0].Mesh].Label != "plain" || body[1].Submesh != 1 {
		t.Errorf("the instances have meshes %d and %d", body[0].Mesh, head[0].Mesh)
	}
	// The influences name the joints of the rig: the skin of the body binds
	// head, hips and spine, joints 3, 1 and 2.
	for v, want := range []uint16{3, 1, 2, 3} {
		influence := gfx.Influence{Joints: [4]uint16{want}, Weights: [4]float32{1}}
		if got := g.r.meshes[body[0].Mesh].Skin[v]; got != influence {
			t.Errorf("vertex %d is bound by %v, want joint %d", v, got, want)
		}
	}
	// At rest skinning moves nothing.
	for joint := range 4 {
		v := mgl32.Vec3{0.5, 1, 0.25}
		if got, want := skinPoint(p, body[0], joint, v), (mgl32.Vec3{2.5, 2, -1}); joint > 0 && !closeTo(got, want) {
			t.Errorf("at rest joint %d takes %v to %v, want %v", joint, v, got, want)
		}
	}
	// Morphs go by name to the index in each mesh, and one that a mesh does
	// not have is left out: blink is 0 in one and 4 in the other.
	weights := map[string][]gfx.MorphWeight{"plain": {{Target: 0, Weight: 0.5}, {Target: 1, Weight: 0.25}}, "frill": {{Target: 4, Weight: 0.5}}}
	for part, want := range weights {
		in := g.instances(map[string]int{"plain": 2, "frill": 5}[part], part)[0]
		got := p.Morphs[in.Morphs.First : in.Morphs.First+in.Morphs.Count]
		if len(got) != len(want) {
			t.Fatalf("%s has weights %v, want %v", part, got, want)
		}
		for i := range got {
			if got[i].Target != want[i].Target || !same(got[i].Weight, want[i].Weight) {
				t.Errorf("%s has weights %v, want %v", part, got, want)
			}
		}
	}
}

func TestJointsPoseTheSkin(t *testing.T) {
	g := newTestRig(t, testConfig(t), screen)
	g.add(2, "guide", "")
	g.tick(2)
	// The head turns a quarter to the left about its own pivot, 1.75 m up.
	joints := g.cast().Joints(charID(2), nil)
	if len(joints) != 4 || g.s.ID(joints[3]) != JointID(charID(2), "human", "head") {
		t.Fatalf("joints %v", joints)
	}
	g.s.Get(joints[3], world.TransformComponentID).(*world.Transform).Rotation = Turn(mgl32.Vec2{math.Pi / 2, 0})
	g.tick(1)
	nose := mgl32.Vec3{0, 1.75, 0.125}
	at := func() mgl32.Vec3 { return skinPoint(g.packet(), g.instances(2, "plain")[0], 3, nose) }
	if got, want := at(), (mgl32.Vec3{2.125, 1.75, 0}); !closeTo(got, want) {
		t.Errorf("the nose is at %v, want %v", got, want)
	}
	if got, want := skinPoint(g.packet(), g.instances(2, "body")[0], 2, nose), (mgl32.Vec3{2, 1.75, 0.125}); !closeTo(got, want) {
		t.Errorf("the spine moved %v to %v", nose, got)
	}

	// Between two ticks the joints are drawn between their poses, and again
	// when only that changed.
	g.s.Get(joints[3], world.TransformComponentID).(*world.Transform).Rotation = mgl32.QuatIdent()
	clock := g.app.Clock()
	clock.SetPaused(false)
	step := second / 60
	if err := g.app.Frame(step * 3 / 2); err != nil {
		t.Fatal(err)
	}
	half := at()
	if want := (mgl32.Vec3{2 + 0.125*math.Sqrt2/2, 1.75, 0.125 * math.Sqrt2 / 2}); !closeTo(half, want) {
		t.Errorf("halfway the nose is at %v, want %v", half, want)
	}
	if err := g.app.Frame(step / 4); err != nil {
		t.Fatal(err)
	}
	if got := at(); got[0] >= half[0] || got[2] <= half[2] {
		t.Errorf("a quarter of a tick later it is at %v, from %v", got, half)
	}

	// A joint that gameplay destroyed leaves its vertices at rest.
	clock.SetPaused(true)
	g.destroy(JointID(charID(2), "human", "head"))
	g.tick(2)
	if got, want := at(), (mgl32.Vec3{2, 1.75, 0.125}); !closeTo(got, want) {
		t.Errorf("without the joint the nose is at %v, want %v", got, want)
	}
}

func TestIdleFramesAreReused(t *testing.T) {
	g := newTestRig(t, testConfig(t), screen)
	g.add(1, "guide", "")
	g.tick(3)
	pk := g.app.MustResource[*gfx.Packets]()
	reused := pk.Reused()
	g.frame()
	g.frame()
	if got := pk.Reused() - reused; got != 2 {
		t.Errorf("%d of 2 idle frames drew the last packet again", got)
	}
	if g.instances(1, "body")[0].Palette == 0 {
		t.Error("the reused packet has no skin")
	}
	g.a.revision++ // a hot reload
	old := g.instances(1, "body")[0].Mesh
	g.frame()
	if got := g.instances(1, "body")[0].Mesh; got == old || len(g.r.meshes) != 2 {
		t.Errorf("after a reload the body has mesh %d of %d, it was %d", got, len(g.r.meshes), old)
	}
	// Another renderer has none of the uploads of the last.
	last := g.r
	last.meshes = map[gfx.MeshID]gfx.MeshData{}
	g.r = newRenderer()
	g.r.last = 5000
	g.app.SetResource[gfx.Renderer](g.r)
	g.frame()
	if got := g.instances(1, "body")[0].Mesh; got <= 5000 || len(last.errs) != 0 {
		t.Errorf("on a new renderer the body has mesh %d; errors %v", got, last.errs)
	}
}

func TestSkinsThatComeLateOrNever(t *testing.T) {
	g := newTestRig(t, testConfig(t), screen)
	g.a.state = assets.StatePending
	g.add(1, "guide", "rise")
	g.tick(4)
	if in := g.instances(1, "body")[0]; in.Palette != 0 || in.Mesh != rigid(bodyMesh) {
		t.Errorf("while its skin loads the body has mesh %d and palette %d", in.Mesh, in.Palette)
	}
	g.a.state = assets.StateReady
	g.frame() // no tick: the arrival alone draws a new packet
	if g.instances(1, "body")[0].Palette == 0 {
		t.Error("the skin came and is not drawn")
	}

	for want, change := range map[string]func(g *testRig){
		`skin of part "body": no such file`:                      func(g *testRig) { delete(g.a.have, assets.GUID(bodyMesh)) },
		`skin of part "body": model "hero" has no skin for mesh`: func(g *testRig) { m := hero(); m.Bindings = m.Bindings[1:]; g.a.have[assets.GUID(heroModel)] = m },
		`part "body": the skin of model "hero" is for 3 vertices, and`: func(g *testRig) {
			m := hero()
			m.Bindings[0].Vertices = m.Bindings[0].Vertices[1:]
			g.a.have[assets.GUID(heroModel)] = m
		},
		`part "body": rig "human" has no joint "tail"`: func(g *testRig) { m := hero(); m.Nodes[2].Name = "tail"; g.a.have[assets.GUID(heroModel)] = m },
		`part "body": rig "human" has another bind pose for joint`: func(g *testRig) {
			m := hero()
			m.Bindings[0].InverseBind[1][13] += 0.5
			g.a.have[assets.GUID(heroModel)] = m
		},
		`part "body": assets: mesh "body": vertex layout`: func(g *testRig) {
			m := quad("body")
			m.Layout = assets.AttrPosition
			g.a.have[assets.GUID(bodyMesh)] = m
		},
		`part "body": out of memory`:                          func(g *testRig) { g.r.fail = errors.New("out of memory") },
		`part "plain": mesh "plain" has no morph target "aa"`: func(g *testRig) { g.a.have[assets.GUID(plainMesh)] = quad("plain", "blink", "smile") },
	} {
		g := newTestRig(t, testConfig(t), screen)
		change(g)
		g.add(1, "guide", "rise")
		g.tick(5)
		err := g.cast().Err(charID(1))
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), charID(1).String()) {
			t.Errorf("%v does not say %s", err, want)
		}
		if n := strings.Count(g.log.String(), strings.ReplaceAll(want, `"`, `\"`)); n != 1 {
			t.Errorf("%s was logged %d times:\n%s", want, n, g.log)
		}
		// What can be drawn is.
		if in := g.instances(1, "body")[0]; strings.Contains(want, `"body"`) != (in.Palette == 0) {
			t.Errorf("%s: the body has palette %d", want, in.Palette)
		}
	}
}

// extend gives the skeleton of a config more joints, which move nothing.
func extend(cfg *Config, joints int) {
	for i := len(cfg.Rigs[0].Joints); i < joints; i++ {
		cfg.Rigs[0].Joints = append(cfg.Rigs[0].Joints, Joint{Name: fmt.Sprint("extra", i), Parent: i - 1, Rest: world.IdentityTransform(), InverseBind: mgl32.Ident4()})
	}
}

func TestNearestCharactersHavePalettes(t *testing.T) {
	cfg := testConfig(t)
	extend(&cfg, gfx.MaxPaletteJoints)
	g := newTestRig(t, cfg, screen)
	const room = gfx.MaxFrameJoints / gfx.MaxPaletteJoints
	for n := range room + 10 {
		g.add(n, "guide", "")
	}
	g.scene.eye = mgl32.Vec3{2000, 1.6, 0}
	g.tick(2)
	if got := len(g.packet().Palettes); got != room {
		t.Fatalf("%d palettes", got)
	}
	in := map[uuid.UUID]gfx.Instance{}
	for _, i := range g.packet().Instances {
		in[i.Entity] = i
	}
	for n := range room + 10 {
		in := in[PartID(charID(n), "human", "body")]
		if skinned := in.Palette != 0; skinned != (n >= 10) || !skinned && in.Mesh != rigid(bodyMesh) {
			t.Errorf("character %d at %d m has palette %d and mesh %d", n, n, in.Palette, in.Mesh)
		}
	}
}

// Far away the joints that show least move with those above them, and near
// by, or with Detail 0, every one moves.
func TestSmallJointsFollow(t *testing.T) {
	for _, c := range []struct {
		far, detail float32
		turns       bool
	}{{10, 4, true}, {300, 4, true}, {600, 4, false}, {600, 0, true}} {
		cfg := testConfig(t)
		cfg.Detail = c.detail
		g := newTestRig(t, cfg, screen)
		g.add(0, "guide", "")
		g.scene.eye = mgl32.Vec3{0, 1, c.far}
		g.tick(2)
		joints := g.cast().Joints(charID(0), nil)
		g.s.Get(joints[0], world.TransformComponentID).(*world.Transform).Position[0] += 1 // and all the others with it
		g.s.Get(joints[3], world.TransformComponentID).(*world.Transform).Rotation = Turn(mgl32.Vec2{math.Pi / 2, 0})
		g.tick(6)
		// The mesh has its vertices on the ground, 1.75 m from the head.
		nose, want := mgl32.Vec3{0, 1.75, 0.125}, mgl32.Vec3{1, 1.75, 0.125}
		if c.turns {
			want = mgl32.Vec3{1.125, 1.75, 0}
		}
		if got := skinPoint(g.packet(), g.instances(0, "plain")[0], 3, nose); !closeTo(got, want) {
			t.Errorf("from %v m with detail %v the nose is at %v, want %v", c.far, c.detail, got, want)
		}
	}
}

// A far character has a new pose every few ticks, in turns with the others.
// Once the world rests it is drawn as it is.
func TestFarPosesAreKept(t *testing.T) {
	const n = 40
	for _, c := range []struct {
		far    float32
		atOnce int // new poses in a tick, at most
	}{{20, n}, {400, n/4 + 6}} {
		cfg := testConfig(t)
		cfg.Detail = 0
		g := newTestRig(t, cfg, screen)
		for i := range n {
			g.add(i, "guide", "")
		}
		g.scene.eye = mgl32.Vec3{0, 1, c.far}
		g.tick(8)
		pose := func(i int) mgl32.Vec3 { return skinPoint(g.packet(), g.instances(i, "body")[0], 1, mgl32.Vec3{}) }
		turn := func(angle float32) {
			for i := range n {
				g.s.Get(g.cast().Joints(charID(i), nil)[1], world.TransformComponentID).(*world.Transform).Position[0] = angle
			}
		}
		was := make([]mgl32.Vec3, n)
		for i := range n {
			was[i] = pose(i)
		}
		total := 0
		for tick := range 16 {
			turn(float32(tick+1) * .01)
			g.tick(1)
			now := 0
			for i := range n {
				if p := pose(i); p != was[i] {
					now++
					was[i] = p
				}
			}
			if total += now; now > c.atOnce || now == 0 {
				t.Errorf("from %v m tick %d has %d new poses", c.far, tick, now)
			}
		}
		if want := 16 * n; c.far < 100 && total != want || c.far > 100 && total != want/4 {
			t.Errorf("from %v m there were %d new poses in 16 ticks", c.far, total)
		}
		g.tick(6)
		for i := range n {
			if got, want := pose(i), (mgl32.Vec3{float32(i) + .16, 0, 0}); !closeTo(got, want) {
				t.Errorf("from %v m character %d rests at %v, want %v", c.far, i, got, want)
			}
		}
	}
}

func TestDrawsOneWorld(t *testing.T) {
	g := newTestRig(t, testConfig(t), screen)
	g.add(1, "guide", "")
	g.tick(3)
	if len(g.packet().Palettes) != 1 {
		t.Fatalf("%d palettes", len(g.packet().Palettes))
	}
	g.p.SetWorld("elsewhere")
	g.frame()
	if n := len(g.packet().Palettes); n != 0 {
		t.Errorf("a world that is not drawn has %d palettes", n)
	}
	g.p.SetWorld("play")
	g.frame()
	if n := len(g.packet().Palettes); n != 1 {
		t.Errorf("the world drawn has %d palettes", n)
	}
	if err := g.app.DestroyWorld(g.w); err != nil {
		t.Fatal(err)
	}
	g.frame()
}

func TestDrawAllocs(t *testing.T) {
	g := newTestRig(t, testConfig(t), screen)
	for n := range 10 {
		g.add(n, "guide", "rise")
		g.char(n).Loop = true
	}
	g.tick(5)
	p, _ := g.app.MustResource[*gfx.Packets]().Front()
	if n := testing.AllocsPerRun(50, func() {
		p.Palettes, p.Joints = p.Palettes[:0], p.Joints[:0]
		g.p.draw.draw(nil, g.s, p)
	}); n != 0 {
		t.Errorf("a frame allocates %v times", n)
	}
	if len(p.Palettes) != 10 {
		t.Errorf("%d palettes", len(p.Palettes))
	}
}

// BenchmarkDraw100 poses a hundred characters for a frame, one tick after
// the last, seen from near by and from ever further.
func BenchmarkDraw100(b *testing.B) {
	for _, far := range []float32{0, 50, 150, 400} {
		b.Run(fmt.Sprint(far, "m"), func(b *testing.B) {
			g := crowd(b, screen)
			g.scene.eye = mgl32.Vec3{50, 1, far}
			g.tick(1)
			for i, reach := 4, g.p.draw.reach[g.p.cat.presets[text("guide")].rig]; i < len(reach); i++ {
				reach[i] = []float32{.5, .3, .1, .08, .05}[i%5] // limbs, hands and fingers
			}
			clear(g.p.draw.cast)
			p, _ := g.app.MustResource[*gfx.Packets]().Front()
			b.ReportAllocs()
			for b.Loop() {
				g.p.draw.tick++
				p.Palettes, p.Joints = p.Palettes[:0], p.Joints[:0]
				g.p.draw.draw(nil, g.s, p)
			}
		})
	}
}

func TestJointsOfAModel(t *testing.T) {
	joints, err := Joints(hero())
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"armature", "hips", "spine", "head"} {
		if joints[i].Name != want || joints[i].Parent != i-1 {
			t.Errorf("joint %d is %q under %d", i, joints[i].Name, joints[i].Parent)
		}
	}
	if len(joints) != 4 || joints[0].InverseBind != mgl32.Ident4() || joints[3].InverseBind != mgl32.Translate3D(0, -1.75, 0) || joints[3].Rest.Position != (mgl32.Vec3{0, 0.5, 0}) {
		t.Errorf("the joints are %v", joints)
	}
	for want, change := range map[string]func(*assets.Model){
		"has no skin":                  func(m *assets.Model) { m.Bindings = nil },
		`disagree on the bind pose of`: func(m *assets.Model) { m.Bindings[1].InverseBind[0][12] = 1 },
		"has parent 5":                 func(m *assets.Model) { m.Nodes[2].Parent = 5 },
	} {
		m := hero()
		change(m)
		if _, err := Joints(m); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not say %q", err, want)
		}
	}
}

// Turn takes straight ahead to the direction that the module gives the
// angles of.
func TestTurn(t *testing.T) {
	for _, target := range [][3]float64{{0, 0, 1}, {1, 0, 1}, {-1, 0.5, 2}, {0.2, -0.75, 0.1}, {3, 1, -1}} {
		actor, err := characters.Assemble(characters.Rig{ID: "r", BindPose: "b", Slots: []characters.Slot{{ID: "s"}}},
			[]characters.Part{{ID: "p", Slot: "s", Rig: "r", BindPose: "b", Source: "x", Rights: "x"}}, characters.Preset{ID: "c", Parts: []string{"p"}})
		if err != nil {
			t.Fatal(err)
		}
		perf, err := actor.Perform(characters.Script{Gaze: characters.Gaze{Eyes: characters.Angles{Yaw: math.Pi, Pitch: math.Pi}, Looks: []characters.Look{{Target: target}}}})
		if err != nil {
			t.Fatal(err)
		}
		var f characters.Frame
		perf.Sample(0, &f)
		got := Turn(mgl32.Vec2{float32(f.Eyes.Yaw), float32(f.Eyes.Pitch)}).Rotate(mgl32.Vec3{0, 0, 1})
		want := mgl32.Vec3{float32(target[0]), float32(target[1]), float32(target[2])}.Normalize()
		if !closeTo(got, want) {
			t.Errorf("towards %v it looks %v", want, got)
		}
	}
}

func TestInverse(t *testing.T) {
	g := world.GlobalTransform{Position: mgl32.Vec3{3, -2, 7}, Rotation: mgl32.QuatRotate(1.1, mgl32.Vec3{1, 2, 3}.Normalize()), Scale: mgl32.Vec3{2, 0.5, -3}}
	if got := mulAffine(inverse(&g), matrix(&g)); !near(got, mgl32.Ident4()) {
		t.Errorf("a placement and its inverse make\n%v", got)
	}
	if got, want := mulAffine(matrix(&g), matrix(&g)), matrix(&g).Mul4(matrix(&g)); !near(got, want) {
		t.Errorf("mulAffine gives\n%v\nwant\n%v", got, want)
	}
}

func TestCharacterPartMotion(t *testing.T) {
	g := newTestRig(t, testConfig(t), screen)
	g.add(2, "guide", "rise")
	g.add(5, "guard", "rise")
	g.tick(2)
	p := g.packet()
	seen := make(map[uint64]bool)
	ids := make([]uint64, len(p.Instances))
	first := -1
	for i, in := range p.Instances {
		if in.Palette == 0 {
			continue
		}
		if in.MotionID == 0 || seen[in.MotionID] {
			t.Fatalf("missing or duplicate motion ID on actor part %+v", in)
		}
		ids[i], seen[in.MotionID] = in.MotionID, true
		if first < 0 {
			first = i
		}
		p.Instances[i].MotionID = 0
	}
	if len(seen) < 4 {
		t.Fatal("expected multiple characters and submeshes")
	}
	// Re-extract with a new order and an explicit history override.
	ids[first], p.Instances[first].MotionID = 42, 42
	slices.Reverse(p.Instances)
	p.Palettes, p.Joints = p.Palettes[:0], p.Joints[:0]
	g.p.draw.draw(nil, g.s, p)
	for i, in := range p.Instances {
		if want := ids[len(ids)-1-i]; in.MotionID != want {
			t.Fatalf("part %d motion ID %d, want %d", i, in.MotionID, want)
		}
	}
}
