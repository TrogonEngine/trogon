package appearance

import (
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"math"
	"strings"
	"testing"
)

func TestGuides(t *testing.T) {
	for _, kind := range []Fibre{Hair, Brow, Fur} {
		g, err := ImportGroom(strings.NewReader("v 0 0 0\nv 0 -0.1 0\nv 0 -0.2 0\nl -3 -2 -1"), kind, .003)
		if err != nil {
			t.Fatal(err)
		}
		if len(g.Tubes.Indices) != 48 || len(g.Cards.Indices) != 12 {
			t.Fatal("wrong tessellation")
		}
		m := g.Rig.Bind()
		if err = m.Advance(60, Forces{Wind: vec{3, 0, 0}, Stiffness: .01, Drag: .03}); err != nil {
			t.Fatal(err)
		}
		if m.current[0] != (vec{}) || m.current[2][0] < .01 {
			t.Fatal(m.current)
		}
		for i := range 2 {
			if math.Abs(float64(m.current[i+1].Sub(m.current[i]).Len()-.1)) > .001 {
				t.Fatal("stretched")
			}
		}
		m.Reset()
		if m.current[2] != g.Rig.rest[2] {
			t.Fatal("reset")
		}
	}
	for _, input := range []string{"v NaN 0 0", "l 1 2", "v 0 0 0\nl 1 1", "v 0 0 0\nv 1 0 0\nl 0 2"} {
		if _, err := ImportGroom(strings.NewReader(input), Hair, .002); err == nil {
			t.Fatal(input)
		}
	}
}
func TestClothAndFace(t *testing.T) {
	mesh, rig, err := Cloth(5, 6, .4, .5)
	if err != nil || len(mesh.Indices) != 120 {
		t.Fatal(err)
	}
	m := rig.Bind()
	sphere := Collider{Center: vec{0, -.3, -.05}, Radius: .09}
	if err = m.Advance(90, Forces{Wind: vec{0, 0, 1}, Acceleration: vec{0, -9.81, 0}, Drag: .06, Colliders: []Collider{sphere}}); err != nil {
		t.Fatal(err)
	}
	p := &gfx.FramePacket{}
	if id, err := m.Palette(p); id != 1 || err != nil || len(p.Joints) != 30 {
		t.Fatal(err)
	}
	for i, v := range m.current {
		if i < 5 && v != rig.rest[i] || v.Sub(sphere.Center).Len() < .089 {
			t.Fatal(i, v)
		}
	}
	f := Pose{Controls: []float32{.6, .5, 0}, Corrections: []Corrective{{0, 1, 2, .5}}}
	if r, err := f.Apply(p); err != nil || r.Count != 3 || p.Morphs[2].Weight != .15 {
		t.Fatal(err, p.Morphs)
	}
}
func TestDetailCadence(t *testing.T) {
	c := Crowd{}
	for i, s := range []struct {
		size    float32
		level   Detail
		changed bool
	}{{210, Strands, true}, {155, Strands, true}, {110, Cards, true}, {161, Cards, false}, {105, Cards, true}, {24, Proxy, true}, {33, Proxy, false}, {10, Proxy, false}, {10, Proxy, false}, {10, Proxy, true}, {205, Strands, true}} {
		if c.Update(s.size, uint64(i)) != s.changed || c.Level != s.level {
			t.Fatal(i, c)
		}
	}
}
