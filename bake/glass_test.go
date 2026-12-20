package bake

import (
	"encoding/json/v2"
	"testing"

	"github.com/trogonengine/core/contracts/assets"
	"github.com/trogonengine/core/contracts/gfx"
)

func TestGlassMaterialRoundTrip(t *testing.T) {
	var f MaterialFile
	if err := json.Unmarshal([]byte(`{"schema_version":1,"alpha_mode":"blend","glass_ior":1.52,"clearcoat":0.4,"scatter":[0.9,0.3,0.1],"double_sided":true}`), &f); err != nil {
		t.Fatal(err)
	}
	m, err := f.Material()
	if err != nil {
		t.Fatal(err)
	}
	encoded := assets.EncodeMaterial(assets.GUID{}, m)
	_, decoded, err := assets.DecodeMaterial(encoded, assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	d := decoded.MaterialDesc(nil)
	if d.Alpha != gfx.AlphaBlend || d.Params.Clearcoat != .4 || d.Params.GlassIOR != 1.52 || d.Params.Scatter != [3]float32{.9, .3, .1} || !d.DoubleSided {
		t.Fatalf("glass settings lost: %+v", d)
	}
	f.AlphaMode = "opaque"
	if _, err := f.Material(); err == nil {
		t.Fatal("glass without blend mode accepted")
	}
}
