package presence

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// The test clips, in ticks of 1/60 s, and the joint each turns.
var testClips = []struct {
	name     string
	ticks    uint16
	joint    string
	axis     [3]float32
	angle    float32
	loops    bool
	keyCount int
}{
	{"idle", 60, "head", [3]float32{1, 0, 0}, .2, true, 5}, // a nod
	{"walk", 40, "hips", [3]float32{0, 1, 0}, .3, true, 5}, // the hips swing
	{"run", 24, "hips", [3]float32{0, 1, 0}, .6, true, 5},
	{"wave", 30, "spine", [3]float32{0, 0, 1}, .5, false, 5}, // a lean to the side and back
}

// keyAt is the rotation of a test clip's joint at its key k: a sine over
// the clip, or half of one over a clip that does not loop.
func keyAt(axis [3]float32, angle float32, loops bool, k, keys int) mgl32.Quat {
	turn := math.Pi
	if loops {
		turn *= 2
	}
	return mgl32.QuatRotate(angle*float32(math.Sin(turn*float64(k)/float64(keys-1))), mgl32.Vec3(axis))
}

// movingHero is hero with the test clips.
func movingHero() *assets.Model {
	m := hero()
	node := map[string]uint32{}
	for i, n := range m.Nodes {
		node[n.Name] = uint32(i)
	}
	for _, c := range testClips {
		ch := assets.Channel{Node: node[c.joint], Path: assets.Rotation}
		for k := range c.keyCount {
			q := keyAt(c.axis, c.angle, c.loops, k, c.keyCount)
			ch.Keys = append(ch.Keys, assets.Keyframe{Tick: float32(c.ticks) * float32(k) / float32(c.keyCount-1), Value: [4]float32{q.V[0], q.V[1], q.V[2], q.W}})
		}
		m.Animations = append(m.Animations, assets.Animation{Name: c.name, Duration: c.ticks, Channels: []assets.Channel{ch}})
	}
	return m
}

func motionConfig(t testing.TB) Config {
	t.Helper()
	cfg := testConfig(t)
	r, err := Motion(movingHero())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Rigs[0].Motion = r
	return cfg
}

// manyClips gives every joint of a rig a turn in each test clip, for a
// rig as large as a benchmark wants.
func manyClips(joints []Joint) *anim.Rig {
	r := &anim.Rig{}
	for _, j := range joints {
		r.Joints = append(r.Joints, anim.Joint{Parent: j.Parent, Bind: anim.Local{Position: j.Rest.Position, Rotation: j.Rest.Rotation, Scale: j.Rest.Scale}, InverseBind: j.InverseBind})
	}
	for _, c := range testClips {
		r.Clips = append(r.Clips, anim.Clip{Name: c.name, Duration: c.ticks, Loop: c.loops})
		tracks := make([]anim.Track, len(joints))
		for i := range tracks {
			for k := range c.keyCount {
				tracks[i].Rotation = append(tracks[i].Rotation, anim.Key[mgl32.Quat]{Tick: float32(c.ticks) * float32(k) / float32(c.keyCount-1), Value: keyAt(c.axis, c.angle/4, c.loops, k, c.keyCount)})
			}
		}
		r.Tracks = append(r.Tracks, tracks)
	}
	return r
}

func (g *testRig) joint(n int, name string) world.GlobalTransform {
	g.t.Helper()
	return *getAs[*world.GlobalTransform](g, JointID(charID(n), "human", name), world.GlobalTransformComponentID)
}

func TestMotionReadsTheModel(t *testing.T) {
	m := movingHero()
	r, err := Motion(m)
	if err != nil {
		t.Fatal(err)
	}
	joints, _ := Joints(m)
	if len(r.Joints) != len(joints) {
		t.Fatalf("%d joints, the skeleton has %d", len(r.Joints), len(joints))
	}
	for i, j := range joints {
		if r.Joints[i].Parent != j.Parent || r.Joints[i].Bind.Position != j.Rest.Position {
			t.Errorf("joint %d %q is %+v", i, j.Name, r.Joints[i])
		}
	}
	for i, c := range testClips {
		if r.Clips[i].Name != c.name || r.Clips[i].Duration != c.ticks {
			t.Errorf("clip %d is %+v", i, r.Clips[i])
		}
	}
	// The head of the skeleton is the fourth joint, and node 3.
	if got := len(r.Tracks[0][3].Rotation); got != 5 {
		t.Errorf("the head nods with %d keys", got)
	}
	if _, err := Motion(hero()); err == nil {
		t.Error("a model without clips has motion")
	}
}

