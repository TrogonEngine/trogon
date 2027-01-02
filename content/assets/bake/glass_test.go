package bake

import (
	"encoding/json/v2"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestGlassMaterialRoundTrip(t *testing.T) {
	var f MaterialFile
	if err := json.Unmarshal([]byte(`{"schema_version":1,"alpha_mode":"blend","glass_ior":1.52,"optics":{"solid_glass":true,"abbe_number":57},"thickness":0.2,"absorption":[9,0,1],"wetness":0.5,"anisotropy":-0.4,"sheen":0.3,"subsurface":[0.001,0,0],"clearcoat":0.4,"scatter":[0.9,0.3,0.1],"double_sided":true}`), &f); err != nil {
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
	if p := d.Params; !p.Optics.SolidGlass || p.Optics.AbbeNumber != 57 || p.Thickness != .2 || p.Absorption != [3]float32{9, 0, 1} || p.Wetness != .5 || p.Anisotropy != -.4 || p.Sheen != .3 || p.Subsurface[0] != .001 {
		t.Fatal("optical parameters", p)
	}
	*f.Thickness = -1
	if _, err := f.Material(); err == nil {
		t.Fatal("negative thickness accepted")
	}
	*f.Thickness = .2
	f.AlphaMode = "opaque"
	if _, err := f.Material(); err == nil {
		t.Fatal("glass without blend mode accepted")
	}
}

func TestConductorSpectrum(t *testing.T) {
	var f MaterialFile
	if err := json.Unmarshal([]byte(`{"schema_version":1,"metallic":1,"optics":{"conductor":{"n":[1.2,1.2,1.2,1.2,1.2,1.2,1.2,1.2,0.4,0.4,0.4,0.4,0.4,0.4,0.4,0.4],"k":[2,2,2,2,2,2,2,2,3,3,3,3,3,3,3,3]}}}`), &f); err != nil {
		t.Fatal(err)
	}
	m, err := f.Material()
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := assets.DecodeMaterial(assets.EncodeMaterial(assets.GUID{}, m), assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if got := b.MaterialDesc(nil).Params.Optics.Conductor; got == nil || *got != *m.Optics.Conductor {
		t.Fatal("conductor round trip")
	}
	f.Optics.Conductor.K[2] = -1
	if _, err := f.Material(); err == nil {
		t.Fatal("negative extinction")
	}
	for _, samples := range [][]gfx.OpticalSample{
		{{WavelengthNM: 450, N: 2}, {WavelengthNM: 710, N: 1}},
		{{WavelengthNM: 380, N: 1}, {WavelengthNM: 380, N: 1}, {WavelengthNM: 700, N: 1}},
		{{WavelengthNM: 380, N: 1}, {WavelengthNM: 710, N: 2, K: -1}},
	} {
		if _, err := gfx.NewConductorSpectrum(samples); err == nil {
			t.Fatal("invalid table", samples)
		}
	}
}

func TestMeasuredSpectra(t *testing.T) {
	var f MaterialFile
	if err := json.Unmarshal([]byte(`{"schema_version":1,"alpha_mode":"blend","glass_ior":1.5,"optics":{
	"reflectance_spectrum":[0,0,0,0,0,0,0,0,0,0,0,0,1,1,1,1],
	"emission_spectrum":[2,2,2,2,2,2,2,2,2,2,2,2,2,2,2,2],
	"absorption_spectrum":[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15],
	"ior_spectrum":[1.6,1.6,1.6,1.6,1.6,1.6,1.6,1.6,1.5,1.5,1.5,1.5,1.5,1.5,1.5,1.5]}}`), &f); err != nil {
		t.Fatal(err)
	}
	m, err := f.Material()
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := assets.DecodeMaterial(assets.EncodeMaterial(assets.GUID{}, m), assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	got, want := b.MaterialDesc(nil).Params.Optics, m.Optics
	if *got.ReflectanceSpectrum != *want.ReflectanceSpectrum || *got.EmissionSpectrum != *want.EmissionSpectrum || *got.AbsorptionSpectrum != *want.AbsorptionSpectrum || *got.IORSpectrum != *want.IORSpectrum {
		t.Fatal("lost baked spectrum")
	}
	for _, s := range []*gfx.Spectrum{want.ReflectanceSpectrum, want.EmissionSpectrum, want.AbsorptionSpectrum, want.IORSpectrum} {
		x := s[4]
		s[4] = -1
		if _, err := f.Material(); err == nil {
			t.Fatal("accepted bad band")
		}
		s[4] = x
	}
}
