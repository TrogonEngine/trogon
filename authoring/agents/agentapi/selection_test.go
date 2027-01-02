//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"math"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

const selWorld = "edit:room1"

// placed spawns an entity of the world store.
func placed(n int, name string, parent uuid.UUID, pos [3]float32, rot [4]float32, scale [3]float32) agent.BatchCommand {
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	return agent.BatchCommand{Op: agent.OpSpawn, Entity: id(n), Name: name, Parent: parent, Components: map[string]map[string]json.RawMessage{
		"world.transform": {"position": raw(pos), "rotation": raw(rot), "scale": raw(scale)}}}
}

var upright = [4]float32{0, 0, 0, 1}

func selectedIDs(es []agent.SelectedEntity) []uuid.UUID {
	out := []uuid.UUID{}
	for _, e := range es {
		out = append(out, e.Entity)
	}
	return out
}

// selectionRoom has three unit cubes in a row and a session to pick them.
func selectionRoom(t *testing.T, cfg agentapi.Config, extra ...core.Plugin) (*harness, *client) {
	t.Helper()
	h := newHarness(t, cfg, append(extra, store.NewPlugin())...)
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: selWorld}, nil)
	one := [3]float32{1, 1, 1}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: selWorld, Commands: []agent.BatchCommand{
		placed(1, "left", uuid.UUID{}, [3]float32{-3, 0, 0}, upright, one),
		placed(2, "middle", uuid.UUID{}, [3]float32{0, 0, 0}, upright, one),
		placed(3, "right", uuid.UUID{}, [3]float32{3, 0, 0}, upright, one),
	}}, nil)
	return h, c
}

func TestSelectionSet(t *testing.T) {
	human := []uuid.UUID{id(3), id(99)}
	h, c := selectionRoom(t, agentapi.Config{HumanSelection: func(*core.World) []uuid.UUID { return human }})
	cam := &agent.Camera{Eye: [3]float32{0, 0, 10}}
	for _, step := range []struct {
		name string
		prm  agent.SelectionSetParams
		want []uuid.UUID
	}{
		{"replace, without repeats", agent.SelectionSetParams{Entities: []uuid.UUID{id(2), id(1), id(2)}}, []uuid.UUID{id(2), id(1)}},
		{"add", agent.SelectionSetParams{Mode: "add", Entities: []uuid.UUID{id(1), id(3)}}, []uuid.UUID{id(2), id(1), id(3)}},
		{"remove", agent.SelectionSetParams{Mode: "remove", Entities: []uuid.UUID{id(2)}}, []uuid.UUID{id(1), id(3)}},
		{"toggle", agent.SelectionSetParams{Mode: "toggle", Entities: []uuid.UUID{id(3), id(2)}}, []uuid.UUID{id(1), id(2)}},
		{"pixel", agent.SelectionSetParams{At: &[2]int{100, 50}, Camera: cam, Width: 200, Height: 100}, []uuid.UUID{id(2)}},
		{"background pixel added", agent.SelectionSetParams{Mode: "add", At: &[2]int{100, 2}, Width: 200, Height: 100}, []uuid.UUID{id(2)}},
		{"rectangle over the right half", agent.SelectionSetParams{Rect: &agent.Rect{X: 90, Y: 0, W: 110, H: 100}, Width: 200, Height: 100}, []uuid.UUID{id(2), id(3)}},
		{"clear", agent.SelectionSetParams{}, []uuid.UUID{}},
	} {
		step.prm.World = selWorld
		var res agent.SelectionResult
		c.ok(agent.MethodSelectionSet, step.prm, &res)
		if got := selectedIDs(res.Selection); !slices.Equal(got, step.want) {
			t.Errorf("%s: selected %v, want %v", step.name, got, step.want)
		}
		if step.prm.At != nil && res.Method != "bounds" {
			t.Errorf("%s: method %q", step.name, res.Method)
		}
		if res.Revision != 1 {
			t.Errorf("%s: selecting moved the world to revision %d", step.name, res.Revision)
		}
	}

	// Another session sees the human's selection, without entities that do
	// not exist, and the first agent's.
	c.ok(agent.MethodSelectionSet, agent.SelectionSetParams{World: selWorld, Entities: []uuid.UUID{id(1)}}, nil)
	var res agent.SelectionResult
	b := h.session("b", tokenB)
	b.ok(agent.MethodSelectionGet, agent.SelectionGetParams{World: selWorld}, &res)
	if len(res.Selection) != 0 || len(res.Human) != 1 || res.Human[0].Name.Text != "right" || *res.Human[0].Min != [3]float32{2.5, -.5, -.5} {
		t.Errorf("get: %+v", res)
	}
	if len(res.Others) != 1 || res.Others[0].AgentID.Text != "a" || !slices.Equal(res.Others[0].Entities, []uuid.UUID{id(1)}) {
		t.Errorf("others: %+v", res.Others)
	}

	// A deleted entity leaves the selection.
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: selWorld, Commands: []agent.BatchCommand{{Op: agent.OpDespawn, Entity: id(1)}}}, nil)
	c.ok(agent.MethodSelectionGet, agent.SelectionGetParams{World: selWorld}, &res)
	if len(res.Selection) != 0 {
		t.Errorf("a deleted entity is selected: %+v", res.Selection)
	}

	for _, bad := range []struct {
		prm  agent.SelectionSetParams
		code core.ErrorCode
	}{
		{agent.SelectionSetParams{World: selWorld, Mode: "invert"}, core.CodeInvalid},
		{agent.SelectionSetParams{World: selWorld, Entities: []uuid.UUID{id(2)}, At: &[2]int{1, 1}}, core.CodeInvalid},
		{agent.SelectionSetParams{World: selWorld, At: &[2]int{320, 1}}, core.CodeInvalid},
		{agent.SelectionSetParams{World: selWorld, Rect: &agent.Rect{X: 1, Y: 1}}, core.CodeInvalid},
		{agent.SelectionSetParams{World: selWorld, Entities: []uuid.UUID{id(42)}}, core.CodeNotFound},
		{agent.SelectionSetParams{World: "edit:none", Entities: []uuid.UUID{id(2)}}, core.CodeNotFound},
		{agent.SelectionSetParams{World: selWorld, Entities: make([]uuid.UUID, agent.MaxSelection+1)}, core.CodeQuota},
	} {
		c.fail(agent.MethodSelectionSet, bad.prm, bad.code)
	}
}

