//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestEntityGet(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	a := h.session("a", tokenA)
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	a.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: room()}, nil)
	c := h.session("reader", tokenR) // the read scope is enough

	// Without a mask, every component's fields, encoded as world.tree does.
	var got agent.EntityGetResult
	c.ok(agent.MethodEntityGet, agent.EntityGetParams{World: "edit:room1", Entity: id(6)}, &got)
	var tree agent.TreeResult
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: "edit:room1", Components: []string{"test.transform", "test.shape"}}, &tree)
	want, _ := json.Marshal(tree.Entities[5])
	if b, _ := json.Marshal(got.Entity); string(b) != string(want) {
		t.Errorf("entity.get %s\nworld.tree %s", b, want)
	}
	if got.Revision != 1 || got.SchemaEpoch == "" || got.Entity.Name.Source != "entity.name" || got.Entity.Parent != id(1) {
		t.Errorf("entity.get %+v", got)
	}
	// A mask returns only its components; one the entity lacks is absent.
	got = agent.EntityGetResult{}
	c.ok(agent.MethodEntityGet, agent.EntityGetParams{World: "edit:room1", Entity: id(6), Components: []string{"test.shape", "test.health", "test.shape"}}, &got)
	if len(got.Entity.Values) != 1 || got.Entity.Values["test.shape"] == nil || len(got.Entity.Components) != 2 {
		t.Errorf("masked %+v", got.Entity)
	}

	if e := c.fail(agent.MethodEntityGet, agent.EntityGetParams{World: "edit:room1", Entity: id(99)}, core.CodeNotFound); !strings.Contains(e.Message, id(99).String()) || e.Data.Revision != 1 {
		t.Errorf("unknown entity: %v %+v", e, e.Data)
	}
	c.fail(agent.MethodEntityGet, agent.EntityGetParams{World: "edit:room1"}, core.CodeInvalid)
	c.fail(agent.MethodEntityGet, agent.EntityGetParams{World: "edit:none", Entity: id(1)}, core.CodeNotFound)
	c.fail(agent.MethodEntityGet, agent.EntityGetParams{World: "edit:room1", Entity: id(1), Components: []string{"nope"}}, core.CodeInvalid)
	c.fail(agent.MethodEntityGet, map[string]any{"world": "edit:room1", "entity": "x"}, core.CodeInvalid)
	c.fail(agent.MethodEntityGet, map[string]any{"bogus": 1}, core.CodeInvalid)
}

