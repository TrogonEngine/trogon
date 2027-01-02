package physics_test

import (
	"math"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

func TestGroundCheck(t *testing.T) {
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	for name, c := range map[string]struct {
		change func(*physics.Ground)
		want   string
	}{
		"valid":        {func(*physics.Ground) {}, ""},
		"narrow":       {func(g *physics.Ground) { g.Width = 1 }, "samples on each side"},
		"too long":     {func(g *physics.Ground) { g.Depth = physics.MaxGroundSamples + 1 }, "samples on each side"},
		"short":        {func(g *physics.Ground) { g.Heights = g.Heights[:5] }, "Width by Depth"},
		"no spacing":   {func(g *physics.Ground) { g.Spacing = 0 }, "spacing"},
		"nan spacing":  {func(g *physics.Ground) { g.Spacing = nan }, "spacing"},
		"huge spacing": {func(g *physics.Ground) { g.Spacing = math.MaxFloat32 }, "spacing"},
		"nan origin":   {func(g *physics.Ground) { g.Origin[1] = nan }, "origin"},
		"no layer":     {func(g *physics.Ground) { g.Layer = 0 }, "layer"},
		"inf height":   {func(g *physics.Ground) { g.Heights[4] = inf }, "height"},
	} {
		t.Run(name, func(t *testing.T) {
			g := physics.Ground{Spacing: 1, Width: 3, Depth: 2, Heights: make([]float32, 6), Layer: 1}
			c.change(&g)
			err := g.Check()
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error about %q", err, c.want)
			}
		})
	}
}
