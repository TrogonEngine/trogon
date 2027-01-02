package terrain

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestStreamedEdits(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Props = tree()
	cfg.StreamProps = true
	tr, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	roads, err := tr.Roads(cfg.Roads)
	if err != nil {
		t.Fatal(err)
	}
	base, err := roads.Generate(context.Background(), 42, 1)
	if err != nil {
		t.Fatal(err)
	}
	r := base.Revision()
	layer := worlds.Edits{
		{ID: worlds.LandmarkID("landmark/0"), Action: worlds.Move, At: procedural.Cell{X: -30, Z: 17}, Revision: r},
		{ID: base.PropID(0), Action: worlds.Delete, Revision: r},
		{ID: base.PropID(1), Action: worlds.Move, At: procedural.Cell{X: 35, Z: -55}, Revision: r},
		{ID: worlds.ExtraID("grove"), Action: worlds.Add, Asset: "tree", At: procedural.Cell{X: 36, Z: -55}, Yaw: 90, Revision: r},
	}
	data, err := layer.Encode()
	if err != nil {
		t.Fatal(err)
	}
	start := func(workers int) *rig {
		t.Helper()
		c := cfg
		c.Workers = workers
		edits, err := worlds.DecodeEdits(data)
		if err != nil {
			t.Fatal(err)
		}
		c.Edits = edits
		g := newRig(t, c, parts{physics: true, render: true})
		clear(edits) // NewPlugin owns its layer
		return g
	}
	g := start(1)
	g.terrain(terrainID, DefaultTerrain())
	g.focus(focusID, 0, 0)
	g.tick()
	check := func(g *rig) []uuid.UUID {
		t.Helper()
		m := g.mapOf()
		n, ok := m.Network()
		if !ok || len(n.Conflicts()) != 0 {
			t.Fatal("edited network unavailable", m.Err())
		}
		site := layer[0].At
		if l, _ := n.Landmark("landmark/0"); l.Cell != site || !n.Road(site) {
			t.Fatal("landmark lost", l)
		}
		if h, ok := m.Height(float32(site.X), float32(site.Z)); !ok || h != float32(n.Landmarks[1].HeightCM)/100 {
			t.Fatal("stale ground", h)
		}
		cell, _ := m.PatchCell(float32(site.X), float32(site.Z))
		p, ok := m.Patch(cell)
		if !ok || !m.GroundLoaded(cell) {
			t.Fatal("missing collision")
		}
		if h, b := p.At(site.X, site.Z); b != worlds.Path || h != n.Landmarks[1].HeightCM {
			t.Fatal("stale patch", h, b)
		}
		ids := g.props()
		seen := map[procedural.Cell]bool{}
		for _, id := range ids {
			e, _ := g.store.Lookup(id)
			pos := g.store.Get(e, world.TransformComponentID).(*world.Transform).Position
			c := procedural.Cell{X: int32(pos[0]), Z: int32(pos[2])}
			y, ok := m.Height(pos[0], pos[2])
			if !ok || seen[c] || pos != (mgl32.Vec3{float32(c.X), y, float32(c.Z)}) || g.store.Get(e, physics.ColliderComponentID) == nil {
				t.Fatal("invalid live prop", pos)
			}
			seen[c] = true
		}
		if len(ids) != len(n.Props) || seen[procedural.Cell{X: -2, Z: -64}] || seen[procedural.Cell{X: 2, Z: -64}] || !seen[layer[2].At] || !seen[layer[3].At] {
			t.Fatalf("wrong prop set %d vs %d", len(ids), len(n.Props))
		}
		return ids
	}
	want := check(g)
	// A save made before this layer was installed contains a different
	// placement marker plus tree entities and grounds for the old layout.
	original := newRig(t, cfg, parts{physics: true, render: true})
	original.terrain(terrainID, DefaultTerrain())
	original.focus(focusID, 0, 0)
	original.tick()
	previous := world.AppendWorld(nil, original.store, core.SnapshotPersist)
	upgraded := start(4)
	if err := world.LoadWorld(upgraded.store, previous, core.SnapshotPersist); err != nil {
		t.Fatal(err)
	}
	upgraded.tick()
	if !slices.Equal(check(upgraded), want) {
		t.Fatal("kept stale entities from the old layer")
	}
	snapshot := world.AppendWorld(nil, g.store, core.SnapshotPersist)
	g.walk(focusID, 1000, 1000)
	g.tick()
	if count := len(g.props()); count != 0 {
		t.Fatalf("%d props remained after eviction", count)
	}
	if _, ok := g.mapOf().Patch(procedural.Cell{}); ok {
		t.Fatal("old patch remained")
	}
	g.walk(focusID, 0, 0)
	g.tick()
	if !slices.Equal(check(g), want) {
		t.Fatal("IDs changed on return")
	}
	for _, workers := range []int{2, 8} {
		restarted := start(workers)
		if workers == 2 {
			restarted.terrain(terrainID, DefaultTerrain())
			restarted.focus(focusID, 0, 0)
		} else if err := world.LoadWorld(restarted.store, snapshot, core.SnapshotPersist); err != nil {
			t.Fatal(err)
		}
		restarted.tick()
		if !slices.Equal(check(restarted), want) {
			t.Fatal("IDs changed on restart")
		}
	}
	t.Logf("live props %d -> 0 -> %d, restored from edits alone and from snapshot", len(want), len(want))
}
