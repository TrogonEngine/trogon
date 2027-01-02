package assets

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestCharacterMaterialOptics(t *testing.T) {
	for _, opt := range []gfx.MaterialOptics{{Strand: true}, {IrisDepth: .18}, {IrisDepth: .5}} {
		m := DefaultMaterial()
		m.Optics = opt
		_, got, err := DecodeMaterial(EncodeMaterial(NewGUID(), &m), DefaultLimits())
		if err != nil || got.MaterialDesc(nil).Params.Optics != opt {
			t.Fatalf("character optics %+v failed to round trip: %v", opt, err)
		}
	}
	for _, opt := range []gfx.MaterialOptics{{Strand: true, IrisDepth: .1}, {IrisDepth: -1}, {IrisDepth: .51}, {IrisDepth: float32(math.NaN())}} {
		m := DefaultMaterial()
		m.Optics = opt
		if m.Validate() == nil {
			t.Errorf("accepted %+v", opt)
		}
	}
}