func TestEntityFind(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	a := h.session("a", tokenA)
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	a.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: append(room(), agent.BatchCommand{
		Op: agent.OpSpawn, Entity: id(7), Name: "Lampshade", Components: map[string]map[string]json.RawMessage{"test.health": {}}})}, nil)
	c := h.session("reader", tokenR)
	east := &agent.Bounds{Min: [3]float32{4, 0, -9}, Max: [3]float32{9, 9, 9}}
	for _, tt := range []struct {
		name string
		prm  agent.EntityFindParams
		want []int
	}{
		{"part of a name, any case", agent.EntityFindParams{Name: "LAMP"}, []int{6, 7}},
		{"component", agent.EntityFindParams{With: []string{"test.health"}}, []int{7}},
		{"all components", agent.EntityFindParams{With: []string{"test.shape", "test.transform"}}, []int{1, 2, 3, 4, 5, 6}},
		{"bounds, a shared face included", agent.EntityFindParams{Bounds: east}, []int{1, 2, 3, 4}},
		{"name and bounds", agent.EntityFindParams{Name: "wall", Bounds: east}, []int{2, 3, 4}},
		{"all three", agent.EntityFindParams{Name: "wall east", With: []string{"test.shape"}, Bounds: east}, []int{4}},
		{"outside on one axis", agent.EntityFindParams{Name: "lamp", Bounds: &agent.Bounds{Min: [3]float32{0, 9, 0}, Max: [3]float32{0, 9, 0}}}, nil},
		{"none", agent.EntityFindParams{Name: "door"}, nil},
	} {
		tt.prm.World = "edit:room1"
		var got agent.EntityFindResult
		c.ok(agent.MethodEntityFind, tt.prm, &got)
		var want []uuid.UUID
		for _, n := range tt.want {
			want = append(want, id(n))
		}
		if ids := entityIDs(got.Entities); !slices.Equal(ids, want) || got.Truncated || got.NextCursor != "" || got.Revision != 1 {
			t.Errorf("%s: %v, want %v (%+v)", tt.name, ids, want, got.Meta)
		}
	}
	// The mask works as world.tree's.
	var got agent.EntityFindResult
	c.ok(agent.MethodEntityFind, agent.EntityFindParams{World: "edit:room1", Name: "lamp", Components: []string{"test.shape"}}, &got)
	if len(got.Entities) != 2 || got.Entities[0].Values["test.shape"] == nil || got.Entities[1].Values != nil {
		t.Errorf("masked %+v", got.Entities)
	}

	for name, prm := range map[string]any{
		"no filter":         agent.EntityFindParams{World: "edit:room1"},
		"long name":         agent.EntityFindParams{World: "edit:room1", Name: strings.Repeat("x", 129)},
		"negative limit":    agent.EntityFindParams{World: "edit:room1", Name: "x", Limit: -1},
		"unknown component": agent.EntityFindParams{World: "edit:room1", With: []string{"nope"}},
		"unknown in mask":   agent.EntityFindParams{World: "edit:room1", Name: "x", Components: []string{"nope"}},
		"empty box":         agent.EntityFindParams{World: "edit:room1", Bounds: &agent.Bounds{Min: [3]float32{1, 0, 0}}},
		"bad cursor":        agent.EntityFindParams{World: "edit:room1", Name: "x", Cursor: "zzz"},
		"huge number":       json.RawMessage(`{"world":"edit:room1","bounds":{"min":[-1e99,0,0],"max":[1,1,1]}}`),
		"unknown field":     json.RawMessage(`{"world":"edit:room1","sql":"drop"}`),
	} {
		if e := c.fail(agent.MethodEntityFind, prm, core.CodeInvalid); e.Message == "" {
			t.Errorf("%s: no message", name)
		}
	}
	c.fail(agent.MethodEntityFind, agent.EntityFindParams{World: "edit:none", Name: "x"}, core.CodeNotFound)
}

func entityIDs(es []agent.Entity) []uuid.UUID {
	var out []uuid.UUID
	for _, e := range es {
		out = append(out, e.ID)
	}
	return out
}

// TestEntityFindStore: in the world store the bounds follow the parents,
// and the name and parent pseudo components are not filters.
func TestEntityFindStore(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, store.NewPlugin())
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:s"}, nil)
	at := func(n int, parent uuid.UUID) agent.BatchCommand {
		return agent.BatchCommand{Op: agent.OpSpawn, Entity: id(n), Parent: parent, Name: fmt.Sprint("part ", n),
			Components: map[string]map[string]json.RawMessage{"world.transform": {"position": raw([3]float32{10, 0, 0})}}}
	}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:s", Commands: []agent.BatchCommand{at(1, uuid.UUID{}), at(2, id(1))}}, nil)
	var got agent.EntityFindResult
	c.ok(agent.MethodEntityFind, agent.EntityFindParams{World: "edit:s", Bounds: &agent.Bounds{Min: [3]float32{19, 0, 0}, Max: [3]float32{21, 1, 1}}}, &got)
	if ids := entityIDs(got.Entities); !slices.Equal(ids, []uuid.UUID{id(2)}) {
		t.Errorf("at x 20: %v", ids)
	}
	name := ""
	onApp(t, h, func() {
		if s, ok := h.app.Schemas().Component(world.NameComponentID); ok {
			name = s.Name
		}
	})
	c.fail(agent.MethodEntityFind, agent.EntityFindParams{World: "edit:s", With: []string{name}}, core.CodeInvalid)
}

