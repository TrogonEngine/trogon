package scene3d

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestDualQuaternionAffine(t *testing.T) {
	// Independent UsdSkel.SkinPoints and SkinNormals results from OpenUSD
	// 26.11. The largest weight isn't first. Both joint deltas and the
	// geometry bind include nonuniform scale, plus shear in two joints.
	sk := &skin{mesh: Group("mesh"), dual: &dualBinding{root: Group("rig"), bind: Mat4{
		0, 2, 0, 0, -1, 0, 0, 0, 0, 0, .4, 0, .2, -.1, .3, 1,
	}}}
	for _, m := range []Mat4{
		{-.93, 0, -.4, 0, .15, 2, .1, 0, .3, 0, -1.5, 0, 1, 2, 3, 1},
		{-.8, 0, .1, 0, 0, .6, 0, 0, -.2, 0, -1, 0, -2, .4, -1, 1},
		{1, 0, 0, 0, 0, .75, .1, 0, 0, 0, 2, 0, .4, .1, 1, 1},
	} {
		j := Group("")
		j.matrix = m
		sk.dual.root.Add(j)
		sk.joints = append(sk.joints, j)
		sk.inverse = append(sk.inverse, mgl32.Ident4())
	}
	var pose dualPose
	sk.dualPose(&pose)
	m, n := pose.blend(gfx.Influence{Joints: [4]uint16{0, 1, 2}, Weights: [4]float32{.15, .6, .25}})
	got := m.Mul4x1(Vec4{.45, .81, -.15, 1}).Vec3()
	normal := n.Mul3x1(Vec3{.92, -.56, .17}).Normalize()
	if got.Sub(Vec3{-1.2768443, 1.3274269, -.26435885}).Len() > 1e-5 ||
		normal.Sub(Vec3{-.7208449, .6680283, .18471827}).Len() > 1e-5 || parallelBasis(m.Mat3(), n) {
		t.Fatal(got, normal)
	}
	// Changing quaternion representatives must not change the transform.
	pose.joints[1].real = pose.joints[1].real.Scale(-1)
	pose.joints[1].dual = pose.joints[1].dual.Scale(-1)
	if other, dir := pose.blend(gfx.Influence{Joints: [4]uint16{0, 1, 2}, Weights: [4]float32{.15, .6, .25}}); other != m || dir != n {
		t.Fatal("opposite hemisphere changed the result")
	}
}

const dualMethod = "token primvars:skel:skinningMethod=\"dualQuaternion\"\n "

func TestDualQuaternionDrawAndPick(t *testing.T) {
	data := strings.Replace(skelSheet, "def Mesh", dualMethod+"def Mesh", 1)
	data = strings.Replace(data, "[3,1,1,1]", "[1,1,1,1]", 1)
	root, parts := usdSkelModel(t, data)
	o := parts[0]
	s := New().Scene()
	s.Add(root)
	// Opposite 80 degree rotations cancel with no radial collapse.
	for j, joint := range o.skin.joints {
		joint.Rotation = mgl32.QuatRotate(float32(1-2*j)*80*math.Pi/180, Vec3{0, 1, 0})
	}
	draw := func(wantCPU bool) {
		t.Helper()
		draws := 0
		s.renderItems(func(d drawItem, cpu *Geometry) {
			draws++
			if (cpu != nil) != wantCPU {
				t.Fatalf("CPU pose %v, expected %v", cpu != nil, wantCPU)
			}
			if cpu != nil {
				if !slices.Equal(cpu.vertices, o.posed().vertices) {
					t.Fatal("fallback changed the pose")
				}
				return
			}
			if d.geometry == o.Geometry || o.skin.size() != 2 {
				t.Fatal("expected two ordered blends")
			}
			var palette [2]Mat4
			o.skin.fill(palette[:])
			expected := o.posed()
			for i, f := range d.geometry.influences {
				p := d.geometry.point(uint32(i))
				got := palette[f.Joints[0]].Mul4x1(p.Vec4(1)).Vec3()
				if got.Sub(expected.point(uint32(i))).Len() > 1e-5 || f.Weights[0] != 1 {
					t.Fatal("incorrect palette", f, got)
				}
			}
		})
		if draws != 1 {
			t.Fatal(draws)
		}
	}
	draw(false)
	if h, hit := s.RaycastRay(Vec3{.85, .47, 2}, Vec3{0, 0, -1}); !hit || h.Object != o {
		t.Fatal("lost outer edge during twist")
	}
	if _, hi, ok := root.Bounds(); !ok || hi[0] < .999 {
		t.Fatal("collapsed bounds", hi)
	}
	o.skin.joints[0].Scale = Vec3{2, .75, 1}
	draw(true)
	o.skin.joints[0].Scale = Vec3{1, 1, 1}
	draw(false)
	root.Position = Vec3{1e8, -1e9, 1e10}
	root.Scale = Vec3{.01, .01, .01}
	if o.posed().point(1).Sub(o.Geometry.point(1)).Len() > 1e-5 {
		t.Fatal("shared parent entered joint blend")
	}
}

