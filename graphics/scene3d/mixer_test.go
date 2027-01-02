package scene3d

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

func animatedSample(d *gltf.Document) {
	d.Nodes = append(d.Nodes, &gltf.Node{Name: "Joint"})
	d.Scenes[0].Nodes = append(d.Scenes[0].Nodes, 1)
	d.Nodes[0].Skin = gltf.Index(0)
	d.Nodes[0].Translation = [3]float64{7, 0, 0}
	d.Skins = []*gltf.Skin{{Joints: []int{1}}}
	p := d.Meshes[0].Primitives[0]
	p.Attributes["JOINTS_0"] = modeler.WriteJoints(d, make([][4]uint16, 3))
	p.Attributes["WEIGHTS_0"] = modeler.WriteWeights(d, [][4]float32{{1}, {1}, {1}})
	p.Targets = []gltf.PrimitiveAttributes{{"POSITION": modeler.WritePosition(d, [][3]float32{{}, {}, {0, 2, 0}})}}
	times := modeler.WriteAccessor(d, gltf.TargetNone, []float32{0, 1.5})
	for j, mode := range []gltf.Interpolation{gltf.InterpolationLinear, gltf.InterpolationStep, gltf.InterpolationCubicSpline} {
		pos := [][3]float32{{0, 0, 0}, {3, 0, 0}}
		if j == 1 {
			pos[0][0] = -1
		}
		if j == 2 {
			pos = [][3]float32{{}, {}, {4, 0, 0}, {}, {3, 0, 0}, {}}
		}
		a := &gltf.Animation{
			Channels: []*gltf.AnimationChannel{
				{Target: gltf.AnimationChannelTarget{Node: gltf.Index(1), Path: gltf.TRSTranslation}},
				{Sampler: 1, Target: gltf.AnimationChannelTarget{Node: gltf.Index(0), Path: gltf.TRSWeights}},
			},
			Samplers: []*gltf.AnimationSampler{
				{Input: times, Output: modeler.WriteAccessor(d, gltf.TargetNone, pos), Interpolation: mode},
				{Input: times, Output: modeler.WriteAccessor(d, gltf.TargetNone, []float32{0, 1})},
			},
		}
		d.Animations = append(d.Animations, a)
	}
}