// Characters play their idle, and stand at rest without clips or when the
// Config is Still.
func TestCharactersPlayTheirIdle(t *testing.T) {
	for _, still := range []bool{false, true} {
		cfg := motionConfig(t)
		cfg.Still = still
		g := newTestRig(t, cfg, scene)
		g.add(1, "guide", "")
		g.tick(1) // the joints come at its end
		moved := 0
		for tick := range 60 {
			g.tick(1)
			head := g.joint(1, "head")
			if head.Rotation != mgl32.QuatIdent() {
				moved++
			}
			// The head nods about its own place.
			if !closeTo(head.Position, mgl32.Vec3{1, 1.75, 0}) {
				t.Fatalf("still %t, tick %d: the head is at %v", still, tick, head.Position)
			}
			// The hat on it follows.
			hat := *getAs[*world.GlobalTransform](g, PartID(charID(1), "human", "hat"), world.GlobalTransformComponentID)
			if want := head.Position.Add(head.Rotation.Rotate(mgl32.Vec3{0, .125, 0})); !closeTo(hat.Position, want) || hat.Rotation != head.Rotation {
				t.Fatalf("still %t, tick %d: the hat is at %v, the head has it at %v", still, tick, hat.Position, want)
			}
		}
		if still && moved != 0 || !still && moved < 50 {
			t.Errorf("still %t: the head turned in %d of 60 ticks", still, moved)
		}
		if ch := g.char(1); still && ch.Stride != 0 {
			t.Errorf("a still character strode to %d", ch.Stride)
		}
	}
}

// A character that appears, is teleported or gets another parent has its pose
// in the first frame: a joint does not blend there from its rest.
func TestJumpKeepsThePose(t *testing.T) {
	for name, jump := range map[string]func(*testRig, world.Entity){
		"appears": nil,
		"teleport": func(g *testRig, e world.Entity) {
			g.s.Get(e, world.TransformComponentID).(*world.Transform).Position[2] = 50
			if err := g.s.Teleport(e); err != nil {
				t.Fatal(err)
			}
		},
		"mount": func(g *testRig, e world.Entity) {
			if _, err := g.s.Add(e, world.ParentComponentID); err != nil {
				t.Fatal(err)
			}
			g.s.Get(e, world.ParentComponentID).(*world.Parent).Entity = charID(5)
			g.s.HierarchyChanged()
		},
	} {
		g := newTestRig(t, motionConfig(t), scene)
		g.add(5, "", "")
		g.add(1, "guide", "")
		g.char(1).Motion, g.char(1).Speed = text("wave"), 3.5
		g.char(1).Stride = 1 << 30 // the hips are turned the most here
		pieces := []uuid.UUID{JointID(charID(1), "human", "hips"), JointID(charID(1), "human", "head"), PartID(charID(1), "human", "hat")}
		// blends counts the pieces that blend from elsewhere.
		blends := func() (n int) {
			for _, id := range pieces {
				e, _ := g.s.Lookup(id)
				was, ok := g.s.Previous(e)
				if now := *getAs[*world.GlobalTransform](g, id, world.GlobalTransformComponentID); !ok || was != now {
					n++
				}
			}
			return n
		}
		if g.tick(2); jump != nil {
			g.tick(14)
			e, _ := g.s.Lookup(charID(1))
			jump(g, e)
			g.tick(1)
		}
		if n := blends(); n != 0 {
			t.Errorf("%s: %d of %d pieces blend", name, n, len(pieces))
		}
		if g.tick(1); blends() == 0 {
			t.Errorf("%s: a tick later nothing blends", name)
		}
	}
}

// The gait follows the speed: the idle nods the head and the walk and the
// run swing the hips, further.
func TestGaitBySpeed(t *testing.T) {
	g := newTestRig(t, motionConfig(t), scene)
	g.add(1, "guide", "")
	swing := func() float64 {
		q := g.joint(1, "hips").Rotation
		return 2 * math.Asin(math.Min(1, float64(q.V.Len())))
	}
	g.tick(1)
	most := map[float32]float64{}
	for _, speed := range []float32{0, .7, 1.4, 3.5, 7} {
		g.char(1).Speed = speed
		for range 60 {
			g.tick(1)
			most[speed] = max(most[speed], swing())
		}
	}
	if most[0] > 1e-6 || !(most[.7] > .05 && most[.7] < most[1.4]) || !(most[1.4] > .25 && most[1.4] < most[3.5]) || most[3.5] < .5 || most[7] < .5 {
		t.Errorf("the hips swing as far as %v", most)
	}
	// The walk's cycle is 40 ticks at 1.4 m/s, and twice as fast at twice
	// the speed past the run.
	for _, c := range []struct {
		speed float32
		turn  uint64
	}{{1.4, (1 << 32) / 40}, {7, (1 << 32) / 12}, {0, (1 << 32) / 60}} {
		g.char(1).Speed = c.speed
		g.tick(1)
		was := g.char(1).Stride
		g.tick(10)
		if got := (g.char(1).Stride - was) % (1 << 32); got/10 != c.turn && got/10 != c.turn-1 {
			t.Errorf("at %v m/s a tick turns the stride by %d, want %d", c.speed, got/10, c.turn)
		}
	}
}

