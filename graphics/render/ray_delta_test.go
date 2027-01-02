package render

import (
	"bytes"
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/lighting/dynamicgi/windfield"
)

func TestRayDeltaDeformation(t *testing.T) {
	for _, mode := range []string{"portable", "native", "vertex-storage"} {
		t.Run(mode, func(t *testing.T) {
			r, dev := newRenderer(t, null.Config{}, Config{HardwareRayQueries: mode != "portable", AntiAliasing: AATemporal, GPUInstances: true})
			defer closeAll(t, r, dev)
			cache := &rayCacheTestDevice{Device: dev}
			switch mode {
			case "native":
				r.dev = cache
			case "vertex-storage":
				r.dev = &rayPlaybackDevice{rayCacheTestDevice: cache, scene: &r.rt}
			}
			rest, err := r.CreateMesh(cube())
			if err != nil {
				t.Fatal(err)
			}
			m := cube()
			m.Skin = make([]gfx.Influence, 3)
			for i := range m.Skin {
				m.Skin[i].Weights[0] = 1
			}
			m.Morphs = []gfx.MorphTarget{{Vertices: []uint32{0, 1, 2}, Position: [][3]float32{{0, 0, 1}, {0, 0, 1}, {0, 0, 1}}}}
			mesh, err := r.CreateMesh(m)
			if err != nil {
				t.Fatal(err)
			}
			p := packet([]gfx.MeshID{rest}, 2048)
			p.Environment.RayTracing = true
			for i := range 16 {
				pal, joints := p.AddPalette(1)
				joints[0] = mgl32.Ident4()
				morphs := p.AddMorphs([]float32{.25})
				for _, index := range []int{i, i + 256} {
					in := &p.Instances[index]
					in.Mesh = mesh
					in.Palette = pal
					in.Morphs = morphs
					in.MotionID = uint64(index + 1)
				}
			}
			settle(t, r, p)
			scene := NewScene(p)
			draw := func(want int) {
				t.Helper()
				if drew, err := r.RenderScene(scene); err != nil || !drew || r.RayInstancesVisited() != want {
					t.Fatalf("drew=%t err=%v visited=%d want=%d stats=%+v", drew, err, r.RayInstancesVisited(), want, r.SceneStats())
				}
			}
			draw(2048)
			scene.SetJoint(3, mgl32.Translate3D(.1, 0, 0))
			scene.SetMorph(7, gfx.MorphWeight{Weight: .5})
			draw(4)
			if mode != "portable" && r.RayBuildStats().Refit != 2 {
				t.Fatal(r.RayBuildStats())
			}
			if r.spheres[3][3] != r.spheres[259][3] {
				t.Fatal("shared pose bounds diverged")
			}
			p.Views[0].View[12]++
			scene.UpdateFrame(p)
			draw(0)
			if mode != "portable" && !r.RayBuildStats().SceneReused {
				t.Fatal(r.RayBuildStats())
			}
			in := scene.Instance(259)
			in.Transform[12] += .02
			scene.SetInstance(259, in)
			draw(1)
			if mode != "portable" && r.RayBuildStats().Reused != 17 {
				t.Fatal(r.RayBuildStats())
			}
			triangles, nodes := bytes.Clone(r.rt.poses.tris), bytes.Clone(r.rt.poses.nodes)
			records, bounds := bytes.Clone(r.rt.instanceData), slices.Clone(r.spheres)
			placements := slices.Clone(r.rt.native.instances)
			r.rt.poses.valid = 0
			if err := r.Render(&scene.packet); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(triangles, r.rt.poses.tris) || !bytes.Equal(nodes, r.rt.poses.nodes) || !bytes.Equal(records, r.rt.instanceData) || !slices.Equal(bounds, r.spheres) || !slices.Equal(placements, r.rt.native.instances) {
				t.Fatalf("incremental data differ: triangles=%t bottom=%t instances=%t spheres=%t native=%t", bytes.Equal(triangles, r.rt.poses.tris), bytes.Equal(nodes, r.rt.poses.nodes), bytes.Equal(records, r.rt.instanceData), slices.Equal(bounds, r.spheres), slices.Equal(placements, r.rt.native.instances))
			}
		})
	}
}