// idRenderer draws nothing and answers every pixel with one entity.
type idRenderer struct {
	fakeRenderer
	id uuid.UUID
}

func (r *idRenderer) ReadIDs(p *gfx.FramePacket) (*gfx.IDBuffer, error) {
	v := p.Views[0]
	b := &gfx.IDBuffer{Width: int(v.Width), Height: int(v.Height), Pixels: make([]byte, v.Width*v.Height*4), Entities: []uuid.UUID{r.id}}
	b.Pixels[(7*b.Width+5)*4] = 1 // the entity is drawn at (5, 7) only
	return b, nil
}

type idRendererPlugin struct {
	rendererPlugin
	r *idRenderer
}

func (p idRendererPlugin) Init(app *core.App) error {
	app.SetResource[gfx.Renderer](p.r)
	return nil
}

// A pixel selects what is drawn there, not the box in front of it.
func TestSelectionSetReadsPixels(t *testing.T) {
	_, c := selectionRoom(t, agentapi.Config{Scene: func(_ *core.World, _ agentapi.Entities, dst *gfx.FramePacket) error {
		dst.Instances = make([]gfx.Instance, 1)
		return nil
	}}, idRendererPlugin{r: &idRenderer{id: id(3)}})
	for _, tc := range []struct {
		at   [2]int
		want []uuid.UUID
	}{{[2]int{5, 7}, []uuid.UUID{id(3)}}, {[2]int{50, 25}, []uuid.UUID{}}} {
		var res agent.SelectionResult
		c.ok(agent.MethodSelectionSet, agent.SelectionSetParams{World: selWorld, At: &tc.at, Width: 100, Height: 50}, &res)
		if got := selectedIDs(res.Selection); !slices.Equal(got, tc.want) || res.Method != "ids" {
			t.Errorf("pixel %v: %v by %q, want %v", tc.at, got, res.Method, tc.want)
		}
	}
}

// globals reads world placements on the App goroutine.
func globals(t *testing.T, h *harness, ids ...uuid.UUID) []world.GlobalTransform {
	t.Helper()
	out := make([]world.GlobalTransform, len(ids))
	onApp(t, h, func() {
		w, _ := h.app.World(selWorld)
		st, _ := world.StoreOf(w)
		for i, id := range ids {
			e, _ := st.Lookup(id)
			out[i], _ = world.WorldTransform(st, e)
		}
	})
	return out
}

func near(a, b mgl32.Vec3) bool { return a.Sub(b).Len() < 1e-4 }

