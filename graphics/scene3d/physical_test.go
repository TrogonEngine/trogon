package scene3d

import (
	"bytes"
	"testing"
)

func TestPhysicalHierarchy(t *testing.T) {
	root, arm := Group("Cabinet"), Group("Door")
	root.Position[1] = .4
	arm.Position[0] = 2
	root.Add(arm)
	m := Paint(0x224455)
	m.Emissive = Vec3{0, 2, 3}
	m.Surface = Surface{Clearcoat: .75, CoatRoughness: .15, SheenTint: Vec3{.9, .5, .3}, SheenRoughness: .35, Anisotropy: .3, AnisotropyRotation: .6, Transmission: .2, Thickness: .01, Dispersion: 1.25, IOR: 1.4, Absorption: Vec3{.1, .2, .3}, Iridescence: .9, FilmIOR: 1.5, FilmThickness: 260}
	g := Mesh(Box(1, 1, 1), m)
	arm.Add(g)
	hidden := Group("Hidden")
	hidden.Hidden = true
	arm.Add(hidden)
	var buf bytes.Buffer
	if err := root.WriteSceneGLB(&buf); err != nil {
		t.Fatal(err)
	}
	r, err := DecodeGLB(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.children) != 1 || r.children[0].Name != "Cabinet" || r.children[0].children[0].Name != "Door" || len(r.children[0].children[0].children) != 1 {
		t.Fatal("hierarchy")
	}
	lo, hi, _ := r.Bounds()
	a, b, _ := root.Bounds()
	if !lo.ApproxEqual(a) || !hi.ApproxEqual(b) {
		t.Fatalf("transforms %v %v", lo, hi)
	}
	var material *Material
	r.Visit(func(o *Object) {
		if o.Geometry != nil {
			material = o.Material
		}
	})
	if material == nil || !material.Emissive.ApproxEqual(m.Emissive) || material.Absorption.Sub(m.Absorption).Len() > 1e-6 {
		t.Fatalf("material %+v", material)
	}
	if material.params().Optics.AbbeNumber != 16 {
		t.Fatal("dispersion lost")
	}
	material.Absorption = m.Absorption
	if material.Surface != m.Surface {
		t.Fatalf("layers %+v", material.Surface)
	}
}
