package presence

import (
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func (g *testRig) hash() uint64 {
	h := core.NewStateHasher(0)
	world.HashStore(g.s, &h)
	return h.Sum64()
}

func TestWeightsAtKnownTicks(t *testing.T) {
	g := newTestRig(t, testConfig(t), scene)
	g.add(1, "guide", "rise")
	g.add(2, "guard", "talk")
	g.tick(1)
	if got := g.char(1).Cursor; got != 0 || g.char(1).Current != text("rise") {
		t.Fatalf("after the first tick the cursor is %d of %q", got, g.char(1).Current)
	}
	for cursor := range 70 {
		at := float64(min(cursor, 60)) / 60
		if got := g.weight(1, "plain", "blink"); !same(got, float32(at)) {
			t.Fatalf("cursor %d: blink is %v, want %v", cursor, got, at)
		}
		if got := g.weight(1, "plain", "smile"); got != 0.25 {
			t.Fatalf("cursor %d: smile is %v, not the preset's", cursor, got)
		}
		// aa crossfades in over ticks 6 to 9 and out over 30 to 33; the
		// blink closes over 15 to 18 and opens until 24.
		ramp := func(from, to float64) float64 { return max(0, min(1, (float64(cursor)-from)/(to-from))) }
		if got, want := g.weight(2, "frill", "aa"), float32(ramp(6, 9)-ramp(30, 33)); !same(got, want) {
			t.Fatalf("cursor %d: aa is %v, want %v", cursor, got, want)
		}
		if got, want := g.weight(2, "frill", "blink"), float32(ramp(15, 18)-ramp(18, 24)); !same(got, want) {
			t.Fatalf("cursor %d: the blink is %v, want %v", cursor, got, want)
		}
		// The target moves from straight ahead to 45 degrees left: the eyes
		// go first, up to their limit.
		ch := g.char(1)
		want := float32(math.Atan2(at, 1))
		if !same(ch.Eyes[0], min(want, 0.25)) || !same(ch.Head[0], max(want-0.25, 0)) || ch.Eyes[1] != 0 || ch.Head[1] != 0 {
			t.Fatalf("cursor %d: eyes %v and head %v for a yaw of %v", cursor, ch.Eyes, ch.Head, want)
		}
		g.tick(1)
	}
	if ch := g.char(1); ch.Cursor != 60 || !g.cast().Done(charID(1)) {
		t.Errorf("the script of a second ended at tick %d, done %t", ch.Cursor, g.cast().Done(charID(1)))
	}
}

func TestPlayPauseSeekLoop(t *testing.T) {
	g := newTestRig(t, testConfig(t), scene)
	g.add(1, "guide", "")
	blink := func(what string, want float64) {
		t.Helper()
		g.tick(1)
		if got := g.weight(1, "plain", "blink"); !same(got, float32(want)) {
			t.Fatalf("%s: blink is %v, want %v", what, got, want)
		}
	}
	blink("no script", 0)
	if !g.cast().Done(charID(1)) {
		t.Error("a character without a script is not done")
	}
	g.char(1).Script = text("rise")
	blink("first tick", 0)
	blink("second tick", 1./60)
	g.char(1).Playing = false
	blink("paused", 1./60)
	g.char(1).Seek(30)
	blink("sought while paused", 0.5)
	blink("still paused", 0.5)
	g.char(1).Playing = true
	blink("going on", 31./60)
	g.char(1).Seek(45)
	blink("sought while playing", 0.75)
	blink("and on", 46./60)
	g.char(1).Seek(1 << 63)
	blink("past the end", 1)
	if g.char(1).Cursor != 60 || !g.cast().Done(charID(1)) {
		t.Errorf("past the end is cursor %d", g.char(1).Cursor)
	}
	g.char(1).Play(text("rise"))
	blink("played again", 0)
	if g.cast().Done(charID(1)) {
		t.Error("done at the start")
	}
	g.char(1).Loop = true
	g.char(1).Seek(59)
	blink("the last of the loop", 59./60)
	blink("around", 0)
	g.char(1).Seek(60)
	blink("the end itself", 1)
	blink("around from the end", 0)
	g.char(1).Script = text("talk")
	g.tick(1)
	if ch := g.char(1); ch.Cursor != 0 || ch.Current != text("talk") {
		t.Errorf("another script starts at %d of %q", ch.Cursor, ch.Current)
	}
	g.char(1).Script = 0
	blink("at rest again", 0)
}

// A cast of characters does the same from a checkpoint, in an app that
// loaded a save, and whatever order they were spawned in.
func TestReplay(t *testing.T) {
	const ticks = 40
	spawn := func(g *testRig, order []int) {
		for _, n := range order {
			g.add(n, []string{"guide", "guard"}[n%2], []string{"rise", "talk", "rise"}[n%3])
			g.char(n).Loop = n%4 == 0
		}
	}
	play := func(g *testRig, from, to int) (out []string) {
		for i := from; i < to; i++ {
			switch i {
			case 12:
				g.char(3).Preset = text("guide")
			case 15:
				g.destroy(charID(4))
			case 25:
				g.destroy(charID(2))
			case 28:
				g.char(1).Seek(7)
			case 30:
				g.char(5).Playing = false
			}
			g.tick(1)
			var face characters.Frame
			g.cast().Frame(charID(1), &face)
			out = append(out, fmt.Sprintf("%016x %v", g.hash(), face))
		}
		return out
	}
	for _, with := range []plugins{headless, scene, screen} {
		a := newTestRig(t, testConfig(t), with)
		spawn(a, []int{1, 2, 3, 4, 5})
		want := play(a, 0, ticks)

		b := newTestRig(t, testConfig(t), with)
		spawn(b, []int{4, 1, 5, 3, 2})
		if got := play(b, 0, ticks); !slices.Equal(got, want) {
			t.Errorf("%d: another spawn order gave\n%v\nwant\n%v", with, got, want)
		}

		// 15 is where a character has gone and its pieces have not yet.
		for _, half := range []int{1, 12, 20, 25} {
			c := newTestRig(t, testConfig(t), with)
			spawn(c, []int{1, 2, 3, 4, 5})
			play(c, 0, half)
			saved, err := c.w.CheckpointResources()
			if err != nil {
				t.Fatal(err)
			}
			save := world.AppendWorld(nil, c.s, core.SnapshotPersist)
			play(c, half, ticks)
			if err := c.w.RestoreResources(saved); err != nil {
				t.Fatal(err)
			}
			if got := play(c, half, ticks); !slices.Equal(got, want[half:]) {
				t.Errorf("%d: from the checkpoint at %d\n%v\nwant\n%v", with, half, got, want[half:])
			}
			d := newTestRig(t, testConfig(t), with)
			if err := world.LoadWorld(d.s, save, core.SnapshotPersist); err != nil {
				t.Fatal(err)
			}
			if got := play(d, half, ticks); !slices.Equal(got, want[half:]) {
				t.Errorf("%d: from the save at %d\n%v\nwant\n%v", with, half, got, want[half:])
			}
		}
	}
}

// The drawing half and the assets change nothing in the simulation.
func TestSameWithoutRenderer(t *testing.T) {
	run := func(with plugins, late bool) (out []uint64) {
		g := newTestRig(t, testConfig(t), with)
		if late {
			g.a.state = 1 // pending
		}
		g.add(1, "guide", "rise")
		for i := range 20 {
			if i == 10 {
				g.a.state = 2
			}
			g.tick(1)
			out = append(out, g.hash())
		}
		return out
	}
	want := run(scene, false)
	if got := run(screen, false); !slices.Equal(got, want) {
		t.Error("a renderer changed the simulation")
	}
	if got := run(screen, true); !slices.Equal(got, want) {
		t.Error("late assets changed the simulation")
	}
	g := newTestRig(t, testConfig(t), headless)
	g.add(1, "guide", "rise")
	g.tick(31)
	var face characters.Frame
	if !g.cast().Frame(charID(1), &face) || !slices.Equal(face.Weights, []characters.Weight{{Morph: "aa"}, {Morph: "blink", Value: 0.5}, {Morph: "smile", Value: 0.25}}) {
		t.Errorf("without scenerender the face is %v", face.Weights)
	}
	if !same(float32(face.Eyes.Yaw), g.char(1).Eyes[0]) {
		t.Errorf("the frame looks %v and the component %v", face.Eyes, g.char(1).Eyes)
	}
}

func TestPresetChange(t *testing.T) {
	g := newTestRig(t, testConfig(t), scene)
	g.add(1, "guide", "rise")
	g.add(2, "guide", "")
	g.tick(1)
	if got, want := g.pieces(1), withParts("body", "eyes", "hat", "plain"); !slices.Equal(got, want) {
		t.Fatalf("guide has %v, want %v", got, want)
	}
	handles := map[string]world.Entity{}
	for _, part := range []string{"body", "eyes", "hat", "plain"} {
		handles[part], _ = g.s.Lookup(PartID(charID(1), "human", part))
	}
	joints := g.cast().Joints(charID(1), nil)
	// What gameplay did to a shared part stays.
	getAs[*gfx.MeshInstance](g, PartID(charID(1), "human", "body"), gfx.MeshInstanceComponentID).Color = mgl32.Vec4{1, 0, 0, 1}
	before := g.s.Len()
	g.char(1).Preset = text("guard")
	g.tick(1)
	if got, want := g.pieces(1), withParts("body", "eyes", "frill"); !slices.Equal(got, want) {
		t.Fatalf("guard has %v, want %v", got, want)
	}
	if got, want := g.pieces(2), withParts("body", "eyes", "hat", "plain"); !slices.Equal(got, want) {
		t.Errorf("the other character has %v", got)
	}
	if g.s.Len() != before-1 {
		t.Errorf("%d entities became %d", before, g.s.Len())
	}
	for part, e := range handles {
		if g.s.Alive(e) != (part == "body" || part == "eyes") {
			t.Errorf("part %s alive: %t", part, g.s.Alive(e))
		}
	}
	if got := g.cast().Joints(charID(1), nil); !slices.Equal(got, joints) {
		t.Error("the joints were replaced")
	}
	if c := getAs[*gfx.MeshInstance](g, PartID(charID(1), "human", "body"), gfx.MeshInstanceComponentID).Color; c != (mgl32.Vec4{1, 0, 0, 1}) {
		t.Errorf("the shared body lost its colour: %v", c)
	}
	// The new head has the face of this tick, not of the next one.
	if got := g.weight(1, "frill", "blink"); !same(got, 1./60) {
		t.Errorf("the new head blinks by %v", got)
	}
	// Gameplay takes a part off, and it stays off.
	g.destroy(PartID(charID(1), "human", "eyes"))
	g.tick(3)
	if got, want := g.pieces(1), withParts("body", "frill"); !slices.Equal(got, want) {
		t.Errorf("after losing the eyes it has %v", got)
	}
	g.char(1).Preset = 0
	g.tick(1)
	if got := g.pieces(1); len(got) != 0 || g.cast().Err(charID(1)) != nil {
		t.Errorf("nobody has %v, %v", got, g.cast().Err(charID(1)))
	}
}

func TestHierarchyOfPieces(t *testing.T) {
	g := newTestRig(t, testConfig(t), scene)
	g.add(3, "guide", "")
	g.tick(2)
	where := func(id uuid.UUID) mgl32.Vec3 {
		return getAs[*world.GlobalTransform](g, id, world.GlobalTransformComponentID).Position
	}
	if got := where(JointID(charID(3), "human", "head")); got != (mgl32.Vec3{3, 1.75, 0}) {
		t.Errorf("the head is at %v", got)
	}
	if got := where(PartID(charID(3), "human", "hat")); got != (mgl32.Vec3{3, 1.875, 0}) {
		t.Errorf("the hat is at %v", got)
	}
	if got := where(PartID(charID(3), "human", "body")); got != (mgl32.Vec3{3, 0, 0}) {
		t.Errorf("the body is at %v", got)
	}
	mi := getAs[*gfx.MeshInstance](g, PartID(charID(3), "human", "hat"), gfx.MeshInstanceComponentID)
	if mi.Mesh != hatMesh || mi.Material != felt {
		t.Errorf("the hat is %v", mi)
	}
	// Whatever moves a joint moves what hangs on it.
	getAs[*world.Transform](g, JointID(charID(3), "human", "hips"), world.TransformComponentID).Position[1] = 0.5
	g.tick(1)
	if got := where(PartID(charID(3), "human", "eyes")); got != (mgl32.Vec3{3, 1.25, 0}) {
		t.Errorf("with the hips lower the eyes are at %v", got)
	}
}

func TestNothingLeftBehind(t *testing.T) {
	for _, how := range []string{"destroyed", "component removed", "broken preset", "reset"} {
		g := newTestRig(t, testConfig(t), scene)
		for n := range 3 {
			g.add(n, "guide", "rise")
		}
		g.tick(5)
		each := len(g.pieces(0))
		switch e, _ := g.s.Lookup(charID(1)); how {
		case "destroyed":
			g.destroy(charID(1))
		case "component removed":
			if err := g.s.Remove(e, CharacterComponentID); err != nil {
				t.Fatal(err)
			}
		case "reset":
			*g.char(1) = DefaultCharacter()
		default:
			g.char(1).Preset = text("broken")
		}
		g.tick(1)
		if got := g.pieces(1); len(got) != 0 {
			t.Errorf("%s: %v are left", how, got)
		}
		if len(g.pieces(0)) != each || len(g.pieces(2)) != each {
			t.Errorf("%s: the others have %d and %d pieces of %d", how, len(g.pieces(0)), len(g.pieces(2)), each)
		}
		// The last one leaves an empty world.
		g.destroy(charID(0))
		g.destroy(charID(2))
		g.tick(1)
		if n := g.s.Len(); how == "destroyed" && n != 0 {
			t.Errorf("%d entities are left in an empty world", n)
		}
	}
	// One that is replaced under its ID between two ticks.
	g := newTestRig(t, testConfig(t), scene)
	g.add(1, "guide", "rise")
	g.tick(5)
	g.destroy(charID(1))
	g.add(1, "guard", "rise")
	g.tick(1)
	if got, want := g.pieces(1), withParts("body", "eyes", "frill"); !slices.Equal(got, want) {
		t.Errorf("the new one has %v, want %v", got, want)
	}
}

func TestRefused(t *testing.T) {
	cfg := testConfig(t)
	stray := Preset{Rig: "horse", Preset: characters.Preset{ID: "stray", Parts: []string{"body"}}}
	twisted := Preset{Rig: "human", Preset: characters.Preset{ID: "twisted", Parts: []string{"body", "plain"}, Weights: map[string]float64{"wink": 1}}}
	cfg.Presets = append(cfg.Presets, stray, twisted)
	g := newTestRig(t, cfg, scene)
	for n, c := range []struct {
		preset, script string
		want           []string
		pieces         int
	}{
		{"ghost", "", []string{`unknown preset "ghost"`}, 0},
		{"broken", "rise", []string{`preset "broken"`, `unknown part "cape"`}, 0},
		{"stray", "", []string{`preset "stray"`, `unknown rig "horse"`}, 0},
		{"twisted", "", []string{`preset "twisted"`, `unknown morph "wink"`}, 0},
		{"guide", "sing", []string{`unknown script "sing"`}, 8},
		{"guide", "spots", []string{`preset "guide"`, `script "spots"`, `unknown morph "freckles"`}, 8},
		{"guard", "spots", nil, 7},
	} {
		g.log.Reset()
		g.add(n, c.preset, c.script)
		g.tick(4)
		err := g.cast().Err(charID(n))
		if (err != nil) != (c.want != nil) {
			t.Errorf("%s/%s: %v", c.preset, c.script, err)
			continue
		}
		if got := len(g.pieces(n)); got != c.pieces {
			t.Errorf("%s/%s has %d pieces, want %d", c.preset, c.script, got, c.pieces)
		}
		if c.want == nil {
			continue
		}
		for _, want := range append(c.want, charID(n).String(), `"play"`) {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s/%s: %q does not name %s", c.preset, c.script, err, want)
			}
		}
		if got := strings.Count(g.log.String(), "character refused"); got != 1 {
			t.Errorf("%s/%s was logged %d times: %s", c.preset, c.script, got, g.log)
		}
	}
	// A character with a refused script has the face of the preset at rest.
	if got := g.weight(4, "plain", "smile"); got != 0.25 {
		t.Errorf("with a refused script it smiles by %v", got)
	}
	// And one that is put right comes to life.
	g.char(0).Preset = text("guide")
	g.tick(1)
	if err := g.cast().Err(charID(0)); err != nil || len(g.pieces(0)) != 8 {
		t.Errorf("put right it has %v, %v", g.pieces(0), err)
	}
	c := g.cast()
	var face characters.Frame
	if c.Err(charID(99)) != nil || c.Frame(charID(99), &face) || c.Frame(charID(1), &face) || !c.Done(charID(99)) || !c.Done(charID(1)) ||
		c.Joints(charID(99), nil) != nil || c.Joints(charID(1), nil) != nil {
		t.Error("the cast knows characters that are not there")
	}
}

