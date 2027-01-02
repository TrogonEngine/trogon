package store_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// TestCheckpointKeepsZeroSigns: a velocity that was negated holds -0, and
// atan2 gives another heading for +0. The hash treats the two as equal, so
// only the replayed tick would show a difference.
func TestCheckpointKeepsZeroSigns(t *testing.T) {
	app := startApp(t, nil)
	w, s := createWorld(t, app, "play", core.WorldPlay)
	e := spawnWith(t, s, 1, worldtest.BodyComponentID)
	s.Get(e, worldtest.BodyComponentID).(*worldtest.Body).Position = mgl32.Vec3{0, 0, 3}.Mul(-1)
	heading := func() float64 {
		e, _ := s.Lookup(worldtest.ID(1))
		v := s.Get(e, worldtest.BodyComponentID).(*worldtest.Body).Position
		return math.Atan2(float64(v[0]), float64(v[2]))
	}
	want := heading()
	cp, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.RestoreResources(cp); err != nil {
		t.Fatal(err)
	}
	if got := heading(); got != want {
		t.Errorf("heading %v after the restore, want %v", got, want)
	}
}
