package headless

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/content/assets/bake/meshopt"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

// clusterScene is a field of 225 rocks of 160,000 triangles each (36
// million in all) under the sun. With clusters, each rock carries a LOD
// chain and meshlets (decision 0018): far rocks draw a coarse level, and
// the GPU culls the meshlets outside the view or facing away. Without,
// every rock draws in full. With walls, a wall with a gateway stands
// across the field, hiding the rocks behind it: occlusion culling's case.
// Rings is the rock's detail: 2 * rings² * 2 triangles. Without lods the
// rocks have meshlets but no LOD chain: every rock is drawn in full detail
// unless culled.
func clusterScene(clusters, walls bool, rings int, lods bool) Scene {
	return func(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
		rock := rockMesh(rings, 2*rings)
		if clusters {
			bakeClusters(rock, lods)
		}
		rockID, err := r.CreateMesh(rock)
		if err != nil {
			return nil, err
		}
		m, err := uploadMeshes(r)
		if err != nil {
			return nil, err
		}
		stone, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "rock", Params: gfx.MaterialParams{
			BaseColor: mgl32.Vec4{0.32, 0.29, 0.26, 1}, Roughness: 0.85}})
		if err != nil {
			return nil, err
		}
		ground, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "ground", Params: gfx.MaterialParams{
			BaseColor: mgl32.Vec4{0.16, 0.22, 0.1, 1}, Roughness: 0.95}})
		if err != nil {
			return nil, err
		}
		p := &gfx.FramePacket{Frame: 1, Revision: 1, Sun: Sun(mgl32.Vec3{0.5, -0.6, 0.4}, 1.6, true),
			Environment: gfx.Environment{Sky: daySky(), Intensity: 0.5}}
		p.Sun.ShadowDistance = 40
		p.Instances = append(p.Instances, Instance(m.quad, ground,
			mgl32.Translate3D(0, 0, -40).Mul4(mgl32.Scale3D(60, 1, 60))))
		seed := uint32(7)
		rnd := func() float32 {
			seed = seed*1664525 + 1013904223
			return float32(seed>>8) / (1 << 24)
		}
		for i := range 15 {
			for j := range 15 {
				x := (float32(i)-7)*4 + (rnd()-0.5)*2.5
				z := -float32(j)*5 - 3 + (rnd()-0.5)*2.5
				s := 0.5 + rnd()*1.1
				t := mgl32.Translate3D(x, s*0.55, z).Mul4(mgl32.HomogRotate3DY(rnd() * 6.28)).
					Mul4(mgl32.HomogRotate3DX((rnd() - 0.5) * 0.6)).Mul4(mgl32.Scale3D(s, s*0.8, s))
				p.Instances = append(p.Instances, Instance(rockID, stone, t))
			}
		}
		if walls {
			wall, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "wall", Params: gfx.MaterialParams{
				BaseColor: mgl32.Vec4{0.55, 0.5, 0.45, 1}, Roughness: 0.9}})
			if err != nil {
				return nil, err
			}
			for _, x := range []float32{-21.5, 21.5} {
				p.Instances = append(p.Instances, Instance(m.box, wall,
					mgl32.Translate3D(x, 2.5, -7).Mul4(mgl32.Scale3D(19.5, 2.5, 0.3))))
			}
		}
		p.Views = []gfx.View{Camera(w, h, mgl32.Vec3{0, 2.2, 4}, mgl32.Vec3{0, 0.5, -20}, 60)}
		return p, nil
	}
}

// bakeClusters gives the mesh meshlets, and with lods a LOD chain with
// meshlets for every level.
func bakeClusters(m *gfx.MeshData, lods bool) {
	stride := m.Format.Floats()
	meshlets := func(idx []uint32) ([]uint32, []gfx.Meshlet) {
		re, ml := meshopt.BuildMeshlets(m.Vertices, stride, idx, 64, 124)
		out := make([]gfx.Meshlet, len(ml))
		for i, c := range ml {
			out[i] = gfx.Meshlet{FirstIndex: c.FirstIndex, IndexCount: c.IndexCount, Center: c.Center, Radius: c.Radius,
				ConeAxis: c.ConeAxis, ConeCutoff: c.ConeCutoff, ConeApex: c.ConeApex}
		}
		return re, out
	}
	if !lods {
		m.Indices, m.Meshlets = meshlets(m.Indices)
		return
	}
	levels := meshopt.LODChain(m.Vertices, stride, m.Indices, 512, gfx.MaxMeshLODs+1)
	m.Indices, m.Meshlets = meshlets(levels[0].Indices)
	for _, l := range levels[1:] {
		idx, ml := meshlets(l.Indices)
		m.LODs = append(m.LODs, gfx.MeshLOD{Indices: idx, Meshlets: ml, Error: l.Error})
	}
}

// rockMesh is a lumpy sphere of rings x segs quads, with smooth normals.
func rockMesh(rings, segs int) *gfx.MeshData {
	m := &gfx.MeshData{Label: "rock", Format: gfx.MeshPosNormalUVTangent}
	var pos []mgl32.Vec3
	for i := 0; i <= rings; i++ {
		v := float64(i) / float64(rings)
		th := v * math.Pi
		for j := 0; j <= segs; j++ {
			u := float64(j) / float64(segs)
			ph := u * 2 * math.Pi
			d := mgl32.Vec3{float32(math.Sin(th) * math.Cos(ph)), float32(math.Cos(th)), float32(math.Sin(th) * math.Sin(ph))}
			x, y, z := float64(d[0]), float64(d[1]), float64(d[2])
			r := 1 + 0.22*math.Sin(2.1*x+1)*math.Sin(2.7*y+2)*math.Sin(3.3*z) + 0.05*math.Sin(7*x+5*y+1)*math.Sin(6*z-3*y) + 0.012*math.Sin(23*z-17*y+11*x)
			pos = append(pos, d.Mul(float32(r)))
		}
	}
	row := segs + 1
	for i := range rings {
		for j := range segs {
			a, b := uint32(i*row+j), uint32((i+1)*row+j)
			m.Indices = append(m.Indices, a, b, a+1, a+1, b, b+1)
		}
	}
	// Smooth normals: the faces' normals summed at each position (so the
	// seam and the poles agree).
	sum := map[mgl32.Vec3]mgl32.Vec3{}
	for t := 0; t < len(m.Indices); t += 3 {
		a, b, c := pos[m.Indices[t]], pos[m.Indices[t+1]], pos[m.Indices[t+2]]
		n := b.Sub(a).Cross(c.Sub(a))
		for _, p := range []mgl32.Vec3{a, b, c} {
			sum[p] = sum[p].Add(n)
		}
	}
	for k, p := range pos {
		n := sum[p]
		if n.Len() > 0 {
			n = n.Normalize()
		}
		if n.Dot(p) < 0 {
			n = n.Mul(-1)
		}
		t := mgl32.Vec3{0, 1, 0}.Cross(n)
		if t.Len() < 1e-4 {
			t = mgl32.Vec3{1, 0, 0}
		}
		t = t.Normalize()
		u, v := float32(k%row)/float32(segs), float32(k/row)/float32(rings)
		m.Vertices = append(m.Vertices, p[0], p[1], p[2], n[0], n[1], n[2], u, v, t[0], t[1], t[2], 1)
	}
	return m
}