func TestSelectionTransform(t *testing.T) {
	h, c := selectionRoom(t, agentapi.Config{})
	s2 := float32(math.Sqrt2 / 2)
	// 4 is a turned, scaled and moved parent of 5.
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: selWorld, Commands: []agent.BatchCommand{
		placed(4, "cart", uuid.UUID{}, [3]float32{10, 0, 0}, [4]float32{0, s2, 0, s2}, [3]float32{2, 2, 2}),
		placed(5, "crate", id(4), [3]float32{1, 1, 0}, upright, [3]float32{1, 1, 1}),
	}}, nil)
	move := func(prm agent.SelectionTransformParams) agent.SelectionTransformResult {
		t.Helper()
		prm.World = selWorld
		var res agent.SelectionTransformResult
		c.ok(agent.MethodSelectionTransform, prm, &res)
		return res
	}

	// Twice as large about the middle of the two: 1 and 3 stand 6 apart,
	// then 12, around the same centre.
	double := &[3]float32{2, 2, 2}
	res := move(agent.SelectionTransformParams{Entities: []uuid.UUID{id(1), id(3)}, Scale: double, IdempotencyKey: "grow"})
	g := globals(t, h, id(1), id(3))
	if !near(g[0].Position, mgl32.Vec3{-6, 0, 0}) || !near(g[1].Position, mgl32.Vec3{6, 0, 0}) || !near(g[0].Scale, *double) {
		t.Errorf("scaled: %+v", g)
	}
	if !res.Applied || res.Fields != 4 || res.Revision == 0 || *res.Selection[0].Min != [3]float32{-7, -1, -1} {
		t.Errorf("scale result: %+v", res)
	}
	// A retry answers the first result and moves nothing.
	again := move(agent.SelectionTransformParams{Entities: []uuid.UUID{id(1), id(3)}, Scale: double, IdempotencyKey: "grow"})
	if !again.Replayed || again.Batch != res.Batch || globals(t, h, id(1))[0] != g[0] {
		t.Errorf("retry: %+v", again)
	}

	// The entities named became the selection; a quarter turn about Y
	// swings them around its centre.
	move(agent.SelectionTransformParams{Rotate: &[4]float32{0, s2, 0, s2}, Translate: [3]float32{0, 1, 0}})
	g = globals(t, h, id(1), id(3))
	if !near(g[0].Position, mgl32.Vec3{0, 1, 6}) || !near(g[1].Position, mgl32.Vec3{0, 1, -6}) || !near(g[0].Rotation.Rotate(mgl32.Vec3{1, 0, 0}), mgl32.Vec3{0, 0, -1}) {
		t.Errorf("turned: %+v", g)
	}

	// Under a turned, scaled parent the motion is still in world axes.
	before := globals(t, h, id(5))[0]
	move(agent.SelectionTransformParams{Entities: []uuid.UUID{id(5)}, Translate: [3]float32{1, 2, 3}, Rotate: &[4]float32{s2, 0, 0, s2}, Pivot: agent.PivotEach})
	after := globals(t, h, id(5))[0]
	if turn := (mgl32.Quat{V: mgl32.Vec3{s2, 0, 0}, W: s2}); !near(after.Position, before.Position.Add(mgl32.Vec3{1, 2, 3})) ||
		!near(after.Rotation.Rotate(mgl32.Vec3{0, 1, 0}), turn.Mul(before.Rotation).Rotate(mgl32.Vec3{0, 1, 0})) {
		t.Errorf("child: %+v, then %+v", before, after)
	}
	// A selected parent carries its selected child once.
	before = after
	if res := move(agent.SelectionTransformParams{Entities: []uuid.UUID{id(5), id(4)}, Translate: [3]float32{0, 5, 0}}); res.Fields != 1 || len(res.Selection) != 2 {
		t.Errorf("carried: %+v", res)
	}
	if after = globals(t, h, id(5))[0]; !near(after.Position, before.Position.Add(mgl32.Vec3{0, 5, 0})) {
		t.Errorf("the child moved from %v to %v", before.Position, after.Position)
	}

	// Unequal factors stretch each entity along its own axes, in place.
	move(agent.SelectionTransformParams{Entities: []uuid.UUID{id(2)}, Scale: &[3]float32{3, 1, 1}, Pivot: agent.PivotEach})
	if g := globals(t, h, id(2))[0]; g.Scale != (mgl32.Vec3{3, 1, 1}) || g.Position != (mgl32.Vec3{}) {
		t.Errorf("stretched: %+v", g)
	}
	// About a point.
	move(agent.SelectionTransformParams{Entities: []uuid.UUID{id(2)}, Scale: double, PivotAt: &[3]float32{-1, 0, 0}})
	if g := globals(t, h, id(2))[0]; !near(g.Position, mgl32.Vec3{1, 0, 0}) {
		t.Errorf("about a point: %+v", g)
	}

	dry := move(agent.SelectionTransformParams{Entities: []uuid.UUID{id(2)}, Translate: [3]float32{9, 0, 0}, DryRun: true})
	if dry.Applied || len(dry.Diff) != 1 || globals(t, h, id(2))[0].Position[0] != 1 {
		t.Errorf("dry run: %+v", dry)
	}

	for name, bad := range map[string]agent.SelectionTransformParams{
		"nothing to do":     {},
		"sheared group":     {Scale: &[3]float32{2, 1, 1}},
		"zero scale":        {Scale: &[3]float32{0, 0, 0}},
		"not a rotation":    {Rotate: &[4]float32{1, 1, 0, 0}},
		"unknown pivot":     {Scale: double, Pivot: "middle"},
		"two pivots":        {Scale: double, Pivot: agent.PivotEach, PivotAt: &[3]float32{}},
		"out of range":      {Translate: [3]float32{math.MaxFloat32, 0, 0}, Scale: &[3]float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}, PivotAt: &[3]float32{-9, 0, 0}},
		"same key, changed": {Translate: [3]float32{1, 0, 0}, IdempotencyKey: "grow"},
	} {
		bad.World = selWorld
		if e := c.fail(agent.MethodSelectionTransform, bad, core.CodeInvalid); e.Message == "" {
			t.Errorf("%s: no message", name)
		}
	}
	c.ok(agent.MethodSelectionSet, agent.SelectionSetParams{World: selWorld}, nil)
	c.fail(agent.MethodSelectionTransform, agent.SelectionTransformParams{World: selWorld, Scale: double}, core.CodeInvalid) // nothing selected
	h.session("reader", tokenR).fail(agent.MethodSelectionTransform, agent.SelectionTransformParams{World: selWorld, Entities: []uuid.UUID{id(2)}, Scale: double}, core.CodeDenied)
}

