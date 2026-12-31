package landreview

import (
	"strings"
	"testing"

	"github.com/trogonengine/trogon/worlds/terrain"
)

func TestTerrainProposals(t *testing.T) {
	d := Draft{Revision: "one", Layers: []terrain.Layer{{Mode: "sculpt", Radius: 3, Points: []terrain.ControlPoint{{HeightCM: 75}}}}}
	data := `{"op":"propose","revision":"one","name":"Bank","layers":[{"mode":"river","radius":4,"points":[{"x":4,"z":3,"height_cm":-80}]}]}`
	inspect, p, err := d.process([]byte(data))
	if err != nil || inspect || p.Name != "Bank" || len(p.Additions) != 1 || len(d.Layers) != 1 || d.Layers[0].Mode != "sculpt" {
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
