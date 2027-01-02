package navpreview

import (
	"testing"

	nav "github.com/trogonengine/trogon/simulation/navigation"
)

func TestDoor(t *testing.T) {
	floor := nav.Solid{HalfExtents: Point{X: 6, Y: .25, Z: 3}, Transform: nav.Transform{Origin: Point{Y: -.25}}}
	wall := nav.Solid{HalfExtents: Point{X: .3, Y: 2, Z: 4}, Transform: nav.Transform{Origin: Point{Y: 2}}}
	o := Options{Start: Point{X: -4}, Goal: Point{X: 4}}
	r, err := Bake([]nav.Solid{floor}, o)
	if err != nil || r.Status != "complete" || r.Metres < 7 || len(r.Edges) == 0 {
		t.Fatal(err, r.Status, r.Metres)
	}
	data, err := r.Mesh.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	var saved nav.Mesh
	if err = saved.UnmarshalBinary(data); err != nil || saved.Polys() != r.Polygons {
		t.Fatal("saved mesh", err)
	}
	r, err = Bake([]nav.Solid{floor, wall}, o)
	if err != nil || r.Status == "complete" {
		t.Fatal(err, r.Status)
	}
	o.Goal.X = 300
	if _, err = Bake([]nav.Solid{floor}, o); err == nil {
		t.Fatal("unbounded")
	}
}
