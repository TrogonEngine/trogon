package appearance

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestFaceLayers(t *testing.T) {
	m := FacialMaterials()
	if m["cornea"].Params.GlassIOR <= 1 {
		t.Fatal("cornea")
	}
	iris, err := Iris(64, vec{.15, .4, .23}, .27)
	if err != nil || iris.Mips[0][4*(32*64+32)+1] >= iris.Mips[0][4*(32*64+50)+1] {
		t.Fatal("iris", err)
	}
	p := Pose{Controls: []float32{.8}}
	b := gfx.TextureData{Width: 2, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{{128, 128, 255, 255, 128, 128, 255, 255}}}
	n, err := p.Wrinkles(b, Wrinkle{0, []byte{185, 122, 231, 255, 185, 122, 231, 0}})
	if err != nil || n.Mips[0][0] <= 128 || b.Mips[0][0] != 128 || n.Mips[0][4] != 128 {
		t.Fatal(n, err)
	}
	skin := m["skin"]
	if err = (Wear{Sweat: .5, Rain: .2, Dirt: .3, Damage: .1}).Apply(&skin, 3); err != nil || skin.Textures.Occlusion != 3 || skin.Surface.Outputs["wetness"] == 0 {
		t.Fatal(err)
	}
}
func TestCapsule(t *testing.T) {
	_, r, err := Cloth(3, 3, .2, .2)
	if err != nil {
		t.Fatal(err)
	}
	m := r.Bind()
	c := Capsule{vec{0, -.25, 0}, vec{0, -.05, 0}, .03}
	if err = m.Advance(1, Forces{Capsules: []Capsule{c}}); err != nil {
		t.Fatal(err)
	}
	for i, v := range m.current {
		if i < 3 && v != r.rest[i] || v[1] < -.05 && v[1] > -.25 && v[0]*v[0]+v[2]*v[2] < .0299*.0299 {
			t.Fatal(i, v)
		}
	}
}
