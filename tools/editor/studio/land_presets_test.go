package studio

import (
	"bytes"
	"encoding/json/v2"
	"testing"

	"github.com/trogonengine/trogon/environment/worlds/terrain"
)

func TestLandscapeBrushPresets(t *testing.T) {
	dir := t.TempDir()
	open := func() *studio {
		t.Helper()
		e, _ := terrainStudio(t)
		e.userDir = dir
		addObject(t, e, "Terrain")
		e.editLandscape()
		return e
	}
	e := open()
	choose := func(label string) { t.Helper(); e.runRow(toolRow(t, e, label)) }
	set := func(label, value string) { t.Helper(); choose(label); logicCheck(t, e.sheet.enter(value)) }
	before := docBytes(t, e)
	choose("Plant or clear")
	set("Prop name", "oak")
	set("Spacing", "5")
	set("Site density", "40")
	choose("Biome mask")
	choose("Exclude this biome")
	set("Control points", "12 0 0, 14 3 0")
	choose("Disable layer")
	set("Save brush preset", "Sparse oaks")
	choose("Save brush preset")
	for _, name := range []string{"../bad", "Sparse oaks"} {
		if e.sheet.enter(name) == nil {
			t.Fatal("accepted", name)
		}
	}
	e.leaveSheet()
	if !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("save changed scene")
	}
	if names, err := e.presetFiles(e.presetFolder()); err != nil || len(names) != 0 {
		t.Fatal("leaked into project settings", names, err)
	}

	e = open()
	before = docBytes(t, e)
	choose("Brush presets")
	choose("Sparse oaks")
	for label, want := range map[string]string{"Prop name": "oak", "Spacing": "5 m", "Site density": "40%", "Biome mask": "Except grass", "Control points": "0"} {
		if got := toolRow(t, e, label).note; got != want {
			t.Errorf("%s = %q want %q", label, got, want)
		}
	}
	if e.current().land.Landscape.Len() != 0 || !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("loading created a stroke")
	}
	set("Control points", "3 2 0")
	layers, err := terrain.DecodeLandscape(e.current().land.Landscape)
	if err != nil || len(layers) != 1 || layers[0].Disabled || layers[0].Points[0].X != 3 || layers[0].Density != 40 {
		t.Fatal(layers, err)
	}
	choose("Back to layers")
	choose("Draw road")
	set("Road height", "0")
	set("Save brush preset", "Sea level")
	set("Road height", "")
	set("Save brush preset", "Follow")
	for name, want := range map[string]string{"Sea level": "0 cm", "Follow": "Follow ground"} {
		choose("Back to layers")
		choose("Brush presets")
		choose(name)
		if got := toolRow(t, e, "Road height").note; got != want {
			t.Fatal(name, got)
		}
	}
}

func TestInvalidTerrainBrushes(t *testing.T) {
	for _, data := range []string{
		`{"brush":{"mode":"road","radius":3,"points":[{"x":1,"z":2,"height_cm":3}]}}`,
		`{"brush":{"mode":"river","radius":3},"height_cm":20}`,
		`{"brush":{"mode":"sculpt","radius":4}}`,
		`{"brush":{"mode":"plant","radius":3,"spacing":2},"height_cm":1}`,
		`{"brush":{"mode":"paint","radius":2,"biome":"grass","mask":"invalid"}}`,
		`{"brush":{"mode":"road","radius":3,"disabled":true}}`,
	} {
		var b terrainBrushPreset
		if err := json.Unmarshal([]byte(data), &b); err != nil {
			t.Fatal(err)
		}
		if b.validate() == nil {
			t.Error("accepted", data)
		}
	}
}
