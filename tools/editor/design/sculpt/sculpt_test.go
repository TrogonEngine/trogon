package sculpt

import (
	"bytes"
	"image"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
)

func TestTunnel(t *testing.T) {
	d := Default()
	d.Layers = append(d.Layers, Brush{Center: mgl32.Vec3{0, -2, 0}, Radius: mgl32.Vec3{2, 1.4, 7}, Cut: true})
	for _, n := range []int{32, 48} {
		d.Cells = n
		m, err := d.Remesh()
		if err != nil {
			t.Fatal(err)
		}
		floor, ceiling := false, false
		for i, p := range m.Points {
			if p[0]*p[0]+p[2]*p[2] > .5 {
				continue
			}
			if p[1] < -3 && m.Normals[i][1] > .8 {
				floor = true
			}
			if p[1] > -1 && m.Normals[i][1] < -.8 {
				ceiling = true
			}
		}
		if !floor || !ceiling {
			t.Fatalf("missing tunnel at %d cells", n)
		}
		b, err := m.GLB()
		if err != nil {
			t.Fatal(err)
		}
		var doc gltf.Document
		if err := gltf.NewDecoder(bytes.NewReader(b)).Decode(&doc); err != nil || len(doc.Meshes) != 1 {
			t.Fatal(err)
		}
		view := m.View(280, 100, .3)
		if !view.Pixels[50*280+60].Covered {
			t.Fatal("missing surface")
		}
	}
}

func TestUVPaint(t *testing.T) {
	mask := image.NewGray(image.Rect(0, 0, 128, 128))
	b := Stroke{UV: [2]float32{.25, .5}, Radius: .1, Strength: 1}
	b.Apply(mask)
	if mask.GrayAt(32, 64).Y != 255 || mask.GrayAt(80, 64).Y != 0 {
		t.Fatal("paint")
	}
	b.Erase = true
	b.Apply(mask)
	if mask.GrayAt(32, 64).Y != 0 {
		t.Fatal("eraser")
	}
}