func TestConfigErrors(t *testing.T) {
	nan := float32(0)
	nan /= nan
	for want, change := range map[string]func(*Config){
		`invalid Crowd.ShareBelow`:                            func(c *Config) { c.Crowd.ShareBelow = nan },
		`invalid Crowd.JointBudget`:                           func(c *Config) { c.Crowd.JointBudget = -1 },
		`rig "human": the ID is used twice`:                   func(c *Config) { c.Rigs = append(c.Rigs, c.Rigs[0]) },
		`rig "": no ID`:                                       func(c *Config) { c.Rigs[0].ID = "" },
		`rig "human": slot "eyes" attaches to joint "head"`:   func(c *Config) { c.Rigs[0].Joints = c.Rigs[0].Joints[:3] },
		`joint 1 "armature": the name is used twice`:          func(c *Config) { c.Rigs[0].Joints[1].Name = "armature" },
		`joint 1 "": no name`:                                 func(c *Config) { c.Rigs[0].Joints[1].Name = "" },
		`joint 1 "hips": parent 1 does not come before it`:    func(c *Config) { c.Rigs[0].Joints[1].Parent = 1 },
		`joint 2 "spine": the transform is not finite`:        func(c *Config) { c.Rigs[0].Joints[2].Rest.Position[0] = nan },
		`joint 2 "spine": the rotation has length 0`:          func(c *Config) { c.Rigs[0].Joints[2].Rest.Rotation.W = 0 },
		`joint 2 "spine": the inverse bind matrix is not`:     func(c *Config) { c.Rigs[0].Joints[2].InverseBind[5] = nan },
		`rig "human": 129 joints`:                             func(c *Config) { c.Rigs[0].Joints = make([]Joint, 129) },
		`part "body": the ID is used twice`:                   func(c *Config) { c.Parts[1].ID = "body" },
		`part "": no name`:                                    func(c *Config) { c.Parts[1].ID = "" },
		`part "body": no rig "dog"`:                           func(c *Config) { c.Parts[0].Rig = "dog" },
		`part "body": no mesh`:                                func(c *Config) { c.Parts[0].Mesh = uuid.UUID{} },
		`part "body": it has a skin, and rig "human" no join`: func(c *Config) { c.Rigs[0].Joints = nil },
		`part "body": a part with a skin follows its joints`:  func(c *Config) { c.Parts[0].At = c.Parts[4].At },
		`part "hat": the transform is not finite`:             func(c *Config) { c.Parts[4].At.Scale[1] = nan },
		`part "plain": gfx: morph target 1: name "blink"`:     func(c *Config) { c.Parts[1].Morphs = []string{"blink", "blink"} },
		`part "plain": gfx: 65 morph targets (limit 64)`:      func(c *Config) { c.Parts[1].Morphs = make([]string, 65) },
		`preset "guide": the ID is used twice`:                func(c *Config) { c.Presets[1].ID = "guide" },
		`script "": no name`:                                  func(c *Config) { c.Scripts[""] = characters.Script{} },
	} {
		cfg := testConfig(t)
		change(&cfg)
		app := core.NewApp(store.NewPlugin(), NewPlugin(cfg))
		err := app.Start()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not say %s", err, want)
		}
		if err == nil {
			_ = app.Shutdown()
		}
	}
}

