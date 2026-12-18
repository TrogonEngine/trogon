package terrain

import "testing"

func TestStableGroundInCell(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{physics: true})
	g.terrain(terrainID, small())
	g.focus(focusID, 1, 5)
	g.tick()
	set, removed := g.space.set, g.space.removed
	generated := g.mapOf().Streaming().Generated
	if set != 9 || generated != 9 {
		t.Fatalf("initial grounds %d generated %d", set, generated)
	}
	for i := range 240 {
		if i >= 120 {
			g.walk(focusID, 1+float32(i-119)/10, 5)
		}
		g.tick()
		if g.space.set != set || g.space.removed != removed || g.mapOf().Streaming().Generated != generated {
			t.Fatalf("ground changed inside cell on tick %d", i)
		}
	}
	g.walk(focusID, 17, 5)
	g.tick()
	if g.space.set-set != 3 || g.space.removed-removed != 3 || g.mapOf().Streaming().Generated-generated != 3 {
		t.Fatalf("crossing replaced %d and removed %d, expected one column", g.space.set-set, g.space.removed-removed)
	}
	t.Log("120 stationary ticks and 120 within cell without ground changes, crossing replaced three of nine")
}