// A motion fades in over the gait, plays once and fades out; MotionDone
// says when it is over.
func TestMotionPlaysOnce(t *testing.T) {
	g := newTestRig(t, motionConfig(t), scene)
	g.add(1, "guide", "")
	g.tick(2)
	lean := func() float32 { return g.joint(1, "spine").Rotation.V[2] }
	if lean() != 0 || !g.cast().MotionDone(charID(1)) {
		t.Fatal("the spine leans before the wave")
	}
	g.char(1).Motion = text("wave")
	g.tick(1)
	if ch := g.char(1); ch.Moved != 0 || ch.Moving != text("wave") || g.cast().MotionDone(charID(1)) {
		t.Fatalf("the wave starts at %d of %q", ch.Moved, ch.Moving)
	}
	most := float32(0)
	for tick := 1; tick <= 30; tick++ {
		g.tick(1)
		if got := g.char(1).Moved; got != uint64(tick)*anim.One {
			t.Fatalf("tick %d: the wave is at %d", tick, got)
		}
		most = max(most, lean())
		if done := g.cast().MotionDone(charID(1)); done != (tick == 30) {
			t.Fatalf("tick %d: done is %t", tick, done)
		}
	}
	if most < .1 || lean() != 0 {
		t.Errorf("the wave leans as far as %v, and %v at its end", most, lean())
	}
	g.tick(5)
	if g.char(1).Moved != 30*anim.One || lean() != 0 {
		t.Errorf("after its end the wave is at %d", g.char(1).Moved)
	}
	g.char(1).PlayMotion(text("wave"))
	g.tick(2)
	if g.char(1).Moved != anim.One {
		t.Errorf("played again, the wave is at %d", g.char(1).Moved)
	}
	g.char(1).Motion = text("bow")
	g.tick(1)
	if err := g.cast().Err(charID(1)); err == nil || !strings.Contains(err.Error(), `unknown motion "bow"`) {
		t.Errorf("an unknown motion: %v", err)
	}
	if !g.cast().MotionDone(charID(1)) || lean() != 0 {
		t.Error("an unknown motion plays")
	}
	g.tick(5)
	if got := strings.Count(g.log.String(), "unknown motion"); got != 1 {
		t.Errorf("an unknown motion was logged %d times: %s", got, g.log)
	}
}