// A rig without joints has only rigid parts, which follow the character.
func TestRigWithoutJoints(t *testing.T) {
	cfg := testConfig(t)
	cfg.Rigs[0].Joints = nil
	for i := range cfg.Parts {
		cfg.Parts[i].Skin = uuid.UUID{}
	}
	g := newTestRig(t, cfg, scene)
	g.add(1, "guide", "rise")
	g.tick(31)
	if got := g.pieces(1); !slices.Equal(got, []string{"part body", "part eyes", "part hat", "part plain"}) {
		t.Errorf("it has %v", got)
	}
	if p := getAs[*world.Parent](g, PartID(charID(1), "human", "hat"), world.ParentComponentID); p.Entity != charID(1) {
		t.Errorf("the hat follows %v", p.Entity)
	}
	if got := g.weight(1, "plain", "blink"); got != 0.5 {
		t.Errorf("it blinks by %v", got)
	}
}

// Whatever happens to characters, after a tick each has the pieces of its
// preset, with the weights at its cursor, and nothing else is there.
func TestRandomLives(t *testing.T) {
	cfg := testConfig(t)
	want := map[string]int{"guide": 8, "guard": 7, "broken": 0, "ghost": 0, "": 0}
	names := []string{"guide", "guard", "broken", "ghost", ""}
	scripts := []string{"rise", "talk", "spots", "nothing", ""}
	for seed := range uint64(8) {
		g := newTestRig(t, cfg, scene)
		r := rand.New(rand.NewPCG(seed, 1))
		for range 120 {
			for range r.IntN(3) {
				n := r.IntN(6)
				if _, ok := g.s.Lookup(charID(n)); !ok {
					g.add(n, names[r.IntN(len(names))], scripts[r.IntN(len(scripts))])
					continue
				}
				switch r.IntN(6) {
				case 0:
					g.destroy(charID(n))
				case 1, 2:
					g.char(n).Preset = text(names[r.IntN(len(names))])
				case 3:
					g.char(n).Script = text(scripts[r.IntN(len(scripts))])
				case 4:
					g.char(n).Seek(r.Uint64N(90))
				case 5:
					g.char(n).Playing, g.char(n).Loop = r.IntN(2) == 0, r.IntN(2) == 0
				}
			}
			g.tick(1)
			total := 0
			for n := range 6 {
				if _, ok := g.s.Lookup(charID(n)); !ok {
					continue
				}
				ch := *g.char(n)
				total += 1 + want[ch.Preset.String()]
				if got := len(g.pieces(n)); got != want[ch.Preset.String()] {
					t.Fatalf("seed %d: %q has %d pieces", seed, ch.Preset, got)
				}
				var face characters.Frame
				if !g.cast().Frame(charID(n), &face) {
					continue
				}
				head := map[string]string{"guide": "plain", "guard": "frill"}[ch.Preset.String()]
				for _, w := range face.Weights {
					if got := g.weight(n, head, w.Morph); got != float32(w.Value) {
						t.Fatalf("seed %d: %q at %d of %q has %s at %v, want %v", seed, ch.Preset, ch.Cursor, ch.Script, w.Morph, got, w.Value)
					}
				}
			}
			if g.s.Len() != total {
				t.Fatalf("seed %d: %d entities, want %d", seed, g.s.Len(), total)
			}
		}
	}
}

