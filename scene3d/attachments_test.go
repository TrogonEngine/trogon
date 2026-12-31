package scene3d

import (
	"bytes"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
)

func TestCameraAndLightNodes(t *testing.T) {
	model := Group("studio")
	model.Add(Mesh(Box(1, 1, 1), Paint(0xffffff)))
	rail := Group("rail")
	model.Add(rail)
	rail.Scale = Vec3{4, 2, 3}
	rail.Position = Vec3{0, 0, 1}
	lens := &CameraLens{Name: "Plan", Kind: OrthographicLens, XMag: 3, YMag: 2, Near: 0, Far: 12}
	camera := Group("Camera")
	camera.Position[2] = 2
	camera.Lens = lens
	rail.Add(camera)
	spot := Group("Spot")
	spot.Punctual = &PunctualLight{Name: "Lamp", Kind: PunctualSpot, Color: Vec3{.25, .5, 1}, Intensity: 7, Range: 10, Inner: .2, Outer: .45}
	spot.Rotation = mgl32.QuatRotate(math.Pi/4, Vec3{0, 1, 0})
	spot.Position = Vec3{2, 1, 3}
	rail.Add(spot)
	second := Group("Second")
	second.Punctual = spot.Punctual
	second.Lens = lens
	model.Add(second)
	var out bytes.Buffer
	if err := model.WriteSceneGLB(&out); err != nil {
		t.Fatal(err)
	}
	s := New().Scene()
	root, err := s.LoadGLBBytes(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	nodes := root.Cameras()
	if len(nodes) != 2 || nodes[0].Lens != nodes[1].Lens || *nodes[0].Lens != *lens {
		t.Fatal("lens or reference lost")
	}
	free := s.Camera
	if !s.UseCamera(nodes[0]) || s.Camera.Position != (Vec3{0, 0, 7}) || s.Camera.OrthoHeight != 4 || s.Camera.Aspect != 1.5 {
		t.Fatal(s.Camera)
	}
	if o, dir := s.Camera.Ray(1, -1, 2); o != (Vec3{3, -2, 7}) || dir != (Vec3{0, 0, -1}) {
		t.Fatal(o, dir)
	}
	if h, ok := s.Raycast(0, 0, 2); !ok || h.Distance != 6.5 {
		t.Fatal(h)
	}
	nodes[0].Lens.Far = 5
	if _, ok := s.Raycast(0, 0, 2); ok {
		t.Fatal("hit beyond embedded far plane")
	}
	nodes[0].Position[2] = 1
	if h, ok := s.Raycast(0, 0, 2); !ok || h.Distance != 3.5 {
		t.Fatal("camera did not follow node", h)
	}
	s.resolveLights()
	lights := s.frameLights.local
	if len(lights) != 2 || lights[0].Position != (Vec3{8, 2, 10}) || lights[0].Range != 10 || lights[0].Type != LightSpot || lights[0].Direction.Sub(Vec3{-1, 0, -1}.Normalize()).Len() > 1e-6 {
		t.Fatal(lights)
	}
	nodes[0].parent.Hidden = true
	s.resolveLights()
	if len(s.frameLights.local) != 1 {
		t.Fatal("hidden rig still contributes")
	}
	root.Remove()
	s.resolveLights()
	s.syncCamera()
	if s.Camera != free || len(s.frameLights.local) != 0 || s.UseCamera(nodes[0]) {
		t.Fatal("detached rig retained")
	}
}

func TestPerspectiveCameraProjection(t *testing.T) {
	n := Group("lens")
	n.Lens = &CameraLens{Near: .125, Far: 8, Aspect: 1.5, FovY: 1.1}
	c, ok := n.WorldCamera()
	if !ok {
		t.Fatal("bad lens")
	}
	for _, reverse := range []bool{false, true} {
		p := c.projection(2, reverse)
		_, dir := c.Ray(1, 1, 2)
		v := p.Mul4x1(dir.Vec4(1))
		if math.Abs(float64(v[0]/v[3]-1)) > 1e-5 || math.Abs(float64(v[1]/v[3]-1)) > 1e-5 {
			t.Fatal("ray and projection disagree")
		}
		z := func(depth float32) float32 { v := p.Mul4x1(Vec4{0, 0, -depth, 1}); return v[2] / v[3] }
		a, b := float32(-1), float32(1)
		if reverse {
			a, b = 1, 0
		}
		if math.Abs(float64(z(c.Near)-a)) > 1e-5 || math.Abs(float64(z(c.Far)-b)) > 1e-5 {
			t.Fatal("bad clip planes", reverse, p)
		}
	}
}

func TestInvalidCameraAndLightAreAtomic(t *testing.T) {
	for _, edit := range []func(*gltf.Document){
		func(d *gltf.Document) { d.Nodes[0].Camera = gltf.Index(0) },
		func(d *gltf.Document) {
			d.Nodes[0].Camera = gltf.Index(0)
			d.Cameras = []*gltf.Camera{{Perspective: &gltf.Perspective{Yfov: 1.1, Znear: -1}}}
		},
		func(d *gltf.Document) {
			d.Nodes[0].Extensions = gltf.Extensions{punctualExtension: map[string]int{"light": 0}}
		},
		func(d *gltf.Document) {
			d.Extensions = gltf.Extensions{punctualExtension: map[string]any{"lights": []any{map[string]any{"type": "point", "range": -1}}}}
		},
	} {
		s := New().Scene()
		if _, err := s.LoadGLBBytes(sample(t, edit)); err == nil || len(s.children) != 0 {
			t.Fatal("accepted invalid attachment")
		}
	}
}
