package assets

import (
	"errors"
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestSpectralGlassMaterial(t *testing.T) {
	for _, opt := range []gfx.MaterialOptics{{SolidGlass: true}, {AbbeNumber: 64.1}, {SolidGlass: true, AbbeNumber: 23}} {
		m := DefaultMaterial()
		m.Optics = opt
		if m.Validate() == nil {
			t.Fatal("glass optics on a non-glass material")
		}
		m.AlphaMode, m.GlassIOR = AlphaBlend, 1.52
		_, got, err := DecodeMaterial(EncodeMaterial(NewGUID(), &m), DefaultLimits())
		if err != nil || got.MaterialDesc(nil).Params.Optics != opt {
			t.Fatal("lost glass parameters", opt, err)
		}
	}
	for _, v := range []float32{-1, float32(math.Inf(1)), float32(math.NaN())} {
		m := DefaultMaterial()
		m.AlphaMode, m.GlassIOR, m.Optics.AbbeNumber = AlphaBlend, 1.5, v
		if _, _, err := DecodeMaterial(EncodeMaterial(NewGUID(), &m), DefaultLimits()); !errors.Is(err, ErrCorrupt) {
			t.Fatal("accepted invalid dispersion", v, err)
		}
	}
}
