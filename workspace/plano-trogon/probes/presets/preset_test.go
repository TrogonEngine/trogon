// Overlay only. Use the SDK's own crowd catalog and the production renderer.
package person_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	assetsplugin "github.com/trogonengine/assets"
	"github.com/trogonengine/characters"
	"github.com/trogonengine/characters/presence"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/world"
	worldplugin "github.com/trogonengine/core/world"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/scenerender"
	"github.com/trogonengine/render/testscene"
	"github.com/trogonengine/render/wgpu"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
)

type poseRecord struct {
	Parts, Joints []string
	Body          world.Transform
	Face          characters.Frame
	Draw          []gfx.MorphWeight
	Palette       uint32
	Skin, Global  string
}
type frameRecord struct {
	Tick   uint64
	State  string
	Actors [2]poseRecord
}

func checksum(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func TestPresetCheckpoint(t *testing.T) {
	dir := os.Getenv("TROGON_PRESET_OUT")
	if dir == "" {
		t.Fatal("missing output directory")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	p := people(t)
	cfg := p.Config()
	cfg.Detail = 0
	names := [2]string{person.Smile, person.Blink}
	cfg.Scripts = make(map[string]characters.Script)
	for _, name := range names {
		cfg.Scripts[name] = characters.Script{Expression: []characters.Track{{Morph: name, Keys: []characters.Key{
			{At: 0, Value: 0}, {At: 2 * time.Second, Value: 1},
		}}}}
	}
	model := cfg.Presets[slices.IndexFunc(cfg.Presets, func(v presence.Preset) bool { return v.ID == "ana" })]
	broken := model
	broken.ID = "missing-head"
	broken.Parts = slices.DeleteFunc(slices.Clone(model.Parts), func(id string) bool { return id == "head.ana" })
	cfg.Presets = append(slices.Clone(cfg.Presets), broken)
	src := assetsplugin.NewMemSource()
	for _, b := range p.Assets {
		must(src.Put(b))
	}
	const width, height = 960, 540
	app := core.NewApp(wgpu.NewPlugin(wgpu.Config{}), render.NewPlugin(render.Config{}), worldplugin.New(),
		assetsplugin.NewPlugin(assetsplugin.Config{Source: src}), scenerender.New(scenerender.Config{Width: width, Height: height}), presence.New(cfg))
	must(app.Start())
	defer func() { must(app.Shutdown()) }()
	app.Clock().SetPaused(true)
	w, err := app.CreateWorld(core.WorldConfig{Name: "twins", Mode: core.WorldPlay})
	must(err)
	s, _ := world.StoreOf(w)
	cast, _ := presence.Of(w)
	spawn := func(id uuid.UUID, at mgl32.Vec3, rot mgl32.Quat, kind core.ComponentID) any {
		e, err := s.Spawn(id)
		must(err)
		tr, err := s.Add(e, world.TransformComponentID)
		must(err)
		*tr.(*world.Transform) = world.Transform{Position: at, Rotation: rot, Scale: mgl32.Vec3{1, 1, 1}}
		v, err := s.Add(e, kind)
		must(err)
		return v
	}
	ids := [2]uuid.UUID{{9, 10}, {9, 11}}
	for i, id := range ids {
		c := spawn(id, mgl32.Vec3{float32(i)*.58 - .29, 0, 0}, mgl32.QuatIdent(), presence.CharacterComponentID).(*presence.Character)
		c.Preset, c.Script = core.MustText(model.ID), core.MustText(names[i])
	}
	badID := uuid.UUID{9, 12}
	bad := spawn(badID, mgl32.Vec3{}, mgl32.QuatIdent(), presence.CharacterComponentID).(*presence.Character)
	bad.Preset = core.MustText(broken.ID)
	err = cast.Err(badID)
	if err == nil || !strings.Contains(err.Error(), badID.String()) || !strings.Contains(err.Error(), broken.ID) ||
		!strings.Contains(err.Error(), `missing part for slot "head"`) || app.Clock().Tick() != 0 {
		t.Fatalf("before draw: %v", err)
	}
	t.Log("before first frame:", err)
	eye := mgl32.Vec3{0, 1.62, 1.65}
	cam := spawn(uuid.UUID{9, 1}, eye, testscene.LookRotation(eye, mgl32.Vec3{0, 1.49, 0}), gfx.CameraComponentID).(*gfx.Camera)
	cam.FovY, cam.Near, cam.Clear = mgl32.DegToRad(25), .05, mgl32.Vec4{.18, .26, .34, 1}
	sun := spawn(uuid.UUID{9, 2}, mgl32.Vec3{}, mgl32.QuatBetweenVectors(mgl32.Vec3{0, 0, -1}, mgl32.Vec3{-.4, -1, -.65}.Normalize()), gfx.SunComponentID).(*gfx.Sun)
	sun.Color, sun.Ambient = testscene.Sun().Color, testscene.Sun().Ambient*2.5
	tick := func() {
		app.Clock().RequestTicks(1)
		must(app.Frame(time.Second / 60))
	}
	for range 40 {
		tick()
		time.Sleep(time.Millisecond * 4)
	}
	lookup := func(id uuid.UUID) world.Entity {
		e, ok := s.Lookup(id)
		if !ok {
			t.Fatalf("missing entity %v", id)
		}
		return e
	}
	capture := func(file string) {
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		must(app.MustResource[gfx.Renderer]().ReadView(0, img.Pix))
		f, err := os.Create(filepath.Join(dir, file+".png"))
		must(err)
		must(png.Encode(f, img))
		must(f.Close())
	}
	snap := func() frameRecord {
		tick := app.Clock().Tick()
		row := frameRecord{Tick: tick, State: fmt.Sprintf("%016x", w.StateHash())}
		packet, ok := app.MustResource[*gfx.Packets]().Front()
		if !ok || len(packet.Palettes) != 2 || packet.Tick != tick {
			t.Fatalf("tick %d: unexpected frame or palettes", tick)
		}
		for _, part := range model.Parts {
			if _, ok := s.Lookup(presence.PartID(badID, model.Rig, part)); ok {
				t.Fatal("refused character spawned a part")
			}
		}
		for i, id := range ids {
			a := &row.Actors[i]
			must(cast.Err(id))
			actor := lookup(id)
			a.Body = *s.Get(actor, world.TransformComponentID).(*world.Transform)
			cursor := s.Get(actor, presence.CharacterComponentID).(*presence.Character).Cursor
			if cursor != tick-1 || !cast.Frame(id, &a.Face) {
				t.Fatalf("tick %d: cursor %d", tick, cursor)
			}
			want := float64(cursor) / 120
			found := false
			for _, weight := range a.Face.Weights {
				expected := 0.0
				if weight.Morph == names[i] {
					expected = want
					found = true
				}
				if !(math.Abs(weight.Value-expected) < 1e-7) {
					t.Fatalf("tick %d: %v, wanted %v", tick, weight, expected)
				}
			}
			if !found {
				t.Fatal("missing face control")
			}
			var globals []world.GlobalTransform
			joints := cast.Joints(id, nil)
			if len(joints) != len(p.Rig.Joints) {
				t.Fatal("incomplete skeleton")
			}
			for j, joint := range joints {
				key := presence.JointID(id, model.Rig, p.Rig.Joints[j].Name)
				if s.ID(joint) != key {
					t.Fatalf("missing joint %v", key)
				}
				a.Joints = append(a.Joints, key.String())
				globals = append(globals, *s.Get(joint, world.GlobalTransformComponentID).(*world.GlobalTransform))
			}
			a.Global = checksum(globals)
			for _, part := range model.Parts {
				key := presence.PartID(id, model.Rig, part)
				piece := s.Get(lookup(key), presence.PieceComponentID).(*presence.Piece)
				if piece.Name.String() != part || piece.Character != id || piece.Kind != presence.PartPiece {
					t.Fatalf("bad part %v", piece)
				}
				a.Parts = append(a.Parts, key.String())
				draws := 0
				for _, in := range packet.Instances {
					if in.Entity != key {
						continue
					}
					draws++
					if in.Palette == 0 || in.Mesh == 0 || a.Palette != 0 && a.Palette != in.Palette {
						t.Fatalf("bad palette %d for %s", in.Palette, part)
					}
					a.Palette = in.Palette
					if pos := (mgl32.Vec3{in.Transform[12], in.Transform[13], in.Transform[14]}); pos != a.Body.Position {
						t.Fatalf("instance %s at %v, body at %v", part, pos, a.Body.Position)
					}
					if part == "head.ana" {
						a.Draw = slices.Clone(packet.Morphs[in.Morphs.First : in.Morphs.First+in.Morphs.Count])
						target := slices.Index(person.Morphs(), names[i])
						if len(a.Draw) != 1 || int(a.Draw[0].Target) != target || !(math.Abs(float64(a.Draw[0].Weight)-want) < 1e-6) {
							t.Fatalf("tick %d: %s target %d, weights %v, expected %f", tick, part, target, a.Draw, want)
						}
					}
				}
				if draws == 0 {
					t.Fatalf("no draw for %s at tick %d", part, tick)
				}
			}
			pal := packet.Palettes[a.Palette-1]
			if int(pal.Count) != len(joints) {
				t.Fatal("incomplete draw palette")
			}
			skin := packet.Joints[pal.First : pal.First+pal.Count]
			// The body has identity rotation and scale. Check each uploaded
			// joint against its world placement and its own inverse bind.
			for j, g := range globals {
				d := g.Position.Sub(a.Body.Position)
				model := mgl32.Translate3D(d[0], d[1], d[2]).Mul4(g.Rotation.Normalize().Mat4()).
					Mul4(mgl32.Scale3D(g.Scale[0], g.Scale[1], g.Scale[2]))
				want := model.Mul4(p.Rig.Joints[j].InverseBind)
				for n, v := range skin[j] {
					if !(math.Abs(float64(v-want[n])) < 1e-5) {
						t.Fatalf("tick %d actor %d joint %d entry %d: got %g want %g", tick, i, j, n, v, want[n])
					}
				}
			}
			a.Skin = checksum(skin)
		}
		a, b := row.Actors[0], row.Actors[1]
		if a.Palette == b.Palette || a.Skin == b.Skin || a.Body.Position == b.Body.Position {
			t.Fatal("shared pose or position")
		}
		return row
	}
	saved, err := w.CheckpointResources()
	must(err)
	checkpoint := w.StateHash()
	var reference [80]string
	for pass, label := range []string{"first", "restored"} {
		if pass == 1 {
			must(w.RestoreResources(saved))
			app.Clock().Restore(40)
			if w.StateHash() != checkpoint {
				t.Fatal("checkpoint hash mismatch")
			}
		}
		f, err := os.Create(filepath.Join(dir, label+".jsonl"))
		must(err)
		enc := json.NewEncoder(f)
		for step := range 80 {
			for i, id := range ids {
				sign := float32(1 - 2*i)
				root := s.Get(lookup(id), world.TransformComponentID).(*world.Transform)
				root.Position[2] += sign * .0006
				head := lookup(presence.JointID(id, model.Rig, "head"))
				joint := s.Get(head, world.TransformComponentID).(*world.Transform)
				joint.Rotation = mgl32.QuatRotate(sign*float32(step+1)*.002, mgl32.Vec3{0, 1, 0})
			}
			s.Touch()
			tick()
			row := snap()
			must(enc.Encode(row))
			// A palette number is an index into this frame's array. Restore
			// can reorder entities. Keep both raw indices in the trace and
			// compare the actual matrices addressed by each named part.
			for i := range row.Actors {
				row.Actors[i].Palette = 0
			}
			if pass == 0 {
				reference[step] = checksum(row)
			} else if checksum(row) != reference[step] {
				t.Fatalf("replayed pose changed at tick %d", row.Tick)
			}
			if step == 79 {
				capture(label)
			}
		}
		must(f.Close())
	}
	t.Logf("preset %s, %d parts, %d joints per actor, tick 41 through 120", model.ID, len(model.Parts), len(p.Rig.Joints))
}