func TestRayDeltaWind(t *testing.T) {
	for _, mode := range []string{"portable", "native", "vertex-storage"} {
		t.Run(mode, func(t *testing.T) {
			r, dev := newRenderer(t, null.Config{}, Config{HardwareRayQueries: mode != "portable", GPUInstances: true})
			defer closeAll(t, r, dev)
			cache := &rayCacheTestDevice{Device: dev}
			if mode == "native" {
				r.dev = cache
			}
			if mode == "vertex-storage" {
				r.dev = &rayPlaybackDevice{rayCacheTestDevice: cache, scene: &r.rt}
			}
			mesh, err := r.CreateMesh(cube())
			if err != nil {
				t.Fatal(err)
			}
			bend := gfx.WindBend{Sway: .1, Bend: .4}
			mat, err := r.CreateMaterial(&gfx.MaterialDesc{Wind: bend})
			if err != nil {
				t.Fatal(err)
			}
			p := packet([]gfx.MeshID{mesh}, 128)
			p.Environment.RayTracing = true
			p.Instances[3].Material = mat
			p.Instances[7].Material = mat
			settle(t, r, p)
			scene := NewScene(p)
			draw := func(n int) {
				t.Helper()
				p.Frame++
				p.Views[0].View[12] += .01
				scene.UpdateFrame(p)
				if _, err := r.RenderScene(scene); err != nil {
					t.Fatal(err)
				}
				if !r.rt.on || r.RayInstancesVisited() != n || len(r.rt.poses.cache) != 2 {
					t.Fatalf("on=%v, visited=%d want=%d, poses=%d", r.rt.on, r.RayInstancesVisited(), n, len(r.rt.poses.cache))
				}
				if mode == "vertex-storage" {
					if !r.rt.gpu.enabled || r.rt.gpu.failed {
						t.Fatal("wind lost GPU deformation")
					}
					return
				}
				for key, g := range r.rt.poses.cache {
					i := int(key.wind) - 1
					model := scene.Instance(i).Transform
					world := model.Mul4x1(mgl32.Vec4{0, 1, 0, 1}).Vec3()
					want := windfield.Position(p.Environment.Wind, bend, world, 1, 0)
					offset := uint64(g.triOff)*rayTriangleSize - r.rt.staticTris
					got := model.Mul4x1(rayPosition(r.rt.poses.tris[offset+32:]).Vec4(1)).Vec3()
					if !got.ApproxEqualThreshold(want, 1e-5) {
						t.Fatalf("instance %d got %v want %v", i, got, want)
					}
				}
			}
			draw(128)
			p.Environment.Wind = weather.Wind{Velocity: mgl32.Vec2{4, 1}, Gust: .5}
			draw(2)
			draw(0)
			in := scene.Instance(3)
			in.Transform = mgl32.Translate3D(3, 0, -1).Mul4(mgl32.Scale3D(2, 2, 2))
			scene.SetInstance(3, in)
			p.Environment.Wind.Seconds = .7
			draw(2)
			in.Transform = mgl32.Translate3D(3, 0, -3)
			scene.SetInstance(3, in)
			draw(1)
			p.Environment.Wind = weather.Wind{}
			draw(2)
		})
	}
}

// Wind bends a skinned mesh from the pose of its clip, although the clip
// holds still and the packet's own joints are not written.
func TestRayDeltaHeldPoseWind(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{AntiAliasing: AAOff, GPUInstances: true})
	defer closeAll(t, r, d)
	r.dev = &playbackDevice{Device: d}
	p := posedShadowScene(t, r, 6)
	p.Environment.RayTracing = true
	mat, err := r.CreateMaterial(&gfx.MaterialDesc{Wind: gfx.WindBend{Sway: .1, Bend: .4}})
	if err != nil {
		t.Fatal(err)
	}
	for i := range p.Instances {
		p.Instances[i].Material = mat
	}
	p.Environment.Wind = weather.Wind{Velocity: mgl32.Vec2{4, 1}, Gust: .5}
	clip, err := NewPoseClip(2, []mgl32.Mat4{mgl32.Ident4(), mgl32.Translate3D(0, 5, 0)})
	if err != nil {
		t.Fatal(err)
	}
	clear(p.Joints)
	if err := r.SetPosePlayback(clip, make([]PoseTrack, 6)); err != nil {
		t.Fatal(err)
	}
	settle(t, r, p)
	scene := NewScene(p)
	if _, err := r.RenderScene(scene); err != nil {
		t.Fatal(err)
	}
	p.Environment.Wind.Seconds = .1
	scene.UpdateFrame(p)
	if _, err := r.RenderScene(scene); err != nil {
		t.Fatal(err)
	}
	if !r.GPUAnimationStats().GPU || !r.rt.on || r.RayInstancesVisited() != 6 {
		t.Fatalf("no patch of the ray scene: %+v, visited %d", r.GPUAnimationStats(), r.RayInstancesVisited())
	}
	patched := bytes.Clone(r.rt.poses.tris)
	r.rt.poses.valid = 0
	if err := r.Render(&scene.packet); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(patched, r.rt.poses.tris) {
		t.Fatalf("the first corner is at %v, a new collection puts it at %v", rayPosition(patched), rayPosition(r.rt.poses.tris))
	}
}

// A pose that cannot be traced stops the patch after a box has already
// moved. The boxes above it must still enclose it in the next frame.
func TestRayDeltaBrokenPose(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{GPUInstances: true})
	defer closeAll(t, r, d)
	rest, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	m := cube()
	m.Skin = make([]gfx.Influence, 3)
	for i := range m.Skin {
		m.Skin[i].Weights[0] = 1
	}
	skinned, err := r.CreateMesh(m)
	if err != nil {
		t.Fatal(err)
	}
	p := packet([]gfx.MeshID{rest}, 64)
	p.Environment.RayTracing = true
	pal, joints := p.AddPalette(1)
	joints[0] = mgl32.Ident4()
	p.Instances[0].Mesh, p.Instances[0].Palette = skinned, pal
	settle(t, r, p)
	scene := NewScene(p)
	draw := func(joint mgl32.Mat4, height float32, rays bool) {
		t.Helper()
		in := scene.Instance(20)
		in.Transform[13] = height
		scene.SetInstance(20, in)
		scene.SetJoint(0, joint)
		if _, err := r.RenderScene(scene); err != nil {
			t.Fatal(err)
		}
		if r.rt.on != rays {
			t.Fatalf("height %g: rays on %v, want %v", height, r.rt.on, rays)
		}
		if !rays {
			return
		}
		nodes := r.rt.tlas.nodes
		for i, n := range nodes {
			if n.count != 0 {
				continue
			}
			for _, c := range nodes[n.leftOrFirst:][:2] {
				for k := range 3 {
					if c.lo[k] < n.lo[k] || c.hi[k] > n.hi[k] {
						t.Fatalf("height %g: node %d leaves a child outside", height, i)
					}
				}
			}
		}
	}
	draw(mgl32.Ident4(), 0, true)
	draw(mgl32.Ident4(), 1, true)
	draw(mgl32.Scale3D(float32(math.NaN()), 1, 1), 5, false)
	draw(mgl32.Ident4(), 5, true)
	draw(mgl32.Ident4(), 6, true)
}