func TestPieceIDs(t *testing.T) {
	seen := map[uuid.UUID]string{}
	for n := range 40 {
		for _, rig := range []string{"human", "horse"} {
			for _, name := range []string{"head", "body"} {
				for kind, id := range []uuid.UUID{PartID(charID(n), rig, name), JointID(charID(n), rig, name)} {
					what := fmt.Sprint(n, rig, name, kind)
					if seen[id] != "" {
						t.Fatalf("%s and %s are both %s", what, seen[id], id)
					}
					seen[id] = what
				}
			}
		}
	}
}

func TestTicks(t *testing.T) {
	f := &performance{end: second}
	for _, rate := range []int{1, 30, 60, 144, 10_000} {
		if got := ticks(second, rate); got != uint64(rate) {
			t.Errorf("a second at %d Hz is %d ticks", rate, got)
		}
		if got := ticks(second+1, rate); got != uint64(rate)+1 {
			t.Errorf("a nanosecond more at %d Hz is %d ticks", rate, got)
		}
		if got := f.at(uint64(rate), rate); got != second {
			t.Errorf("%d ticks at %d Hz are %v", rate, rate, got)
		}
		if got := f.at(1<<63, rate); got != second {
			t.Errorf("a cursor past all time at %d Hz is %v", rate, got)
		}
	}
	if got := f.at(20, 60); got != second/3 {
		t.Errorf("20 ticks are %v", got)
	}
}

