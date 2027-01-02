package landreview

import (
	"strings"
	"testing"

	"github.com/trogonengine/trogon/environment/worlds/terrain"
)

func TestTerrainProposals(t *testing.T) {
	d := Draft{Revision: "one", Layers: []terrain.Layer{{Mode: "sculpt", Radius: 3, Points: []terrain.ControlPoint{{HeightCM: 75}}}}}
	data := `{"op":"propose","revision":"one","name":"Bank","layers":[{"mode":"river","radius":4,"points":[{"x":4,"z":3,"height_cm":-80}]}]}`
	inspect, p, err := d.process([]byte(data))
	if err != nil || inspect || p.Name != "Bank" || len(p.Layers) != 2 || len(p.Changes) != 1 || p.Changes[0].Index != 2 || len(d.Layers) != 1 || d.Layers[0].Mode != "sculpt" {
		t.Fatal(p, err)
	}
	for _, replace := range [][2]string{
		{"one", "stale"}, {"-80", "10"}, {`"x":4,`, ""}, {`"radius":4`, `"radius":129`},
		{`"mode":"river"`, `"mode":"plant","spacing":3`},
		{`"layers"`, `"path":"file","layers"`}, {`"radius":4`, `"disabled":true,"radius":4`},
	} {
		if _, _, err := d.process([]byte(strings.Replace(data, replace[0], replace[1], 1))); err == nil {
			t.Error("accepted", replace)
		}
	}
	d.Layers = make([]terrain.Layer, terrain.MaxLayers)
	if _, _, err := d.process([]byte(data)); err == nil {
		t.Fatal("accepted overfull stack")
	}
}

func TestTerrainEdits(t *testing.T) {
	road := terrain.Layer{Mode: "road", Radius: 3, Points: []terrain.ControlPoint{{HeightCM: 25}}}
	grass := terrain.Layer{Mode: "paint", Biome: "grass", Radius: 5, Points: []terrain.ControlPoint{{}}}
	bank := terrain.Layer{Mode: "sculpt", Radius: 1, Disabled: true, Points: []terrain.ControlPoint{{HeightCM: 50}}}
	d := Draft{Revision: "one", Layers: []terrain.Layer{road, grass, bank}}
	const start = `{"op":"propose","name":"Change","revision":"one","edits":[`
	const move = `{"action":"move","index":3,"to":1}`
	const replacement = `{"mode":"sculpt","radius":4,"points":[{"x":0,"z":0,"height_cm":150}]}`
	data := start + move + `,
		{"action":"replace","index":1,"layer":` + replacement + `},
		{"action":"enable","index":1},
		{"action":"delete","index":3},
		{"action":"disable","index":2},
		{"action":"move","index":1,"to":2}
	],"layers":[{"mode":"plant","asset":"","spacing":1,"radius":3,"mask":"path","exclude":true,"density":65,"points":[{"x":2,"z":0,"height_cm":0}]}]}`
	_, p, err := d.process([]byte(data))
	if err != nil || len(p.Layers) != 3 || len(p.Changes) != 7 {
		t.Fatal(p, err)
	}
	if !p.Layers[0].Disabled || p.Layers[0].Mode != "road" || p.Layers[1].Disabled || p.Layers[1].Points[0].HeightCM != 150 || p.Layers[2].Mode != "plant" || p.Layers[2].Mask != "path" || !p.Layers[2].Exclude || p.Layers[2].Density != 65 {
		t.Fatal(p.Layers)
	}
	if !p.Changes[1].After.Disabled || p.Changes[1].Before.Points[0].HeightCM != 50 || p.Changes[3].Before.Biome != "grass" || p.Changes[6].Index != 3 {
		t.Fatal(p.Changes)
	}
	for _, edits := range []string{
		`{"action":"move","index":1}`, `{"action":"move","index":1,"to":4}`,
		`{"action":"delete","index":0}`, `{"action":"delete","index":1,"to":2}`,
		`{"action":"delete","index":1},{"action":"delete","index":3}`,
		`{"action":"replace","index":1}`, `{"action":"replace","index":1,"layer":{"mode":"river","radius":3}}`,
		`{"action":"disable","index":1,"layer":` + replacement + `}`,
		`{"action":"disable","index":1},{"action":"enable","index":1}`,
		`{"action":"unknown","index":1}`, strings.Repeat(move+",", 16) + move,
	} {
		if _, p, err := d.process([]byte(start + edits + `]}`)); err == nil || len(p.Layers) != 0 {
			t.Errorf("accepted %s", edits)
		}
	}
	if d.Layers[0].Disabled || d.Layers[0].Mode != "road" || d.Layers[1].Biome != "grass" || !d.Layers[2].Disabled || d.Layers[2].Points[0].HeightCM != 50 {
		t.Fatal("draft changed", d.Layers)
	}
}

func TestFullTerrainStack(t *testing.T) {
	d := Draft{Revision: "full", Layers: make([]terrain.Layer, terrain.MaxLayers)}
	for i := range d.Layers {
		d.Layers[i] = terrain.Layer{Mode: "sculpt", Radius: 1, Points: []terrain.ControlPoint{{X: int32(i), HeightCM: 1}}}
	}
	_, p, err := d.process([]byte(`{"op":"propose","name":"Replant","revision":"full","edits":[{"action":"delete","index":1}],"layers":[{"mode":"plant","asset":"oak","spacing":3,"radius":3,"points":[{"x":0,"z":0,"height_cm":0}]}]}`))
	if err != nil || len(p.Layers) != terrain.MaxLayers || p.Layers[0].Points[0].X != 1 || p.Layers[terrain.MaxLayers-1].Asset != "oak" || d.Layers[0].Points[0].X != 0 {
		t.Fatal(err, p)
	}
}
