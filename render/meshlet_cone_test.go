package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/assets/bake/meshopt"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/testscene"
)

// withMeshlets splits the mesh as the baker does.
func withMeshlets(m *gfx.MeshData) *gfx.MeshData {
	n := m.Format.Floats()
	var positions []float32
	for i := 0; i < len(m.Vertices); i += n {
		positions = append(positions, m.Vertices[i:i+3]...)
	}
	out := *m
	indices, clusters := meshopt.BuildMeshlets(positions, 3, m.Indices, 64, 124)
	out.Indices, out.Meshlets = indices, nil
	for _, c := range clusters {
		out.Meshlets = append(out.Meshlets, gfx.Meshlet{FirstIndex: c.FirstIndex, IndexCount: c.IndexCount, Center: c.Center,
			Radius: c.Radius, ConeAxis: c.ConeAxis, ConeCutoff: c.ConeCutoff, ConeApex: c.ConeApex})
	}
	return &out
}

// parallelReverseZ is an orthographic view of the given half extent.
func parallelReverseZ(half, near, far float32) mgl32.Mat4 {
	return mgl32.Mat4{0: 1 / half, 5: 1 / half, 10: 1 / (far - near), 14: far / (far - near), 15: 1}
}

// Culling meshlets by their cones may only drop triangles that face away,
// whatever the shape of the instance and the kind of view.
func TestMeshletConesKeepPicture(t *testing.T) {
	s := newStage(t, 128, 128, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	sphere := testscene.SphereMesh(48, 96)
	meshes := [2]gfx.MeshID{s.mesh(sphere), s.mesh(withMeshlets(sphere))}
	red := s.unlit(mgl32.Vec4{1, 0, 0, 1})
	perspective := gfx.PerspectiveReverseZ(1, 1, .1)
	place := func(x, y, z, sx, sy, sz float32) mgl32.Mat4 {
		return mgl32.Translate3D(x, y, z).Mul4(mgl32.Scale3D(sx, sy, sz))
	}
	for _, c := range []struct {
		name  string
		model mgl32.Mat4
		proj  mgl32.Mat4
	}{
		{"even", place(0, 0, -4, 1, 1, 1), perspective},
		{"mirrored", place(0, 0, -4, -1, 1, 1), perspective},
		{"flat", place(0, -1, -4, 1.5, .15, 1.5), perspective},
		{"flat mirrored", place(0, -1, -4, 1.5, -.15, 1.5), perspective},
		{"tall", place(0, 0, -4, .3, 2, .3), perspective},
		{"deep", place(1, 0, -6, .5, .5, 4), perspective},
		{"turned", mgl32.Translate3D(0, 0, -4).Mul4(mgl32.HomogRotate3DZ(.7)).Mul4(mgl32.Scale3D(1.5, .3, 1)), perspective},
		{"parallel", place(1.9, 0, -1.5, 1, 1, 1), parallelReverseZ(3, .1, 50)},
		{"parallel tall", place(1.9, 0, -1.5, .5, 2, 1), parallelReverseZ(3, .1, 50)},
	} {
		t.Run(c.name, func(t *testing.T) {
			s.p.Views[0].Proj = c.proj
			var covered [2]int
			for k, id := range meshes {
				s.p.Instances = []gfx.Instance{{Mesh: id, Material: red, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: c.model}}
				img := s.draw()
				for i := 0; i < len(img.Pix); i += 4 {
					if img.Pix[i] > 128 {
						covered[k]++
					}
				}
			}
			if s.r.cull.nJobs != 1 {
				t.Fatal("the meshlets were not culled")
			}
			v, err := s.r.MeshletVisibility(0, s.p.Views[0])
			if err != nil {
				t.Fatal(err)
			}
			if v.Visible == 0 || v.Backfacing == 0 {
				t.Error("the far side of the sphere should face away", v)
			}
			if covered[0] == 0 || covered[0] != covered[1] {
				t.Errorf("%d pixels with meshlets, %d without", covered[1], covered[0])
			}
		})
	}
}
