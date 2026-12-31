package terrain

import (
	"github.com/trogonengine/trogon/core"
	"reflect"
	"testing"
)

func TestSceneLayersCodec(t *testing.T) {
	layers := []Layer{
		{Mode: "road", Radius: 2},
		{Mode: "plant", Radius: 12, Spacing: 3, Asset: "old oak", Points: []ControlPoint{{X: 54, Z: 7}}},
		{Mode: "paint", Biome: "rock", Radius: 3, Disabled: true, Points: []ControlPoint{{}}},
		{Mode: "river", Radius: 3, Points: []ControlPoint{{0, 2, -30}, {3, 4, -55}}},
		{Mode: "sculpt", Radius: 4, Points: []ControlPoint{{0, 0, 100}}},
	}
	for x := range int32(120) {
		layers[0].Points = append(layers[0].Points, ControlPoint{X: x, Z: x / 4, HeightCM: 32})
	}
	data, err := EncodeLandscape(layers)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeLandscape(data)
	if err != nil || !reflect.DeepEqual(got, layers) {
		t.Fatal("changed layers", got, err)
	}
	if copy, err := EncodeLandscape(got); err != nil || copy != data {
		t.Fatal("noncanonical array", err)
	}
}
func TestInvalidSceneLayers(t *testing.T) {
	for _, lines := range [][]string{
		{"0 0 0"}, {`{"mode":"road","radius":4}`},
		{`{"mode":"road","radius":1}`, "0 4 42 extra"},
		{`{"mode":"road","radius":1,"bad":true}`, "0 4 42"},
		{`{"mode":"road","radius":128}`, "0 4 0", "500 4 0"},
		{`{"mode":"river","radius":4}`, "4 4 150"},
		{`{"mode":"plant","radius":4}`, "0 0 0"},
		{`{"mode":"paint","radius":4,"biome":"sand"}`, "0 0 0"},
		{`{"mode":"sculpt","radius":4}`, "-2147483648 0 0"},
	} {
		a, err := core.NewTextArray(lines)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecodeLandscape(a); err == nil {
			t.Error("accepted", lines)
		}
	}
}