// TestEntityFindPages is a property test: whatever the page size and the
// byte cap, the pages joined are the brute-force answer, in UUID order.
func TestEntityFindPages(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	h := newHarness(t, agentapi.Config{Limits: agent.Limits{MaxTreePage: 20, MaxResponseBytes: 8192}})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:p"}, nil)
	type ent struct {
		id   uuid.UUID
		name string
		x    float32
	}
	var all []ent
	for _, n := range r.Perm(120) {
		e := ent{id(n + 1), []string{"crate", "Crate lid", "barrel"}[r.IntN(3)], float32(r.IntN(40))}
		all = append(all, e)
		c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:p", Commands: []agent.BatchCommand{box(n+1, e.name, [3]float32{e.x, 0, 0}, [3]float32{1, 1, 1}, uuid.UUID{})}}, nil)
	}
	slices.SortFunc(all, func(a, b ent) int { return a.id.Compare(b.id) })
	for range 20 {
		lo := float32(r.IntN(30))
		b := &agent.Bounds{Min: [3]float32{lo, -1, -1}, Max: [3]float32{lo + 10, 1, 1}}
		var want []uuid.UUID
		for _, e := range all {
			if strings.Contains(strings.ToLower(e.name), "crate") && e.x+0.5 >= b.Min[0] && e.x-0.5 <= b.Max[0] {
				want = append(want, e.id)
			}
		}
		prm := agent.EntityFindParams{World: "ws:p", Name: "crate", Bounds: b, Limit: r.IntN(25), Components: []string{"test.transform", "test.shape"}}
		var got []uuid.UUID
		for {
			var page agent.EntityFindResult
			c.ok(agent.MethodEntityFind, prm, &page)
			if n := len(page.Entities); n > 20 || prm.Limit > 0 && n > prm.Limit || page.Truncated != (page.NextCursor != "") || page.Truncated && n == 0 {
				t.Fatalf("page of %d (limit %d): truncated %v, cursor %q", n, prm.Limit, page.Truncated, page.NextCursor)
			}
			got = append(got, entityIDs(page.Entities)...)
			if prm.Cursor = page.NextCursor; prm.Cursor == "" {
				break
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("bounds %v: %d entities, want %d", b, len(got), len(want))
		}
	}
	// A change moves the revision, so an old cursor conflicts.
	var page agent.EntityFindResult
	c.ok(agent.MethodEntityFind, agent.EntityFindParams{World: "ws:p", Name: "a", Limit: 1}, &page)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:p", Commands: []agent.BatchCommand{{Op: agent.OpDespawn, Entity: id(1)}}}, nil)
	c.fail(agent.MethodEntityFind, agent.EntityFindParams{World: "ws:p", Name: "a", Limit: 1, Cursor: page.NextCursor}, core.CodeConflict)
}

// FuzzEntityFind: no parameters crash the server, and an answer keeps its
// caps and order.
func FuzzEntityFind(f *testing.F) {
	for _, s := range []string{
		`{"world":"edit:f","name":"wall"}`,
		`{"world":"edit:f","with":["test.shape","test.shape"],"components":["test.transform"],"limit":2}`,
		`{"world":"edit:f","bounds":{"min":[-1,-1,-1],"max":[1,1,1]},"cursor":"1.00000000-0000-7000-8000-000000000002"}`,
		`{"world":"edit:f","bounds":{"min":[3e38,0,0],"max":[-3e38,0,0]}}`,
		`{"world":"edit:f","name":"\ud800","limit":-9223372036854775808}`,
	} {
		f.Add([]byte(s))
	}
	s := startFuzzServer(f)
	f.Fuzz(func(t *testing.T, params []byte) {
		if !json.Valid(params) || slices.Contains(params, '\n') {
			return
		}
		resp, err := s.call(agent.MethodEntityFind, params)
		if err != nil {
			t.Fatalf("the connection died: %v", err)
		}
		if resp.Error != nil {
			if resp.Error.Data == nil || resp.Error.Data.Code == core.CodeInternal {
				t.Fatalf("%s: %v", params, resp.Error)
			}
			return
		}
		var res agent.EntityFindResult
		if err := json.Unmarshal(resp.Result, &res); err != nil {
			t.Fatal(err)
		}
		if !slices.IsSortedFunc(res.Entities, func(a, b agent.Entity) int { return a.ID.Compare(b.ID) }) {
			t.Fatalf("%s: out of order", params)
		}
	})
}

// BenchmarkEntityFind finds one entity by name and box among 10,000,
// through the whole call.
func BenchmarkEntityFind(b *testing.B) {
	s := startFuzzServer(b)
	var cmds []agent.BatchCommand
	for n := range 10_000 {
		cmds = append(cmds, box(n+100, fmt.Sprint("crate ", n), [3]float32{float32(n % 100), 0, float32(n / 100)}, [3]float32{.5, .5, .5}, uuid.UUID{}))
	}
	if resp, err := s.call(agent.MethodCmdBatch, raw(agent.BatchParams{World: "edit:f", Commands: cmds})); err != nil || resp.Error != nil {
		b.Fatal(err, resp.Error)
	}
	prm := raw(agent.EntityFindParams{World: "edit:f", Name: "crate 50", Bounds: &agent.Bounds{Min: [3]float32{49, 0, 50}, Max: [3]float32{50, 0, 50}}})
	b.ReportAllocs()
	for b.Loop() {
		if resp, err := s.call(agent.MethodEntityFind, prm); err != nil || resp.Error != nil {
			b.Fatal(err, resp.Error)
		}
	}
}

// TestDiffByteCap: world.diff stops before the response cap at a revision
// boundary, and answers resync_required for a revision that never fits.
func TestDiffByteCap(t *testing.T) {
	h := newHarness(t, agentapi.Config{Limits: agent.Limits{MaxResponseBytes: 12 << 10}})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:d"}, nil)
	spawn := func(from, n int) {
		var cmds []agent.BatchCommand
		for i := range n {
			cmds = append(cmds, box(from+i, "crate", [3]float32{float32(i), 0, 0}, [3]float32{1, 1, 1}, uuid.UUID{}))
		}
		c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:d", Commands: cmds}, nil)
	}
	for i := range 30 {
		spawn(i+1, 1)
	}
	spawn(100, 60) // revision 31, over the cap alone
	spawn(200, 1)
	since, seen := uint64(0), 0
	for since < 30 {
		var d agent.DiffResult
		c.ok(agent.MethodWorldDiff, agent.DiffParams{World: "ws:d", Since: since}, &d)
		if d.ResyncRequired || !d.Truncated || len(d.Changes) == 0 || d.Changes[0].Revision != since+1 {
			t.Fatalf("since %d: %d changes, resync %v, truncated %v", since, len(d.Changes), d.ResyncRequired, d.Truncated)
		}
		for _, ch := range d.Changes {
			if ch.Op == agent.OpSpawn {
				seen++
			}
		}
		since = d.Changes[len(d.Changes)-1].Revision
	}
	if since != 30 || seen != 30 {
		t.Fatal("at revision", since, "after", seen, "spawns")
	}
	var d agent.DiffResult
	c.ok(agent.MethodWorldDiff, agent.DiffParams{World: "ws:d", Since: since, Limit: 1}, &d)
	if !d.ResyncRequired || d.Truncated || len(d.Changes) != 0 || d.Revision != 32 {
		t.Fatalf("%+v", d)
	}
	c.ok(agent.MethodWorldDiff, agent.DiffParams{World: "ws:d", Since: 31}, &d)
	if len(d.Changes) == 0 {
		t.Fatal("nothing after the large revision")
	}
}

// BenchmarkEntityFindStore includes the protocol round trip and the same
// world store as a scene. Most queries return one row or none.
func BenchmarkEntityFindStore(b *testing.B) {
	s := startQueryServer(b, store.NewPlugin())
	cmds := make([]agent.BatchCommand, 10_000)
	for i := range cmds {
		pos := [3]float32{float32(i % 100), 0, float32(i / 100)}
		cmds[i] = agent.BatchCommand{Op: agent.OpSpawn, Entity: id(i + 1), Name: fmt.Sprint("Crate ", i),
			Components: map[string]map[string]json.RawMessage{"world.transform": {"position": raw(pos)}}}
		if i%1000 == 0 {
			cmds[i].Components["world.sibling_order"] = map[string]json.RawMessage{}
		}
	}
	if resp, err := s.call(agent.MethodCmdBatch, raw(agent.BatchParams{World: "edit:f", Commands: cmds})); err != nil || resp.Error != nil {
		b.Fatalf("seed: %v %+v", err, resp.Error)
	}
	for _, tc := range []struct {
		name string
		prm  agent.EntityFindParams
		want int
	}{
		{"name", agent.EntityFindParams{Name: "CRATE 9999"}, 1},
		{"component", agent.EntityFindParams{With: []string{"world.editor_info"}}, 0},
		{"rare", agent.EntityFindParams{With: []string{"world.sibling_order"}}, 10},
		{"rareBounds", agent.EntityFindParams{With: []string{"world.transform", "world.sibling_order"}, Bounds: &agent.Bounds{Min: [3]float32{0, 0, 40}, Max: [3]float32{0, 0, 40}}}, 1},
		{"both", agent.EntityFindParams{Name: "crate 9999", With: []string{"world.transform"}}, 1},
		{"bounds", agent.EntityFindParams{Bounds: &agent.Bounds{Min: [3]float32{77, 0, 88}, Max: [3]float32{77, 0, 88}}}, 1},
		{"last", agent.EntityFindParams{Name: "crate", Cursor: "1." + id(9999).String()}, 1},
	} {
		b.Run(tc.name, func(b *testing.B) {
			tc.prm.World = "edit:f"
			prm := raw(tc.prm)
			resp, err := s.call(agent.MethodEntityFind, prm)
			var got agent.EntityFindResult
			if err != nil || resp.Error != nil || json.Unmarshal(resp.Result, &got) != nil || len(got.Entities) != tc.want || got.Truncated {
				b.Fatalf("unexpected result: %v %+v %d entities", err, resp.Error, len(got.Entities))
			}
			b.ReportAllocs()
			for b.Loop() {
				if resp, err := s.call(agent.MethodEntityFind, prm); err != nil || resp.Error != nil {
					b.Fatalf("find: %v %+v", err, resp.Error)
				}
			}
		})
	}
}

// A mirrored scale inverts two extrema. With rotation the x extrema can
// instead be on two of the other six corners.
func TestEntityFindBoxExtrema(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, store.NewPlugin())
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: selWorld}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: selWorld, Commands: []agent.BatchCommand{
		placed(1, "mirror", uuid.UUID{}, [3]float32{3, 0, 0}, upright, [3]float32{-4, 1, -2}),
		placed(2, "turned", uuid.UUID{}, [3]float32{}, [4]float32{0, 0, .38268343, .92387953}, [3]float32{1, 1, 1}),
	}}, nil)
	for _, tt := range []struct {
		point [3]float32
		want  int
	}{
		{[3]float32{1, .5, -1}, 1},
		{[3]float32{5, -.5, 1}, 1},
		{[3]float32{.7, 0, 0}, 2},
	} {
		var got agent.EntityFindResult
		c.ok(agent.MethodEntityFind, agent.EntityFindParams{World: selWorld, Bounds: &agent.Bounds{Min: tt.point, Max: tt.point}}, &got)
		if !slices.Equal(entityIDs(got.Entities), []uuid.UUID{id(tt.want)}) {
			t.Errorf("point %v: got %v, want %v", tt.point, entityIDs(got.Entities), id(tt.want))
		}
	}
}

