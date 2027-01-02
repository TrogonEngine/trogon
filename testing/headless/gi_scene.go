package headless

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/content/assets/bake/gi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// giScene is a closed room lit by the sun through a slot in its ceiling,
// with a red wall on the left and a green one on the right: with baked
// indirect light (an irradiance volume), the patch of sun on the floor
// lights the room and the walls tint what faces them; without, only the
// sky's unoccluded light would. bake false draws the same room with no
// volume, for comparison.
func giScene(bake bool) Scene {
	return func(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
		sky := daySky()
		p := &gfx.FramePacket{Frame: 1, Revision: 1, Sun: Sun(mgl32.Vec3{0.35, -1, 0.25}, 3, true),
			// The plain occlusion kernel draws steps along the corners.
			Environment: gfx.Environment{Sky: sky, Intensity: 1, AO: gfx.AmbientOcclusion{Horizon: true}}}
		p.Sun.ShadowDistance = 20

		b := giBuilder{r: r, p: p}
		box, err := b.mesh(shapes.CubeMesh())
		if err != nil {
			return nil, err
		}
		sphere, err := b.mesh(uvSphere(24, 36))
		if err != nil {
			return nil, err
		}
		white, err := b.material("white", mgl32.Vec3{0.8, 0.8, 0.78}, mgl32.Vec3{})
		if err != nil {
			return nil, err
		}
		red, err := b.material("red", mgl32.Vec3{0.75, 0.08, 0.06}, mgl32.Vec3{})
		if err != nil {
			return nil, err
		}
		green, err := b.material("green", mgl32.Vec3{0.1, 0.6, 0.12}, mgl32.Vec3{})
		if err != nil {
			return nil, err
		}
		blue, err := b.material("blue", mgl32.Vec3{0.15, 0.25, 0.7}, mgl32.Vec3{})
		if err != nil {
			return nil, err
		}
		// The room: x -3..3, y 0..3, z -6..0, walls 0.2 thick; the ceiling
		// has a slot from x -0.6 to 0.4.
		b.box(box, white, mgl32.Vec3{-3.2, -0.2, -6.2}, mgl32.Vec3{3.2, 0, 0.2})  // floor
		b.box(box, white, mgl32.Vec3{-3.2, 3, -6.2}, mgl32.Vec3{-0.6, 3.2, 0.2})  // ceiling, left
		b.box(box, white, mgl32.Vec3{0.4, 3, -6.2}, mgl32.Vec3{3.2, 3.2, 0.2})    // ceiling, right
		b.box(box, white, mgl32.Vec3{-3.2, 0, -6.2}, mgl32.Vec3{3.2, 3, -6})      // back
		b.box(box, white, mgl32.Vec3{-3.2, 0, 0}, mgl32.Vec3{3.2, 3, 0.2})        // front
		b.box(box, red, mgl32.Vec3{-3.2, 0, -6}, mgl32.Vec3{-3, 3, 0})            // left
		b.box(box, green, mgl32.Vec3{3, 0, -6}, mgl32.Vec3{3.2, 3, 0})            // right
		b.box(box, white, mgl32.Vec3{-1.9, 0, -4.6}, mgl32.Vec3{-0.9, 1.6, -3.6}) // a tall block
		b.box(box, blue, mgl32.Vec3{1.2, 0, -3.4}, mgl32.Vec3{2.2, 0.7, -2.4})    // a low one
		b.at(sphere, white, mgl32.Translate3D(0.3, 0.45, -1.8).Mul4(mgl32.Scale3D(0.45, 0.45, 0.45)))
		p.Views = []gfx.View{Camera(w, h, mgl32.Vec3{0, 1.5, -0.25}, mgl32.Vec3{0, 1.1, -6}, 75)}
		if bake {
			// The volume stops a little inside the walls, so no probe sits on
			// a surface.
			vol, err := b.bake(mgl32.Vec3{-2.85, 0.15, -5.85}, mgl32.Vec3{2.85, 2.85, -0.15}, [3]int{12, 6, 12})
			if err != nil {
				return nil, err
			}
			p.Environment.Irradiance = vol
		}
		return p, nil
	}
}

