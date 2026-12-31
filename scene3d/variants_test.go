package scene3d

import (
	"bytes"
	"slices"
	"testing"

	"github.com/qmuntal/gltf"
)

func TestMaterialVariants(t *testing.T) {
	root := Group("Collection")
	root.Variants = &MaterialVariants{}
	g := Box(1, 1, 1)
	base, green, blue := Paint(0xaa1010), Paint(0x11dd11), Paint(0x1234fe)
	a, b := Mesh(g, base), Mesh(g, base)
	a.Name, b.Name = "A", "B"
	root.Add(a)
	root.Add(b)
	v := root.Variants
	if err := v.Add("Green", map[*Object]*Material{a: green, b: green}); err != nil {
		t.Fatal(err)
	}
	if err := v.Add("Blue", map[*Object]*Material{b: blue}); err != nil {
		t.Fatal(err)
	}
	if v.Select(1) != nil || a.Material != green || b.Material != green {
		t.Fatal("first variant")
	}
	if v.Select(3) == nil || v.Active() != 1 || a.Material != green {
		t.Fatal("invalid switch changed material")
	}
	changed := Paint(0x548866)
	a.Material = changed
	for round := range 2 {
		var model, pose bytes.Buffer
		if err := root.WriteGLB(&pose); err != nil {
			t.Fatal(err)
		}
		snapshot, err := DecodeGLB(pose.Bytes())
		if err != nil || snapshot.Variants != nil {
			t.Fatal("pose should have no variants", err)
		}
		if snapshot.children[0].children[0].Material.Hex() != changed.Hex() {
			t.Fatal("pose missing the active variant")
		}
		if err := root.WriteSceneGLB(&model); err != nil {
			t.Fatal(err)
		}
		root, err = DecodeGLB(model.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		v = root.Variants
		if v.Active() != 0 || !slices.Equal(v.Names(), []string{"Green", "Blue"}) {
			t.Fatal("variant table", round)
		}
		var parts []*Object
		root.Visit(func(o *Object) {
			if o.Geometry != nil {
				parts = append(parts, o)
			}
		})
		a, b = parts[0], parts[1]
		if a.Material.Hex() != base.Hex() || b.Material != a.Material {
			t.Fatal("lost shared default")
		}
		if v.Select(2) != nil || a.Material.Hex() != base.Hex() || b.Material.Hex() != blue.Hex() {
			t.Fatal("missing default fallback")
		}
		if v.Select(1) != nil || a.Material.Hex() != changed.Hex() || b.Material.Hex() != green.Hex() {
			t.Fatal("lost edited variant")
		}
	}
}

func TestVariantRejections(t *testing.T) {
	for _, ids := range [][]int{nil, {-1}, {0, 0}, {1}} {
		data := sample(t, func(d *gltf.Document) {
			d.ExtensionsUsed = []string{variantsExtension}
			d.ExtensionsRequired = d.ExtensionsUsed
			d.Extensions = gltf.Extensions{variantsExtension: variantRoot{[]variantName{{"Green"}}}}
			d.Materials = []*gltf.Material{{}}
			d.Meshes[0].Primitives[0].Extensions = gltf.Extensions{variantsExtension: variantPrimitive{[]variantMapping{{gltf.Index(0), ids}}}}
		})
		if _, err := DecodeGLB(data); err == nil {
			t.Fatal("invalid mapping accepted", ids)
		}
	}
}

func TestDispersionValidation(t *testing.T) {
	m := Paint(0xffffff)
	m.Dispersion = -.1
	if m.Validate() == nil {
		t.Fatal("negative dispersion")
	}
	m.Dispersion = 1.5
	m.Unlit = true
	if m.Validate() == nil {
		t.Fatal("unlit glass")
	}
	m.Unlit = false
	if m.params().Optics.AbbeNumber != 0 {
		t.Fatal("no transmission")
	}
	if err := m.readSurface(gltf.Extensions{matExt + "dispersion": map[string]float32{"dispersion": .5}}); err == nil {
		t.Fatal("dispersion without volume")
	}
}
