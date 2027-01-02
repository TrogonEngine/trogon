package render

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// The weights the probes get put every vertex where the raster pass does.
func TestGIPlayWeights(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{RetainGISources: true})
	defer closeAll(t, r, dev)
	m := slider(t)
	id, err := r.CreateMesh(m)
	if err != nil {
		t.Fatal(err)
	}
	_, words, err := packBaked(m, 4)
	if err != nil {
		t.Fatal(err)
	}
	targets := r.autoGI.src.Meshes[id].Morphs
	p := packet([]gfx.MeshID{id, id}, 2)
	p.Morphs = []gfx.MorphWeight{{Target: 2, Weight: 5}}
	p.Instances[1].Morphs = gfx.MorphRange{Count: 1} // means nothing to this mesh
	for _, play := range []gfx.ClipPlay{
		{Speed: 1}, {Start: 9}, {Start: .3, Speed: -.1}, {Clip: 1, Speed: 1, Start: .1},
		{Clip: 0, Speed: 1, Next: 1, NextSpeed: 2, Blend: .3}, {Next: 2, NextStart: .5, Blend: 1},
	} {
		for _, seconds := range []float64{0, .6, 1000.4} {
			p.Plays, p.PlaySeconds = p.Plays[:0], seconds
			p.Instances[0].Play = p.AddPlay(play)
			q := *p
			r.giPlays(&q)
			if p.Instances[0].Play == 0 || len(p.Morphs) != 1 || q.Instances[1].Morphs.Count != 0 || q.Instances[0].Play != 0 {
				t.Fatal("changed the packet or left weights", q.Instances)
			}
			set := q.Instances[0].Morphs
			active := playActive(p, 1, m.Baked.Clips)
			for v := range 4 {
				rest := mgl32.Vec3(m.Vertices[v*12:][:3])
				got := rest
				for _, w := range q.Morphs[set.First:][:set.Count] {
					got = got.Add(mgl32.Vec3(targets[w.Target].Position[v]).Mul(w.Weight))
				}
				if want := (rtVertex{pos: rest}).baked(uint32(v), words, active).pos; got.Sub(want).Len() > 1e-4 {
					t.Fatalf("%+v at %v: vertex %d at %v, want %v", play, seconds, v, got, want)
				}
			}
		}
	}
	q := *p
	if n := testing.AllocsPerRun(10, func() { q = *p; r.giPlays(&q) }); n != 0 {
		t.Error("a steady frame allocates", n)
	}
}

// A glowing mesh lights the floor where its motion puts it.
func TestAutomaticGIFollowsPlay(t *testing.T) {
	s := newIndirectStage(t, 48, 48, Config{DynamicGI: GIConfig{Enabled: true, Quality: "low", Rays: 32, Bounces: 1, Sweeps: 2, DisableSky: true},
		AntiAliasing: AAOff, NoBackgroundPrewarm: true, DisableRayTracing: true})
	r := s.r
	d := defaultMaterialDesc()
	d.Params.Emissive = mgl32.Vec3{5, 5, 5}
	glow, err := r.CreateMaterial(&d)
	if err != nil {
		t.Fatal(err)
	}
	m := shapes.CubeMesh()
	n, away := m.Format.Floats(), float32(200)
	if m.Baked, err = gfx.BakeVertices(m, []gfx.VertexClip{{Name: "leave", Rate: 1, Steps: 2, Step: func(k int, out *gfx.VertexStep) error {
		for i := range out.Positions {
			v := m.Vertices[i*n:]
			out.Positions[i], out.Normals[i] = mgl32.Vec3{v[0], v[1] + away*float32(k), v[2]}, mgl32.Vec3(v[3:6])
		}
		return nil
	}}}); err != nil {
		t.Fatal(err)
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Environment.Intensity = .00001
	s.p.Views[0].View = mgl32.HomogRotate3DX(.6)
	s.p.Instances = []gfx.Instance{
		{Mesh: s.mesh(shapes.CubeMesh()), Color: white, Transform: mgl32.Translate3D(0, -2, 0).Mul4(mgl32.Scale3D(40, .5, 40))},
		{Mesh: s.mesh(m), Material: glow, Color: white, Transform: mgl32.Translate3D(0, 2, -3), Play: s.p.AddPlay(gfx.ClipPlay{Speed: 1})},
	}
	floor := func(seconds float64) float32 {
		s.p.PlaySeconds = seconds
		given := slices.Clone(s.p.Instances)
		out := s.settle(30)[36*48+24][0]
		if left, on := r.GIProgress(); !on || left != 0 || !slices.Equal(given, s.p.Instances) || len(s.p.Morphs) != 0 {
			t.Fatal("GI on", on, "pending", left)
		}
		return out
	}
	for _, host := range []bool{false, true} {
		if host {
			if err := r.SetDynamicGI(GIConfig{}); err != nil {
				t.Fatal(err)
			}
			if err := r.SetDynamicGI(GIConfig{Enabled: true, Quality: "low", Rays: 32, Bounces: 1, Sweeps: 2, DisableSky: true}); err != nil {
				t.Fatal(err)
			}
			r.autoGI.hostDeformation = true
		}
		if near, far, back := floor(0), floor(1), floor(0); near < .1 || far > .01*near || mgl32.Abs(back-near) > .05*near {
			t.Errorf("host %v: floor %v beside the lamp, %v after it left, %v when it is back", host, near, far, back)
		}
	}
}