func TestPoseAndMixer(t *testing.T) {
	s := New().Scene()
	root, err := s.LoadGLBBytes(sample(t, animatedSample))
	if err != nil {
		t.Fatal(err)
	}
	m := root.Mixer
	if m == nil || len(m.Clips()) != 3 || m.Clips()[0].Duration != 1.5 || m.Play(3) || !m.Play(0) {
		t.Fatal("clips")
	}
	m.Update(.75)
	check := func(x, y float32) {
		t.Helper()
		lo, hi, ok := root.Bounds()
		if !ok || math.Abs(float64(lo[0]-x)) > 1e-4 || math.Abs(float64(hi[1]-y)) > 1e-4 {
			t.Fatalf("got %v..%v, want x=%v y=%v", lo, hi, x, y)
		}
	}
	check(1.5, 2)
	m.Pause()
	m.Update(1)
	check(1.5, 2)
	s.Camera.Position = Vec3{1.6, 1.3, 4}
	s.Camera.Target = Vec3{1.6, 1.3, 0}
	if hit, _ := s.Pick(0, 0, 1); hit == nil {
		t.Fatal("missed deformed triangle")
	}
	var buf bytes.Buffer
	if err := root.WriteGLB(&buf); err != nil {
		t.Fatal(err)
	}
	pose, err := DecodeGLB(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if a, b, _ := pose.Bounds(); pose.Mixer != nil || a[0] != 1.5 || b[1] != 2 {
		t.Fatalf("snapshot %v %v", a, b)
	}
	m.CrossFade(1, .5)
	check(1.5, 2)
	m.Update(.25)
	check(.5, 1+2*(1.25/1.5)/2)
	m.CrossFade(2, .4)
	check(.5, 1+2*(1.25/1.5)/2)
	m.Seek(.75)
	check(2.25, 2)
	m.Play(1)
	m.Update(1)
	check(-1, 1+2.0/1.5)
	m.Loop = false
	m.Update(2)
	check(3, 3)
	if m.Playing() {
		t.Fatal("non-looping clip still running")
	}
	m.Speed = -1
	m.Loop = true
	m.Play(0)
	m.Update(1.75)
	check(2.5, 1+2*1.25/1.5)
	m.Seek(-1)
	check(0, 1)
	m.Resume()
	m.Update(float32(math.NaN()))
	check(0, 1)
}

func TestAnimationErrorsAreAtomic(t *testing.T) {
	for _, edit := range []func(*gltf.Document){
		func(d *gltf.Document) { d.Skins[0].Joints[0] = 55 },
		func(d *gltf.Document) { d.Skins[0].Joints = nil },
		func(d *gltf.Document) {
			d.Meshes[0].Primitives[0].Attributes["JOINTS_0"] = modeler.WriteJoints(d, [][4]uint16{{1}, {}, {}})
		},
		func(d *gltf.Document) { d.Nodes[0].Weights = []float64{1, 2} },
		func(d *gltf.Document) {
			d.Animations[0].Samplers[0].Input = modeler.WriteAccessor(d, gltf.TargetNone, []float32{0, 0})
		},
		func(d *gltf.Document) { d.Animations[0].Channels[0].Target.Path = gltf.TRSRotation },
		func(d *gltf.Document) {
			d.Animations[0].Channels = append(d.Animations[0].Channels, d.Animations[0].Channels[0])
		},
		func(d *gltf.Document) { d.Animations[2].Samplers[0].Interpolation = gltf.InterpolationStep },
	} {
		s := New().Scene()
		if _, err := s.LoadGLBBytes(sample(t, func(d *gltf.Document) { animatedSample(d); edit(d) })); err == nil || len(s.children) > 0 {
			t.Fatal("accepted invalid animation")
		}
	}
}

func TestSceneAnimationRoundTrip(t *testing.T) {
	root, err := DecodeGLB(sample(t, func(d *gltf.Document) {
		animatedSample(d)
		// Both primitives share a morph track, but have separate mesh nodes
		// in the exported hierarchy.
		p := d.Meshes[0].Primitives[0]
		d.Meshes[0].Primitives = append(d.Meshes[0].Primitives, p)
		d.Animations[1].Channels = d.Animations[1].Channels[:1]
	}))
	if err != nil {
		t.Fatal(err)
	}
	root.Mixer.Play(0)
	root.Mixer.Seek(.9)
	var buf bytes.Buffer
	if err = root.WriteSceneGLB(&buf); err != nil {
		t.Fatal(err)
	}
	if root.Mixer.Time() != .9 {
		t.Fatal("save changed playback")
	}
	got, err := DecodeGLB(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if got.Mixer == nil || len(got.Mixer.Clips()) != 3 {
		t.Fatal("lost animation")
	}
	for i, clip := range root.Mixer.Clips() {
		root.Mixer.Play(i)
		got.Mixer.Play(i)
		for _, sec := range []float32{0, .375, .75, 1.5} {
			root.Mixer.Seek(sec)
			got.Mixer.Seek(sec)
			lo, hi, _ := root.Bounds()
			count := 0
			got.Visit(func(o *Object) {
				if o.Geometry == nil {
					return
				}
				count++
				a, b, _ := o.Bounds()
				if !a.ApproxEqual(lo) || !b.ApproxEqual(hi) {
					t.Fatalf("%s at %v: %v..%v, want %v..%v", clip.Name, sec, a, b, lo, hi)
				}
			})
			if count != 2 {
				t.Fatal("lost mesh")
			}
		}
	}
	root.children[1].Hidden = true
	buf.Reset()
	if root.WriteSceneGLB(&buf) == nil || buf.Len() != 0 {
		t.Fatal("exported missing joint")
	}
}

func TestSparseMorph(t *testing.T) {
	for _, index := range []uint32{2, 3} {
		data := sample(t, func(d *gltf.Document) {
			animatedSample(d)
			p := d.Meshes[0].Primitives[0]
			a := d.Accessors[p.Targets[0]["POSITION"]]
			i := d.Accessors[modeler.WriteAccessor(d, gltf.TargetNone, []uint32{index})]
			v := d.Accessors[modeler.WriteAccessor(d, gltf.TargetNone, [][3]float32{{0, 2, 0}})]
			a.BufferView = nil
			a.Sparse = &gltf.Sparse{Count: 1,
				Indices: gltf.SparseIndices{BufferView: *i.BufferView, ComponentType: i.ComponentType},
				Values:  gltf.SparseValues{BufferView: *v.BufferView}}
		})
		root, err := DecodeGLB(data)
		if index == 3 {
			if err == nil {
				t.Fatal("accepted out-of-range sparse index")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		root.Mixer.Play(0)
		root.Mixer.Seek(.75)
		if lo, hi, _ := root.Bounds(); lo[0] != 1.5 || hi[1] != 2 || lo[1] != 0 {
			t.Fatalf("sparse pose %v..%v", lo, hi)
		}
	}
}

// Read and check the actual column-major bytes. A paired transpose on
// import and export would also round-trip, but move the joint in other tools.
func TestInverseBindMatrixLayout(t *testing.T) {
	want := Mat4{0, 1, 0, 0, -1, 0, 0, 0, 0, 0, 1, 0, 2, -3, .5, 1}
	var wire []byte
	for _, x := range want {
		wire = binary.LittleEndian.AppendUint32(wire, math.Float32bits(x))
	}
	input := sample(t, func(d *gltf.Document) {
		animatedSample(d)
		index := modeler.WriteBufferView(d, gltf.TargetNone, wire)
		d.Skins[0].InverseBindMatrices = gltf.Index(len(d.Accessors))
		d.Accessors = append(d.Accessors, &gltf.Accessor{BufferView: gltf.Index(index), ComponentType: gltf.ComponentFloat, Type: gltf.AccessorMat4, Count: 1})
	})
	root, err := DecodeGLB(input)
	if err != nil {
		t.Fatal(err)
	}
	if got := root.children[0].children[0].skin.inverse[0]; got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
	var buf bytes.Buffer
	if err = root.WriteSceneGLB(&buf); err != nil {
		t.Fatal(err)
	}
	var doc gltf.Document
	if err = gltf.NewDecoder(&buf).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	a := doc.Accessors[*doc.Skins[0].InverseBindMatrices]
	view := doc.BufferViews[*a.BufferView]
	if view.Target != gltf.TargetNone {
		t.Fatal("inverse bind matrix marked as vertex data")
	}
	for _, node := range doc.Nodes {
		for _, id := range node.Children {
			if doc.Nodes[id].Skin != nil {
				t.Fatal("exported identity skin under a parent transform")
			}
		}
	}
	start := view.ByteOffset + a.ByteOffset
	if !bytes.Equal(doc.Buffers[view.Buffer].Data[start:start+64], wire) {
		t.Fatal("export changed matrix byte order")
	}
}
