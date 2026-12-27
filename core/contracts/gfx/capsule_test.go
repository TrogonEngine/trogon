package gfx

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

// tube adds the side of a capsule's cylinder to m, along dir from from.
func tube(m *MeshData, from, dir mgl32.Vec3, length, radius float32, skin Influence) {
	u := dir.Cross(mgl32.Vec3{0.3, 0.5, 0.8}).Normalize()
	v := dir.Cross(u)
	for i := range 9 {
		for k := range 12 {
			s, c := math.Sincos(float64(k) * math.Pi / 6)
			p := from.Add(dir.Mul(length * float32(i) / 8)).Add(u.Mul(radius * float32(c))).Add(v.Mul(radius * float32(s)))
			m.Vertices = append(m.Vertices, p[0], p[1], p[2], 0, 0, 0)
			m.Skin = append(m.Skin, skin)
		}
	}
}

func TestFitCapsules(t *testing.T) {
	m := &MeshData{Format: MeshPosNormal}
	lean := mgl32.Vec3{1, 2, -1}.Normalize()
	tube(m, mgl32.Vec3{1, 0, 0}, lean, 2, 0.2, Influence{Joints: [4]uint16{0, 3}, Weights: [4]float32{0.3, 0.7}})
	tube(m, mgl32.Vec3{0, 5, 0}, mgl32.Vec3{1, 0, 0}, 1, 0.1, Influence{Joints: [4]uint16{1, 3}, Weights: [4]float32{0.6, 0.4}})
	// A finger, too thin to matter, and a joint with three vertices.
	tube(m, mgl32.Vec3{0, 9, 0}, mgl32.Vec3{1, 0, 0}, 0.2, 0.01, Influence{Joints: [4]uint16{2}, Weights: [4]float32{1}})
	m.Vertices = append(m.Vertices, make([]float32, 18)...)
	for range 3 {
		m.Skin = append(m.Skin, Influence{Joints: [4]uint16{5}, Weights: [4]float32{1}})
	}
	caps := FitCapsules(m)
	if len(caps) != 2 || caps[0].Joint != 1 || caps[1].Joint != 3 {
		t.Fatalf("capsules %+v", caps)
	}
	c := caps[1]
	if c.A.Y() > c.B.Y() {
		c.A, c.B = c.B, c.A
	}
	if !c.A.ApproxEqualThreshold(mgl32.Vec3{1, 0, 0}.Add(lean.Mul(0.2)), 0.01) || !c.B.ApproxEqualThreshold(mgl32.Vec3{1, 0, 0}.Add(lean.Mul(1.8)), 0.01) || math.Abs(float64(c.Radius)-0.2) > 0.01 {
		t.Errorf("fitted %+v", c)
	}
	m.Skin = nil
	if caps := FitCapsules(m); len(caps) != 1 || caps[0].Joint != 0 {
		t.Errorf("a rigid mesh got %+v", caps)
	}
	if FitCapsules(&MeshData{}) != nil || FitCapsules(&MeshData{Vertices: make([]float32, 60)}) != nil {
		t.Error("an empty or flat mesh got capsules")
	}
}

func TestAddCapsules(t *testing.T) {
	p := &FramePacket{}
	p.AddPalette(1)
	palette, joints := p.AddPalette(2)
	joints[0], joints[1] = mgl32.Ident4(), mgl32.Translate3D(0, 1, 0)
	caps := []JointCapsule{{B: mgl32.Vec3{0, 1, 0}, Radius: 0.5, Joint: 1}, {Joint: 7, Radius: 1}}
	m := mgl32.Translate3D(3, 0, 0).Mul4(mgl32.Scale3D(2, 2, 2))
	p.AddCapsules(caps, palette, m, Capsule{Strength: 0.25})
	want := Capsule{A: mgl32.Vec3{3, 2, 0}, B: mgl32.Vec3{3, 4, 0}, Radius: 1, Strength: 0.25}
	if len(p.Capsules) != 1 || p.Capsules[0] != want {
		t.Fatalf("placed %+v", p.Capsules)
	}
	p.AddCapsules(caps, 9, m, Capsule{})
	if p.AddCapsules(caps, 0, mgl32.Ident4(), Capsule{}); len(p.Capsules) != 3 || p.Capsules[1].B != (mgl32.Vec3{0, 1, 0}) {
		t.Errorf("rest pose %+v", p.Capsules)
	}
	if len(p.CapsuleJoints) != 1 || p.CapsuleJoints[0].Index != 0 {
		t.Fatal("lost palette binding")
	}
	if p.Reset(); len(p.Capsules) != 0 || len(p.CapsuleJoints) != 0 {
		t.Error("Reset kept the capsules")
	}
}