func TestEntityFindCustomBounds(t *testing.T) {
	local := func(world.Store, world.Entity) ([3]float32, [3]float32, bool) {
		return [3]float32{7, -1, -1}, [3]float32{8, 1, 1}, true
	}
	override := func(_ *core.World, _ agentapi.Entities, entity uuid.UUID) ([3]float32, [3]float32, bool) {
		return [3]float32{7, -1, -1}, [3]float32{8, 1, 1}, entity == id(3)
	}
	// All three boxes have the same local extent. Only the middle one
	// contains x=7 after translation. The host override selects the right one.
	for _, tc := range []struct {
		cfg  agentapi.Config
		want int
	}{
		{agentapi.Config{LocalBounds: local}, 2},
		{agentapi.Config{LocalBounds: local, Bounds: override}, 3},
	} {
		_, c := selectionRoom(t, tc.cfg)
		var got agent.EntityFindResult
		point := [3]float32{7, 0, 0}
		c.ok(agent.MethodEntityFind, agent.EntityFindParams{World: selWorld, With: []string{"world.transform"}, Bounds: &agent.Bounds{Min: point, Max: point}}, &got)
		if !slices.Equal(entityIDs(got.Entities), []uuid.UUID{id(tc.want)}) {
			t.Errorf("got %v, want %v", entityIDs(got.Entities), id(tc.want))
		}
	}
}
