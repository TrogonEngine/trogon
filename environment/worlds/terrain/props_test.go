package terrain

import (
	"runtime"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// streamedConfig places props only around the focus, on a road region of
// 512 m with thousands of trees.
func streamedConfig() Config {
	cfg := DefaultConfig()
	cfg.Props = tree()
	cfg.StreamProps = true
	cfg.Roads.Region = procedural.Region{MinX: -256, MinZ: -256, MaxX: 256, MaxZ: 256}
	return cfg
}

func streamed(t testing.TB, with parts) *rig {
	t.Helper()
	g := newRig(t, streamedConfig(), with)
	tr := small()
	tr.Roads = true
	g.terrain(terrainID, tr)
	g.focus(focusID, 8, 8)
	g.tick()
	return g
}

// patches counts the live props by patch.
func (g *rig) patches() map[procedural.Cell]int {
	out := map[procedural.Cell]int{}
	for _, id := range g.props() {
		e, _ := g.store.Lookup(id)
		pos := g.store.Get(e, world.TransformComponentID).(*world.Transform).Position
		c, _ := g.mapOf().PatchCell(pos[0], pos[2])
		out[c]++
	}
	return out
}

// Props appear within the distance and go once the focus is a patch
// further, so that stepping over a border and back leaves them alone.
func TestStreamedPropsKeepAtBorder(t *testing.T) {
	g := streamed(t, parts{physics: true, render: true})
	n, _ := g.mapOf().Network()
	all := map[procedural.Cell]int{}
	for _, p := range n.Props {
		c, _ := g.mapOf().PatchCell(float32(p.X), float32(p.Z))
		all[c]++
	}
	check := func(what string, cells []procedural.Cell) {
		t.Helper()
		got, want := g.patches(), 0
		for _, c := range cells {
			if all[c] != got[c] {
				t.Fatalf("%s: %d of %d props in patch %v", what, got[c], all[c], c)
			}
			want += all[c]
		}
		if have := len(g.props()); have != want || want == 0 {
			t.Fatalf("%s: %d props, want %d", what, have, want)
		}
	}
	check("start", square(0, 0, 1))
	g.walk(focusID, 17, 8)
	g.tick()
	both := sortCells(append(square(0, 0, 1), square(1, 0, 1)...))
	check("over the border", both)
	before := g.props()
	for i := range 6 {
		g.walk(focusID, []float32{15, 17}[i%2], 8)
		g.tick()
		if !slices.Equal(g.props(), before) {
			t.Fatal("a step over the border changed the props")
		}
	}
	// A load brings back the ones beyond the distance too.
	loaded := newRig(t, streamedConfig(), parts{physics: true, render: true})
	if err := world.LoadWorld(loaded.store, world.AppendWorld(nil, g.store, core.SnapshotPersist), core.SnapshotPersist); err != nil {
		t.Fatal(err)
	}
	for _, x := range []float32{17, 15, 17} {
		loaded.walk(focusID, x, 8)
		loaded.tick()
		if !slices.Equal(loaded.props(), before) {
			t.Fatal("a load changed the props")
		}
	}
	g.walk(focusID, 40, 8)
	g.tick()
	check("two patches on", sortCells(append(square(1, 0, 1), square(2, 0, 1)...)))
	g.walk(focusID, 120, 120)
	g.tick()
	check("far away", square(7, 7, 1))
}

// Crossing into another patch costs what stands around the focus, not what
// stands in the world.
func TestStreamedPropsWork(t *testing.T) {
	g := streamed(t, parts{physics: true})
	n, _ := g.mapOf().Network()
	was := g.store.Len()
	if len(n.Props) < 4000 {
		t.Fatalf("only %d props", len(n.Props))
	}
	for _, x := range []float32{17, 8} { // to and fro once, for the buffers
		g.walk(focusID, x, 8)
		g.tick()
	}
	if now := g.store.Len(); was < 10 || now <= was {
		t.Fatalf("%d entities, then %d: no props came", was, now)
	}
	var before, after runtime.MemStats
	const steps = 20
	runtime.ReadMemStats(&before)
	for i := range steps {
		g.walk(focusID, []float32{17, 8}[i%2], 8)
		g.tick()
	}
	runtime.ReadMemStats(&after)
	if each, most := (after.TotalAlloc-before.TotalAlloc)/steps, uint64(16*len(n.Props)); each > most {
		t.Fatalf("a crossing allocates %d bytes with %d props in the world, want at most %d", each, len(n.Props), most)
	}
}
