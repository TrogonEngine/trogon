package gfx

import (
	"math"
	"testing"
)

func TestSkyOpticsValid(t *testing.T) {
	if !(SkyOptics{}).Valid() || !(SkyOptics{Rainbow: 1, Halo: 2, Rain: .5, Ice: .1}).Valid() {
		t.Error("good settings refused")
	}
	for _, o := range []SkyOptics{{Rainbow: -1}, {Ice: float32(math.Inf(1))}, {Rain: float32(math.NaN())}} {
		if o.Valid() {
			t.Errorf("%+v passes", o)
		}
	}
}
