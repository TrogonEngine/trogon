package gfx

import "testing"

func TestShadingRateBlock(t *testing.T) {
	valid := 0
	for i := range 128 {
		r := ShadingRate(i)
		if r.Valid() != (r | ShadingRateFixed).Valid() {
			t.Errorf("%d: ShadingRateFixed changes whether it is valid", r)
		}
		if !r.Valid() {
			continue
		}
		valid++
		w, h := r.Block()
		if fw, fh := (r | ShadingRateFixed).Block(); fw != w || fh != h || w > 4 || h > 4 || w > 2*h || h > 2*w {
			t.Errorf("%d is %dx%d, and %dx%d when fixed", r, w, h, fw, fh)
		}
	}
	if w, h := ShadingRate4x2.Block(); valid != 7 || w != 4 || h != 2 {
		t.Errorf("%d rates, and 4x2 is %dx%d", valid, w, h)
	}
}
