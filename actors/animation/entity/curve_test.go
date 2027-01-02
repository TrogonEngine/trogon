package entity_test

import (
	"math"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func TestTimingCurve(t *testing.T) {
	c := cueClip()
	c.Frames = 11
	curve := entity.Curve{X1: 1.0 / 3, X2: 2.0 / 3}
	c.Tracks[0].Set(entity.Key{Frame: 0, Value: []byte("1"), Ease: "curve", Curve: &curve})
	c.Tracks[0].Set(entity.Key{Frame: 10, Value: []byte("9")})
	clone := c.Clone()
	b, err := c.Bind(worldtest.NewTypes())
	if err != nil {
		t.Fatal(err)
	}
	c.Tracks[0].Keys[0].Curve.Y1 = 2
	if c.Validate() == nil || clone.Validate() != nil || curve.Y1 != 0 {
		t.Fatal("shared curve")
	}
	got := b.Commands(nil, uuid.UUID{}, 5)[0].Value.Float64()
	if math.Abs(got-2) > 1e-6 {
		t.Fatal(got)
	}
	if x := (entity.Curve{X1: 1, Y2: 1}).At(.5); x != .5 {
		t.Fatal("flat tangent", x)
	}
	clone.Tracks[0].Keys[0].Curve = nil
	if clone.Validate() == nil {
		t.Fatal("missing curve")
	}
}