func TestDualQuaternionDenseWeights(t *testing.T) {
	count := gfx.MaxPaletteJoints + 1
	points, indices := make([]Vec3, count), make([]uint32, count)
	for i := range points {
		points[i] = Vec3{1, 0, 0}
		indices[i] = uint32(i)
	}
	g, err := NewPrimitive(PointList, points, nil, indices)
	if err != nil {
		t.Fatal(err)
	}
	for i := range points {
		w := float32(i) / float32(count-1)
		g.influences = append(g.influences, gfx.Influence{Joints: [4]uint16{0, 1}, Weights: [4]float32{w, 1 - w}})
	}
	o := Mesh(g, nil)
	root := Group("rig")
	a, b := Group("a"), Group("b")
	root.Add(a)
	root.Add(b)
	a.Rotation = mgl32.QuatRotate(1, Vec3{0, 1, 0})
	b.Rotation = a.Rotation.Conjugate()
	o.skin = &skin{mesh: root, joints: []*Object{a, b}, inverse: []Mat4{mgl32.Ident4(), mgl32.Ident4()}, dual: &dualBinding{root: root, bind: mgl32.Ident4(), layout: dualUpload(g)}}
	s := New().Scene()
	s.Add(o)
	draws := 0
	s.renderItems(func(d drawItem, cpu *Geometry) {
		draws++
		if cpu == nil || len(d.geometry.influences) != 0 || cpu.Points() != count {
			t.Fatal("missing dense fallback")
		}
		for i := range points {
			if math.Abs(float64(cpu.point(uint32(i)).Len())-1) > 1e-5 {
				t.Fatalf("point %d lost volume", i)
			}
		}
	})
	if draws != 1 || len(g.influences) != count {
		t.Fatal("rest geometry lost")
	}
}

func TestDualQuaternionExportPreservesPlayback(t *testing.T) {
	data := strings.Replace(skelBlend, "def Mesh", dualMethod+`rel skel:skeleton=</Faces/S>
    def Skeleton "S" {
        uniform token[] joints=["Only"]
        uniform matrix4d[] bindTransforms=[`+skelIdentity+`]
        uniform matrix4d[] restTransforms=[((0,1,0,0),(-1,0,0,0),(0,0,1,0),(1,2,3,1))]
    }
    int[] primvars:skel:jointIndices=[0] (interpolation="constant")
    float[] primvars:skel:jointWeights=[1] (interpolation="constant")
    def Mesh`, 1)
	root, parts := usdSkelModel(t, data)
	root.Mixer.Seek(.5)
	root.Mixer.Pause()
	part := parts[0]
	before := slices.Clone(part.Weights)
	want := Vec3{-1, 3, 3}
	if got := part.posed().point(1); got.Sub(want).Len() > 1e-5 {
		t.Fatal("shape must precede skin", got)
	}
	var buf bytes.Buffer
	if err := root.WriteSceneGLB(&buf); err != nil {
		t.Fatal(err)
	}
	if root.Mixer.Time() != .5 || root.Mixer.Playing() || !slices.Equal(before, part.Weights) {
		t.Fatal("export changed live playback")
	}
	exported, err := DecodeGLB(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if exported.Mixer == nil || !exported.Mixer.Play(0) {
		t.Fatal("lost weight-only animation")
	}
	exported.Mixer.Seek(.5)
	var restored *Object
	exported.Visit(func(o *Object) {
		if o.Geometry != nil {
			restored = o
		}
	})
	if restored == nil || restored.skin != nil || restored.posed().point(1).Sub(want).Len() > 1e-5 {
		t.Fatal("incorrect baked shape")
	}
	limit := deformationExport{deltas: 2_000_000}
	if _, err := limit.bake(part, 0, []*Mixer{root.Mixer}, &frameSequence{}); err == nil {
		t.Fatal("excessive bake accepted")
	}
}