// giBuilder uploads a scene's meshes and materials, keeping their data to
// bake its light.
type giBuilder struct {
	r      *render.Renderer
	p      *gfx.FramePacket
	meshes map[gfx.MeshID]*gfx.MeshData
	mats   map[gfx.MaterialID][2]mgl32.Vec3 // albedo, emissive
}

func (b *giBuilder) mesh(m *gfx.MeshData) (gfx.MeshID, error) {
	id, err := b.r.CreateMesh(m)
	if err != nil {
		return 0, err
	}
	if b.meshes == nil {
		b.meshes = map[gfx.MeshID]*gfx.MeshData{}
	}
	b.meshes[id] = m
	return id, nil
}

func (b *giBuilder) material(label string, albedo, emissive mgl32.Vec3) (gfx.MaterialID, error) {
	id, err := b.r.CreateMaterial(&gfx.MaterialDesc{Label: label, Params: gfx.MaterialParams{
		BaseColor: albedo.Vec4(1), Roughness: 0.85, Emissive: emissive}})
	if err != nil {
		return 0, err
	}
	if b.mats == nil {
		b.mats = map[gfx.MaterialID][2]mgl32.Vec3{}
	}
	b.mats[id] = [2]mgl32.Vec3{albedo, emissive}
	return id, nil
}

func (b *giBuilder) at(mesh gfx.MeshID, mat gfx.MaterialID, t mgl32.Mat4) {
	b.p.Instances = append(b.p.Instances, Instance(mesh, mat, t))
}

// box places the unit cube (-1..1) to fill lo..hi.
func (b *giBuilder) box(mesh gfx.MeshID, mat gfx.MaterialID, lo, hi mgl32.Vec3) {
	c, half := lo.Add(hi).Mul(0.5), hi.Sub(lo).Mul(0.5)
	b.at(mesh, mat, mgl32.Translate3D(c[0], c[1], c[2]).Mul4(mgl32.Scale3D(half[0], half[1], half[2])))
}

// bake path-traces the packet's instances and lights into an irradiance
// volume over lo..hi.
func (b *giBuilder) bake(lo, hi mgl32.Vec3, res [3]int) (*gfx.IrradianceVolume, error) {
	p := b.p
	s := &gi.Scene{
		Sky:          gi.Sky{Zenith: p.Environment.Sky.Zenith, Horizon: p.Environment.Sky.Horizon, Ground: p.Environment.Sky.Ground},
		SkyIntensity: p.Environment.Intensity,
		Sun:          gi.Sun{Direction: p.Sun.Direction, Color: p.Sun.Color, Angle: p.Sun.Angle},
	}
	for _, l := range p.Lights {
		if l.Type == gfx.LightPoint {
			s.Lights = append(s.Lights, gi.PointLight{Position: l.Position, Color: l.Color.Mul(l.Intensity), Range: l.Range})
		}
	}
	for _, in := range p.Instances {
		m, ok := b.meshes[in.Mesh]
		if !ok {
			return nil, fmt.Errorf("bake: instance of an unknown mesh %x", uint64(in.Mesh))
		}
		mat := b.mats[in.Material]
		albedo := mgl32.Vec3{mat[0][0] * in.Color[0], mat[0][1] * in.Color[1], mat[0][2] * in.Color[2]}
		first := uint32(len(s.Positions))
		stride := m.Format.Floats()
		for v := 0; v+stride <= len(m.Vertices); v += stride {
			w := in.Transform.Mul4x1(mgl32.Vec4{m.Vertices[v], m.Vertices[v+1], m.Vertices[v+2], 1})
			s.Positions = append(s.Positions, [3]float32{w[0], w[1], w[2]})
		}
		for t := 0; t+2 < len(m.Indices); t += 3 {
			s.Triangles = append(s.Triangles, [3]uint32{first + m.Indices[t], first + m.Indices[t+1], first + m.Indices[t+2]})
			s.Albedo = append(s.Albedo, albedo)
			s.Emissive = append(s.Emissive, mat[1])
		}
	}
	// The sun's patch is small and bright. With few rays per probe, their
	// noise shows as blotches on the walls.
	v, err := gi.Bake(s, lo, hi, res, gi.Options{Samples: 4096})
	if err != nil {
		return nil, err
	}
	return &gfx.IrradianceVolume{Min: v.Min, Max: v.Max, Res: v.Res, SH: v.SH, Version: 1}, nil
}