func TestNoAllocsWhenSettled(t *testing.T) {
	g := newTestRig(t, testConfig(t), scene)
	for n := range 20 {
		g.add(n, []string{"guide", "guard"}[n%2], "rise")
		g.char(n).Loop = true
	}
	g.tick(70)
	if n := testing.AllocsPerRun(100, func() {
		g.app.Clock().RequestTicks(1)
		_ = g.app.Frame(0)
	}); n != 0 {
		t.Errorf("a tick allocates %v times", n)
	}
	// Nothing plays: nothing is written, so nothing need be drawn again.
	for n := range 20 {
		g.char(n).Playing = false
	}
	g.tick(2)
	changes := g.s.Changes()
	g.tick(3)
	if got := g.s.Changes(); got != changes {
		t.Errorf("a cast at rest made %d changes", got-changes)
	}
}

// The schema has every field that the state of a character is in.
func TestCharacterFields(t *testing.T) {
	if got, want := len(Character{}.Schema().Fields), reflect.TypeFor[Character]().NumField(); got != want {
		t.Errorf("%d of %d fields have a schema", got, want)
	}
}

// crowd is a hundred characters with a skeleton of 60 joints and a face of
// 52 morphs, all talking.
func crowd(b *testing.B, with plugins) *testRig {
	cfg := testConfig(b)
	extend(&cfg, 60)
	for i := len(cfg.Parts[1].Morphs); i < 52; i++ {
		cfg.Parts[1].Morphs = append(cfg.Parts[1].Morphs, fmt.Sprint("morph", i))
	}
	g := newTestRig(b, cfg, with)
	for n := range 100 {
		g.add(n, "guide", []string{"rise", "talk"}[n%2])
		g.char(n).Loop = true
	}
	g.tick(70)
	return g
}

func BenchmarkPerform100(b *testing.B) {
	g := crowd(b, scene)
	b.ReportAllocs()
	for b.Loop() {
		g.p.tick.tick(nil, g.w, g.s, 60)
	}
}

// BenchmarkTick100 is a whole frame with one tick: the store propagates the
// 6500 pieces too.
func BenchmarkTick100(b *testing.B) {
	g := crowd(b, scene)
	b.ReportAllocs()
	for b.Loop() {
		g.tick(1)
	}
}

// BenchmarkSpawn100 is the tick that builds a hundred characters.
func BenchmarkSpawn100(b *testing.B) {
	g := crowd(b, scene)
	for b.Loop() {
		for _, preset := range []string{"", "guide"} {
			for n := range 100 {
				g.char(n).Preset = text(preset)
			}
			g.tick(1)
		}
	}
}