// The host sees who is in a world, what they selected and what they last
// changed, until their session ends.
func TestPresence(t *testing.T) {
	h, c := selectionRoom(t, agentapi.Config{})
	find := func() agentapi.Presence {
		t.Helper()
		ps := h.p.Presence(selWorld)
		if len(ps) != 1 {
			t.Fatalf("presence: %+v", ps)
		}
		return ps[0]
	}
	v := h.p.PresenceVersion()
	if p := find(); p.AgentID != "a" || len(p.Edited) != 3 || p.EditedAt.IsZero() || p.Active.IsZero() || len(p.Selection) != 0 {
		t.Errorf("after a batch: %+v", p)
	}
	c.ok(agent.MethodSelectionSet, agent.SelectionSetParams{World: selWorld, Entities: []uuid.UUID{id(1)}}, nil)
	c.ok(agent.MethodSelectionTransform, agent.SelectionTransformParams{World: selWorld, Entities: []uuid.UUID{id(2)}, Translate: [3]float32{1, 0, 0}}, nil)
	p := find()
	if !slices.Equal(p.Selection, []uuid.UUID{id(2)}) || !slices.Equal(p.Edited, []uuid.UUID{id(2)}) {
		t.Errorf("after a transform: %+v", p)
	}
	// Without a label of its own a transform is named after what it does.
	if p.Label != "Move" {
		t.Errorf("label %q", p.Label)
	}
	c.ok(agent.MethodSelectionTransform, agent.SelectionTransformParams{World: selWorld, Translate: [3]float32{1, 0, 0},
		Rotate: &[4]float32{0, 0, 0, 1}, Scale: &[3]float32{2, 2, 2}}, nil)
	if got := find().Label; got != "Move, rotate and scale" {
		t.Errorf("label %q", got)
	}
	if h.p.PresenceVersion() == v {
		t.Error("the version did not change")
	}
	if err := h.p.Pause(p.Session, true); err != nil || !find().Paused {
		t.Errorf("paused: %v %+v", err, find())
	}
	c.fail(agent.MethodSelectionSet, agent.SelectionSetParams{World: selWorld}, core.CodeBusy)
	if err := h.p.Pause(p.Session, false); err != nil {
		t.Fatal(err)
	}
	v = h.p.PresenceVersion()
	c.ok(agent.MethodSessionClose, struct{}{}, nil)
	if ps := h.p.Presence(selWorld); len(ps) != 0 || h.p.PresenceVersion() == v {
		t.Errorf("a closed session is present: %+v", ps)
	}
}

// Merges and undos into the human's document are shown as edits too.
func TestPresenceOfMerge(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, store.NewPlugin())
	openDoc(t, h)
	c := h.session("a", tokenA)
	const doc = "edit:room.scene"
	c.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: doc, Workspace: "ws:1"}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:1", Commands: []agent.BatchCommand{setDoor(3)}}, nil)
	for _, p := range h.p.Presence(doc) {
		if len(p.Edited) > 0 {
			t.Errorf("a workspace edit shows in the document: %+v", p)
		}
	}
	c.ok(agent.MethodWorkspaceMerge, agent.MergeParams{World: "ws:1", IdempotencyKey: "m", Discard: true}, nil)
	ps := h.p.Presence(doc)
	if len(ps) != 1 || !slices.Equal(ps[0].Edited, []uuid.UUID{uuid.MustParse(wsDoor)}) {
		t.Errorf("after the merge: %+v", ps)
	}
	if ps := h.p.Presence("ws:1"); len(ps) != 0 {
		t.Errorf("presence in a discarded workspace: %+v", ps)
	}
}