// stepRig is a motion with a joint that each clip holds at an x of its own,
// so that x says how much of a clip shows. The idle has it at 0.
func stepRig(t *testing.T, clips ...anim.Clip) *motion {
	t.Helper()
	r := &anim.Rig{Joints: []anim.Joint{{Parent: -1, Bind: anim.Local{Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}, InverseBind: mgl32.Ident4()}}}
	for i, c := range append([]anim.Clip{{Name: "idle", Duration: 60, Loop: true}}, clips...) {
		x := mgl32.Vec3{float32(min(i, 1))}
		r.Clips = append(r.Clips, c)
		r.Tracks = append(r.Tracks, []anim.Track{{Position: []anim.Key[mgl32.Vec3]{{Tick: 0, Value: x}, {Tick: float32(c.Duration), Value: x}}}})
	}
	m, err := newMotion(&Rig{Joints: []Joint{{Name: "hips", Parent: -1}}, Motion: r})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// A motion that loops fades in once and stays, for a clip longer and one
// shorter than its fade, and any motion fades out when it is taken away.
func TestLoopingMotionFadesOnce(t *testing.T) {
	m := stepRig(t, anim.Clip{Name: "dance", Duration: 60, Loop: true}, anim.Clip{Name: "shiver", Duration: 5, Loop: true}, anim.Clip{Name: "bow", Duration: 60})
	pose, other := make(anim.Pose, 1), make(anim.Pose, 1)
	for _, c := range []struct {
		clip  string
		ticks int
		end   func(*Character)
		most  float32 // the largest step of x
	}{
		{"dance", 200, func(ch *Character) { ch.Motion = 0 }, 1. / 12},
		{"dance", 6, func(ch *Character) { ch.Motion = 0 }, 1. / 12}, // still fading in
		{"shiver", 200, func(ch *Character) { ch.Motion = 0 }, 1. / 12},
		{"bow", 30, func(ch *Character) { ch.Motion = 0 }, 1. / 12},
		{"bow", 53, func(ch *Character) { ch.Motion = 0 }, 1. / 12}, // still fading out
		{"dance", 200, func(ch *Character) { ch.PlayMotion(0) }, 1. / 12},
		// Another motion, or the same one again, fades in as this one goes.
		{"dance", 200, func(ch *Character) { ch.Motion = text("shiver") }, 1. / 12},
		{"dance", 200, func(ch *Character) { ch.PlayMotion(text("dance")) }, 1. / 12},
		// A motion that is hardly there does not cut off the one that goes.
		{"dance", 200, func(ch *Character) {
			ch.Motion = text("shiver")
			m.advance(ch, 60)
			m.advance(ch, 60)
			ch.Motion = 0
		}, 3. / 12},
	} {
		ch := &Character{Motion: text(c.clip)}
		last := float32(0)
		show := func(when string, tick int) {
			t.Helper()
			m.pose(pose, other, ch)
			x := pose[0].Position[0]
			if d := x - last; d > c.most+1e-5 || d < -c.most-1e-5 {
				t.Errorf("%s for %d ticks: %s, tick %d: from %v to %v", c.clip, c.ticks, when, tick, last, x)
			}
			last = x
		}
		for tick := range c.ticks {
			m.advance(ch, 60)
			show("playing", tick)
			if m.rig.Clips[m.clips[ch.Motion]].Loop && tick >= 12 && last < .9999 {
				t.Errorf("%s: only %v of it shows at tick %d", c.clip, last, tick)
			}
		}
		c.end(ch)
		show("ended before the tick", 0)
		for tick := range 40 {
			m.advance(ch, 60)
			show("ended", tick)
		}
		want := float32(0)
		if ch.Motion != 0 {
			want = 1
		}
		if last < want-1e-5 || last > want+1e-5 || ch.Left != 0 || ch.LeftAt != 0 || ch.Fading != 0 {
			t.Errorf("%s for %d ticks: at the end x is %v, want %v, and %q still goes", c.clip, c.ticks, last, want, ch.Left)
		}
	}
}

// A motion that shows less than the one that still fades out, such as one
// that is over, does not cut it off when it goes too.
func TestShortMotionKeepsLongFade(t *testing.T) {
	m := stepRig(t, anim.Clip{Name: "sway", Duration: 60, Fade: 60, Loop: true}, anim.Clip{Name: "nod", Duration: 30})
	pose, other := make(anim.Pose, 1), make(anim.Pose, 1)
	for name, end := range map[string]func(*Character){
		"cleared":      func(ch *Character) { ch.Motion = 0 },
		"played again": func(ch *Character) { ch.PlayMotion(text("nod")) },
		"stopped":      func(ch *Character) { ch.PlayMotion(0) },
	} {
		ch := &Character{Motion: text("sway")}
		for range 100 {
			m.advance(ch, 60)
		}
		ch.Motion = text("nod")
		for !m.done(ch) {
			m.advance(ch, 60)
		}
		m.pose(pose, other, ch)
		before := pose[0].Position[0]
		end(ch)
		m.advance(ch, 60)
		m.pose(pose, other, ch)
		if x := pose[0].Position[0]; before < .4 || x < before-.02 || x > before {
			t.Errorf("%s: from %v to %v in a tick", name, before, x)
		}
	}
}

// poses hashes where every joint of every character is in each tick, and
// the state.
func poses(t *testing.T, g *testRig, ticks int) (string, uint64) {
	h := sha256.New()
	for tick := range ticks {
		switch tick {
		case 10:
			g.char(1).Speed = 1
		case 20:
			g.char(2).Motion = text("wave")
		case 35:
			g.char(3).Speed = 5
		case 50:
			g.char(1).PlayMotion(text("wave"))
		}
		g.tick(1)
		for n := 1; n <= 3; n++ {
			for _, name := range []string{"armature", "hips", "spine", "head"} {
				j := g.joint(n, name)
				for _, f := range append(append(j.Position[:], j.Rotation.V[:]...), j.Rotation.W) {
					h.Write(binary.LittleEndian.AppendUint32(nil, math.Float32bits(f)))
				}
			}
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), g.hash()
}

func TestAnimatedReplay(t *testing.T) {
	run := func() (string, uint64) {
		g := newTestRig(t, motionConfig(t), scene)
		for n := 1; n <= 3; n++ {
			g.add(n, []string{"guide", "guard"}[n%2], "rise")
		}
		return poses(t, g, 80)
	}
	a, ha := run()
	b, hb := run()
	if a != b || ha != hb {
		t.Errorf("two runs differ: poses %s and %s, state %x and %x", a, b, ha, hb)
	}
}

func TestMotionConfigErrors(t *testing.T) {
	for _, c := range []struct {
		edit func(*Rig)
		want string
	}{
		{func(r *Rig) { r.Motion = nil; r.Gait = []Gait{{"idle", 0}} }, "gait and no motion"},
		{func(r *Rig) { r.Gait = []Gait{{"idle", 0}, {"skip", 1}} }, `no clip "skip"`},
		{func(r *Rig) { r.Gait = []Gait{{"walk", 1}, {"idle", 1}} }, "not faster"},
		{func(r *Rig) { r.Gait = []Gait{{"walk", float32(math.NaN())}} }, "speed"},
		{func(r *Rig) { r.Joints = r.Joints[:3] }, "4 joints and the skeleton 3"},
		{func(r *Rig) { r.Motion.Joints[2].Parent = 0 }, "parent"},
		{func(r *Rig) { r.Motion.Clips[0].Duration = 0 }, "motion"},
	} {
		cfg := motionConfig(t)
		c.edit(&cfg.Rigs[0])
		_, err := newCatalog(&cfg)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("want %q, got %v", c.want, err)
		}
	}
	// Without a gait, the idle, walk and run are found by name.
	cfg := motionConfig(t)
	c, err := newCatalog(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	m := c.presets[text("guide")].rig.motion
	if len(m.gait) != 3 || m.gait[0].clip != 0 || m.gait[1].speed != float64(float32(1.4)) || m.gait[2].clip != 2 {
		t.Errorf("the gait is %+v", m.gait)
	}
}

func TestNoAllocsWhenAnimated(t *testing.T) {
	g := newTestRig(t, motionConfig(t), scene)
	for n := range 20 {
		g.add(n, []string{"guide", "guard"}[n%2], "rise")
		g.char(n).Speed = float32(n) / 5
	}
	g.tick(5)
	if n := testing.AllocsPerRun(100, func() {
		g.app.Clock().RequestTicks(1)
		_ = g.app.Frame(0)
	}); n != 0 {
		t.Errorf("a tick allocates %v times", n)
	}
}

// BenchmarkAnimate100 is BenchmarkTick100 with clips on every joint, all
// characters walking.
func BenchmarkAnimate100(b *testing.B) {
	cfg := testConfig(b)
	extend(&cfg, 60)
	cfg.Rigs[0].Motion = manyClips(cfg.Rigs[0].Joints)
	g := newTestRig(b, cfg, scene)
	for n := range 100 {
		g.add(n, "guide", []string{"rise", "talk"}[n%2])
		g.char(n).Loop = true
		g.char(n).Speed = float32(n%4) * .8
	}
	g.tick(70)
	b.ReportAllocs()
	for b.Loop() {
		g.tick(1)
	}
}

// The palette follows the clips: a point bound to the head nods with it.
func TestSkinsFollowTheClips(t *testing.T) {
	at := map[bool]mgl32.Vec3{}
	for _, still := range []bool{true, false} {
		cfg := motionConfig(t)
		cfg.Still = still
		g := newTestRig(t, cfg, screen)
		g.add(2, "guide", "")
		g.tick(16) // a quarter of the nod
		p := g.packet()
		body := g.instances(2, "body")
		if len(body) == 0 || body[0].Palette == 0 {
			t.Fatalf("still %t: the body has no palette", still)
		}
		at[still] = skinPoint(p, body[0], 3, mgl32.Vec3{0, 2, .25})
	}
	if want := (mgl32.Vec3{2, 2, .25}); !closeTo(at[true], want) || at[false].Sub(want).Len() < .01 {
		t.Errorf("a point over the head is at %v at rest and %v nodding, want %v at rest", at[true], at[false], want)
	}
}

// Any speed gives a stride, the same on every processor: whole turns of the
// cycle are left out before a float becomes an integer.
func TestWildSpeeds(t *testing.T) {
	m := motionConfig(t)
	c, err := newCatalog(&m)
	if err != nil {
		t.Fatal(err)
	}
	mo := c.presets[text("guide")].rig.motion
	for _, speed := range []float32{-1, float32(math.NaN()), float32(math.Inf(1)), math.MaxFloat32, 1e30, 3.5e7} {
		ch := Character{Speed: speed, Stride: 1 << 40}
		mo.advance(&ch, 60)
		if ch.Stride >= 1<<32 {
			t.Errorf("speed %v strides to %d", speed, ch.Stride)
		}
	}
}
