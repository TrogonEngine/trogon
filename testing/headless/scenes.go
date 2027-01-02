package headless

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/media/bc"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

// Scene uploads resources and returns one offscreen view of w by h.
// World scenes may also use app to run frames and extract a packet.
type Scene func(app *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error)

// sceneNames lists the scenes in the order -scene help shows them.
func sceneNames() []string {
	return []string{"cubes", "world", "pbr", "shadows", "room", "room-noprobe", "textures", "textures-rgba8", "error", "lighting", "lighting-rt", "lighting-paths", "gi", "gi-off", "clusters", "clusters-off", "walls", "walls-off", "walls-nolod", "walls-light"}
}

// sceneByName returns a scene. "cubes" is the M1 test scene and "world"
// the same scene as entities in a world store, drawn by the scene renderer
// from mesh assets; the others
// are the M2 golden scenes (PBR and image-based lighting, shadows, room
// probes and ambient occlusion, compressed textures, the error material).
func sceneByName(name string) (Scene, error) {
	switch name {
	case "", "cubes":
		return CubesScene, nil
	case "world":
		return worldScene, nil
	case "pbr":
		return pbrScene, nil
	case "shadows":
		return shadowScene, nil
	case "room":
		return func(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
			return roomScene(r, w, h, true)
		}, nil
	case "room-noprobe":
		return func(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
			return roomScene(r, w, h, false)
		}, nil
	case "textures":
		return func(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
			return textureScene(r, w, h, false)
		}, nil
	case "textures-rgba8":
		return func(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
			return textureScene(r, w, h, true)
		}, nil
	case "error":
		return errorScene, nil
	case "lighting":
		return lightingScene, nil
	case "clusters":
		return clusterScene(true, false, 200, true), nil
	case "clusters-off":
		return clusterScene(false, false, 200, true), nil
	case "walls":
		return clusterScene(true, true, 200, true), nil
	case "walls-off":
		return clusterScene(false, true, 200, true), nil
	case "walls-nolod": // occlusion's case: full-detail rocks behind the wall
		return clusterScene(true, true, 100, false), nil
	case "walls-light": // for the software backend
		return clusterScene(true, true, 40, true), nil
	case "gi":
		return giScene(true), nil
	case "gi-off":
		return giScene(false), nil
	case "lighting-rt":
		return func(app *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
			p, err := lightingScene(app, r, w, h)
			if p != nil {
				p.Environment.RayTracing = true
			}
			return p, err
		}, nil
	case "lighting-paths": // every light traced per pixel
		return func(app *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
			p, err := lightingScene(app, r, w, h)
			if p != nil {
				p.Environment.RayTracing = true
				p.Environment.LightTracing.Mode = gfx.TracedFull
			}
			return p, err
		}, nil
	}
	return nil, fmt.Errorf("unknown scene %q (have %s)", name, strings.Join(sceneNames(), ", "))
}

// lightingScene shows the M3 lighting at dusk: a tall post whose sun
// shadow softens with the distance from it, a lantern (a shadowed point
// light) casting six-faced shadows of a ring of posts, a glowing emissive
// orb that blooms, a ball resting on the ground with a contact shadow, and
// a string of 32 small lights (clustered lighting).
func lightingScene(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
	m, err := uploadMeshes(r)
	if err != nil {
		return nil, err
	}
	p := &gfx.FramePacket{Frame: 1, Revision: 1, Sun: Sun(mgl32.Vec3{0.7, -0.4, 0.55}, 0.45, true),
		Environment: gfx.Environment{Sky: weather.Sky{Zenith: mgl32.Vec3{0.06, 0.08, 0.2}, Horizon: mgl32.Vec3{0.45, 0.3, 0.25},
			Ground: mgl32.Vec3{0.05, 0.05, 0.05}}, Intensity: 0.35}}
	p.Sun.Angle = 0.03 // a hazy sun, so the softening shows
	p.Sun.ShadowDistance = 25
	mat := func(label string, c mgl32.Vec4, rough float32, emissive mgl32.Vec3) (gfx.MaterialID, error) {
		// Glowing things hold lights: they cast no shadows.
		return r.CreateMaterial(&gfx.MaterialDesc{Label: label, Params: gfx.MaterialParams{
			BaseColor: c, Roughness: rough, Emissive: emissive}, NoCastShadows: emissive != mgl32.Vec3{}})
	}
	ground, err := mat("ground", mgl32.Vec4{0.55, 0.55, 0.55, 1}, 0.9, mgl32.Vec3{})
	if err != nil {
		return nil, err
	}
	stone, err := mat("stone", mgl32.Vec4{0.75, 0.7, 0.6, 1}, 0.7, mgl32.Vec3{})
	if err != nil {
		return nil, err
	}
	orb, err := mat("orb", mgl32.Vec4{0.1, 0.1, 0.1, 1}, 0.4, mgl32.Vec3{0.3, 2.5, 6})
	if err != nil {
		return nil, err
	}
	glow, err := mat("lantern", mgl32.Vec4{0.1, 0.1, 0.1, 1}, 0.4, mgl32.Vec3{12, 7, 3})
	if err != nil {
		return nil, err
	}
	at := func(mesh gfx.MeshID, mt gfx.MaterialID, pos, half mgl32.Vec3) {
		p.Instances = append(p.Instances, Instance(mesh, mt,
			mgl32.Translate3D(pos[0], pos[1], pos[2]).Mul4(mgl32.Scale3D(half[0], half[1], half[2]))))
	}
	at(m.quad, ground, mgl32.Vec3{0, 0, -6}, mgl32.Vec3{20, 1, 20})
	// The tall post, its shadow falling towards the camera's right.
	at(m.box, stone, mgl32.Vec3{-4.5, 2.5, -6}, mgl32.Vec3{0.15, 2.5, 0.15})
	// The lantern and its ring of posts.
	lantern := mgl32.Vec3{2, 1.2, -4}
	at(m.sphere, glow, lantern, mgl32.Vec3{0.12, 0.12, 0.12})
	for i := range 6 {
		a := float64(i) * math.Pi / 3
		x, z := float32(math.Cos(a))*1.1, float32(math.Sin(a))*1.1
		at(m.box, stone, mgl32.Vec3{lantern[0] + x, 0.6, lantern[2] + z}, mgl32.Vec3{0.1, 0.6, 0.1})
	}
	// A mirror ball, for reflections.
	chrome, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "chrome", Params: gfx.MaterialParams{
		BaseColor: mgl32.Vec4{0.95, 0.95, 0.95, 1}, Metallic: 1, Roughness: 0.05}})
	if err != nil {
		return nil, err
	}
	at(m.sphere, chrome, mgl32.Vec3{-2.6, 0.55, -1.5}, mgl32.Vec3{0.55, 0.55, 0.55})
	// The orb, and a ball on the ground.
	at(m.sphere, orb, mgl32.Vec3{-1.2, 0.9, -2.5}, mgl32.Vec3{0.3, 0.3, 0.3})
	at(m.sphere, stone, mgl32.Vec3{-0.2, 0.35, -0.5}, mgl32.Vec3{0.35, 0.35, 0.35})
	p.Lights = []gfx.Light{
		{Type: gfx.LightPoint, Position: lantern, Color: mgl32.Vec3{1, 0.6, 0.25}, Intensity: 14, Range: 9, Shadows: true, Radius: 0.1},
		{Type: gfx.LightPoint, Position: mgl32.Vec3{-1.2, 0.9, -2.5}, Color: mgl32.Vec3{0.1, 0.45, 1}, Intensity: 1.5, Range: 3},
	}
	// A string of small coloured lights along the back, for the clusters.
	bulb, err := mat("bulb", mgl32.Vec4{0.1, 0.1, 0.1, 1}, 0.4, mgl32.Vec3{4, 4, 4})
	if err != nil {
		return nil, err
	}
	for i := range 32 {
		x := float32(i)*0.5 - 7.75
		pos := mgl32.Vec3{x, 0.25 + 0.15*float32(math.Sin(float64(i))), -9 + 0.04*x*x}
		hue := float64(i) / 32 * 2 * math.Pi
		c := mgl32.Vec3{0.5 + 0.5*float32(math.Cos(hue)), 0.5 + 0.5*float32(math.Cos(hue-2.1)), 0.5 + 0.5*float32(math.Cos(hue+2.1))}
		p.Lights = append(p.Lights, gfx.Light{Type: gfx.LightPoint, Position: pos, Color: c, Intensity: 1.2, Range: 1.5})
		p.Instances = append(p.Instances, gfx.Instance{Mesh: m.sphere, Material: bulb,
			Transform: mgl32.Translate3D(pos[0], pos[1], pos[2]).Mul4(mgl32.Scale3D(0.05, 0.05, 0.05)), Color: c.Vec4(1)})
	}
	p.Views = []gfx.View{Camera(w, h, mgl32.Vec3{0, 3.2, 4.5}, mgl32.Vec3{0, 0.6, -4}, 55)}
	return p, nil
}

// CubesScene is the test scene of testscene.
func CubesScene(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
	m, err := testscene.Upload(r)
	if err != nil {
		return nil, err
	}
	p := &gfx.FramePacket{Frame: 1, Sun: testscene.Sun()}
	p.Instances = testscene.AppendInstances(p.Instances, m)
	p.Views = []gfx.View{testscene.View(w, h)}
	return p, nil
}

// Camera creates a perspective view with a vertical field of view in degrees.
func Camera(w, h uint32, eye, at mgl32.Vec3, fovDeg float32) gfx.View {
	return gfx.View{
		Width: w, Height: h,
		View:  mgl32.LookAtV(eye, at, mgl32.Vec3{0, 1, 0}),
		Proj:  gfx.PerspectiveReverseZ(mgl32.DegToRad(fovDeg), float32(w)/float32(h), 0.05),
		Clear: gfx.Color{R: 0.02, G: 0.02, B: 0.03, A: 1},
	}
}

func daySky() weather.Sky {
	return weather.Sky{Zenith: mgl32.Vec3{0.25, 0.45, 1.0}, Horizon: mgl32.Vec3{0.9, 0.95, 1.0}, Ground: mgl32.Vec3{0.25, 0.22, 0.2}}
}

// Sun creates a warm directional light.
func Sun(dir mgl32.Vec3, intensity float32, shadows bool) gfx.DirectionalLight {
	return gfx.DirectionalLight{Direction: dir, Color: mgl32.Vec3{1, 0.95, 0.88}.Mul(intensity), Shadows: shadows, ShadowDistance: 30}
}

// Instance creates an instance with a white tint.
func Instance(m gfx.MeshID, mat gfx.MaterialID, t mgl32.Mat4) gfx.Instance {
	return gfx.Instance{Mesh: m, Material: mat, Transform: t, Color: mgl32.Vec4{1, 1, 1, 1}}
}

// meshes are the M2 scenes' meshes, with texture coordinates and tangents.
type meshes struct{ sphere, quad, box gfx.MeshID }

func uploadMeshes(r *render.Renderer) (meshes, error) {
	var m meshes
	var err error
	if m.sphere, err = r.CreateMesh(uvSphere(32, 48)); err != nil {
		return m, err
	}
	if m.quad, err = r.CreateMesh(Quad()); err != nil {
		return m, err
	}
	m.box, err = r.CreateMesh(shapes.CubeMesh()) // widened by the renderer
	return m, err
}

// pbrScene is a grid of spheres, dielectric in front and metal behind,
// from smooth on the left to rough on the right, on a floor under a sky
// and a sun with cascaded shadows: PBR, image-based lighting, the sky,
// shadows and tone mapping in one image.
func pbrScene(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
	m, err := uploadMeshes(r)
	if err != nil {
		return nil, err
	}
	p := &gfx.FramePacket{Frame: 1, Revision: 1, Sun: Sun(mgl32.Vec3{-0.5, -1, -0.6}, 1.6, true),
		Environment: gfx.Environment{Sky: daySky(), Exposure: 0.8}}
	floor, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "floor", Params: gfx.MaterialParams{
		BaseColor: mgl32.Vec4{0.5, 0.5, 0.5, 1}, Roughness: 0.8}})
	if err != nil {
		return nil, err
	}
	p.Instances = append(p.Instances, Instance(m.quad, floor, mgl32.Scale3D(12, 1, 8)))
	for row, metal := range []float32{0, 1} {
		for col := range 5 {
			rough := 0.05 + 0.95*float32(col)/4
			base := mgl32.Vec4{0.8, 0.1, 0.08, 1}
			if metal == 1 {
				base = mgl32.Vec4{1.0, 0.78, 0.34, 1}
			}
			mat, err := r.CreateMaterial(&gfx.MaterialDesc{Label: fmt.Sprintf("sphere%d%d", row, col),
				Params: gfx.MaterialParams{BaseColor: base, Metallic: metal, Roughness: rough}})
			if err != nil {
				return nil, err
			}
			x := (float32(col) - 2) * 2.2
			z := float32(row) * -2.4
			p.Instances = append(p.Instances, Instance(m.sphere, mat,
				mgl32.Translate3D(x, 1, z).Mul4(mgl32.Scale3D(0.95, 0.95, 0.95))))
		}
	}
	p.Views = []gfx.View{Camera(w, h, mgl32.Vec3{0, 4.2, 8.5}, mgl32.Vec3{0, 0.6, -1.2}, 50)}
	return p, nil
}

// shadowScene is a field of pillars under a low evening sun with cascaded
// shadows reaching into the distance, and two shadowed spot lights and a
// point light on the near pillars.
func shadowScene(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
	m, err := uploadMeshes(r)
	if err != nil {
		return nil, err
	}
	p := &gfx.FramePacket{Frame: 1, Revision: 1, Sun: Sun(mgl32.Vec3{-0.8, -0.45, -0.4}, 0.9, true),
		Environment: gfx.Environment{Sky: weather.Sky{Zenith: mgl32.Vec3{0.05, 0.07, 0.15}, Horizon: mgl32.Vec3{0.3, 0.2, 0.15},
			Ground: mgl32.Vec3{0.05, 0.05, 0.05}}}}
	p.Sun.ShadowDistance = 40
	ground, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "ground", Params: gfx.MaterialParams{
		BaseColor: mgl32.Vec4{0.6, 0.6, 0.6, 1}, Roughness: 0.9}})
	if err != nil {
		return nil, err
	}
	stone, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "stone", Params: gfx.MaterialParams{
		BaseColor: mgl32.Vec4{0.7, 0.65, 0.55, 1}, Roughness: 0.7}})
	if err != nil {
		return nil, err
	}
	p.Instances = append(p.Instances, Instance(m.quad, ground, mgl32.Translate3D(0, 0, -20).Mul4(mgl32.Scale3D(30, 1, 30))))
	for i := range 6 {
		for j := range 3 {
			x := float32(j-1) * 3
			z := -float32(i) * 5
			p.Instances = append(p.Instances, Instance(m.box, stone,
				mgl32.Translate3D(x, 1.2, z).Mul4(mgl32.Scale3D(0.3, 1.2, 0.3))))
		}
	}
	p.Instances = append(p.Instances, Instance(m.sphere, stone, mgl32.Translate3D(1.5, 0.6, 1.5).Mul4(mgl32.Scale3D(0.6, 0.6, 0.6))))
	p.Lights = []gfx.Light{
		{Type: gfx.LightSpot, Position: mgl32.Vec3{-2.5, 4, 3}, Direction: mgl32.Vec3{0.4, -1, -0.5}, Color: mgl32.Vec3{1, 0.6, 0.3},
			Intensity: 25, Range: 14, Inner: 0.35, Outer: 0.55, Shadows: true},
		{Type: gfx.LightSpot, Position: mgl32.Vec3{3.5, 3.5, 2}, Direction: mgl32.Vec3{-0.6, -1, -0.2}, Color: mgl32.Vec3{0.3, 0.6, 1},
			Intensity: 20, Range: 12, Inner: 0.3, Outer: 0.5, Shadows: true},
		{Type: gfx.LightPoint, Position: mgl32.Vec3{0, 0.8, -6}, Color: mgl32.Vec3{0.4, 1, 0.4}, Intensity: 3, Range: 5},
	}
	p.Views = []gfx.View{Camera(w, h, mgl32.Vec3{0, 5, 9}, mgl32.Vec3{0, 0.5, -6}, 55)}
	return p, nil
}

// roomScene is a closed room lit by the sun through a slot in its roof,
// with a mirror-like metal sphere and a rough block: with its room probe,
// the sphere reflects the room; without it, the sky (the light leak room
// probes fix, §6 indoor lighting). Ambient occlusion darkens the corners.
func roomScene(r *render.Renderer, w, h uint32, withProbe bool) (*gfx.FramePacket, error) {
	m, err := uploadMeshes(r)
	if err != nil {
		return nil, err
	}
	p := &gfx.FramePacket{Frame: 1, Revision: 1, Sun: Sun(mgl32.Vec3{-0.35, -1, -0.25}, 2, true),
		Environment: gfx.Environment{Sky: daySky(), Exposure: 0.9}}
	wall, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "wall", Params: gfx.MaterialParams{
		BaseColor: mgl32.Vec4{0.75, 0.7, 0.62, 1}, Roughness: 0.85}})
	if err != nil {
		return nil, err
	}
	red, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "red-wall", Params: gfx.MaterialParams{
		BaseColor: mgl32.Vec4{0.7, 0.12, 0.1, 1}, Roughness: 0.85}})
	if err != nil {
		return nil, err
	}
	chrome, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "chrome", Params: gfx.MaterialParams{
		BaseColor: mgl32.Vec4{0.95, 0.95, 0.95, 1}, Metallic: 1, Roughness: 0.08}})
	if err != nil {
		return nil, err
	}
	// The room: x and z from -3 to 3, y from 0 to 3; walls 0.2 thick.
	box := func(mat gfx.MaterialID, center, half mgl32.Vec3) {
		p.Instances = append(p.Instances, Instance(m.box, mat,
			mgl32.Translate3D(center[0], center[1], center[2]).Mul4(mgl32.Scale3D(half[0], half[1], half[2]))))
	}
	box(wall, mgl32.Vec3{0, -0.1, 0}, mgl32.Vec3{3.2, 0.1, 3.2})   // floor
	box(wall, mgl32.Vec3{0, 1.5, -3.1}, mgl32.Vec3{3.2, 1.5, 0.1}) // back
	box(wall, mgl32.Vec3{0, 1.5, 3.1}, mgl32.Vec3{3.2, 1.5, 0.1})  // front
	box(red, mgl32.Vec3{-3.1, 1.5, 0}, mgl32.Vec3{0.1, 1.5, 3.2})  // left
	box(wall, mgl32.Vec3{3.1, 1.5, 0}, mgl32.Vec3{0.1, 1.5, 3.2})  // right
	// The roof, with a slot from x = 0 to 1.2 for the sun.
	box(wall, mgl32.Vec3{-1.6, 3.1, 0}, mgl32.Vec3{1.6, 0.1, 3.2})
	box(wall, mgl32.Vec3{2.1, 3.1, 0}, mgl32.Vec3{0.9, 0.1, 3.2})
	box(wall, mgl32.Vec3{1.0, 0.5, -1.0}, mgl32.Vec3{0.5, 0.5, 0.5})
	p.Instances = append(p.Instances, Instance(m.sphere, chrome, mgl32.Translate3D(-1, 0.8, -0.5).Mul4(mgl32.Scale3D(0.8, 0.8, 0.8))))
	if withProbe {
		pr, err := r.CreateProbe("room")
		if err != nil {
			return nil, err
		}
		// The box is the room's inside; it reaches into the walls so the
		// walls' own instances (placed by their centres) use the probe.
		p.Probes = []gfx.ProbePlacement{{Probe: pr, Position: mgl32.Vec3{0, 1.5, 0},
			BoxMin: mgl32.Vec3{-3.15, -0.15, -3.15}, BoxMax: mgl32.Vec3{3.15, 3.15, 3.15}}}
	}
	p.Views = []gfx.View{Camera(w, h, mgl32.Vec3{1.8, 2.0, 2.7}, mgl32.Vec3{-0.8, 0.8, -1.2}, 70)}
	return p, nil
}

// textureScene shows the same base colour image as RGBA8, BC1 and BC7,
// and a BC5 normal map with a BC4 occlusion map under a grazing light.
// With rgba8 every BC texture is decoded by package bc and uploaded as
// RGBA8: the GPU's decoder and ours must agree.
func textureScene(r *render.Renderer, w, h uint32, rgba8 bool) (*gfx.FramePacket, error) {
	m, err := uploadMeshes(r)
	if err != nil {
		return nil, err
	}
	const size = 64
	upload := func(label string, f gfx.TextureFormat, img func(w, h uint32) []byte) (gfx.TextureID, error) {
		td := &gfx.TextureData{Label: label, Width: size, Height: size, Format: f}
		for lvl := range gfx.MipCount(size, size) {
			lw, lh := gfx.MipSize(size, size, lvl)
			px := img(lw, lh)
			if f.IsCompressed() {
				if lw%4 != 0 || lh%4 != 0 {
					break // whole blocks only in this test texture
				}
				if px, err = bc.Encode(f, lw, lh, px); err != nil {
					return 0, err
				}
				if rgba8 {
					if px, err = bc.Decode(f, lw, lh, px); err != nil {
						return 0, err
					}
				}
			}
			td.Mips = append(td.Mips, px)
		}
		if rgba8 && f.IsCompressed() {
			td.Format = bc.DecodedFormat(f)
		}
		return r.UploadTexture(td)
	}
	type tex struct {
		label string
		f     gfx.TextureFormat
	}
	var ids []gfx.TextureID
	for _, t := range []tex{{"albedo.rgba8", gfx.FormatRGBA8UnormSRGB}, {"albedo.bc1", gfx.FormatBC1RGBAUnormSRGB},
		{"albedo.bc7", gfx.FormatBC7RGBAUnormSRGB}} {
		id, err := upload(t.label, t.f, tiles)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	normal, err := upload("normal.bc5", gfx.FormatBC5RGUnorm, bumps)
	if err != nil {
		return nil, err
	}
	occl, err := upload("occlusion.bc4", gfx.FormatBC4RUnorm, rings)
	if err != nil {
		return nil, err
	}
	p := &gfx.FramePacket{Frame: 1, Revision: 1, Sun: Sun(mgl32.Vec3{-1, -0.35, -0.3}, 2, false),
		Environment: gfx.Environment{Sky: daySky(), Intensity: 0.8}}
	for i, id := range ids {
		mat, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "albedo", Params: gfx.MaterialParams{
			BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 0.7}, Textures: gfx.MaterialTextures{BaseColor: id}})
		if err != nil {
			return nil, err
		}
		p.Instances = append(p.Instances, Instance(m.quad, mat, quadAt(float32(i)-1.5)))
	}
	bumpy, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "bumpy", Params: gfx.MaterialParams{
		BaseColor: mgl32.Vec4{0.8, 0.8, 0.8, 1}, Roughness: 0.5},
		// An explicit BC5 decode loses the format hint used to reconstruct Z.
		NormalXY: rgba8,
		Textures: gfx.MaterialTextures{Normal: normal, Occlusion: occl}})
	if err != nil {
		return nil, err
	}
	p.Instances = append(p.Instances, Instance(m.quad, bumpy, quadAt(1.5)))
	p.Views = []gfx.View{Camera(w, h, mgl32.Vec3{0, 0, 3.4}, mgl32.Vec3{0, 0, 0}, 40)}
	return p, nil
}

// quadAt stands a unit quad up facing +Z, centred at x = 1.1*i.
func quadAt(i float32) mgl32.Mat4 {
	return mgl32.Translate3D(i*1.1, 0, 0).Mul4(mgl32.HomogRotate3DX(mgl32.DegToRad(90))).Mul4(mgl32.Scale3D(0.5, 1, 0.5))
}

// tiles is a coloured checker with a diagonal gradient.
func tiles(w, h uint32) []byte {
	b := make([]byte, w*h*4)
	cell := max(w/8, 1)
	for y := range h {
		for x := range w {
			o := (y*w + x) * 4
			g := byte(64 + 128*(x+y)/(w+h))
			if (x/cell+y/cell)%2 == 0 {
				copy(b[o:], []byte{230, g, 40, 255})
			} else {
				copy(b[o:], []byte{30, g, 200, 255})
			}
		}
	}
	return b
}

// bumps is a tangent-space normal map of round bumps (X in R, Y in G).
func bumps(w, h uint32) []byte {
	b := make([]byte, w*h*4)
	for y := range h {
		for x := range w {
			u := float64(x)/float64(w)*4 - 0.5
			v := float64(y)/float64(h)*4 - 0.5
			du := math.Sin(2*math.Pi*u) * 0.6
			dv := math.Sin(2*math.Pi*v) * 0.6
			n := mgl32.Vec3{float32(-du), float32(dv), 1}.Normalize()
			o := (y*w + x) * 4
			copy(b[o:], []byte{byte((n[0]*0.5 + 0.5) * 255), byte((n[1]*0.5 + 0.5) * 255), 255, 255})
		}
	}
	return b
}

// rings is an occlusion map of concentric rings (R).
func rings(w, h uint32) []byte {
	b := make([]byte, w*h*4)
	for y := range h {
		for x := range w {
			dx, dy := float64(x)/float64(w)-0.5, float64(y)/float64(h)-0.5
			v := 0.5 + 0.5*math.Cos(math.Hypot(dx, dy)*40)
			o := (y*w + x) * 4
			b[o], b[o+3] = byte(80+175*v), 255
		}
	}
	return b
}

// BrokenShader is a material shader with a type error: it never compiles,
// so its material draws with the error material (§3 error policy). The
// colour goes through a varying: the library's software backend
// (gogpu/wgpu v0.34.9) draws a fragment shader that reads no varying as
// light grey, whatever it returns, where Vulkan draws the colour.
const BrokenShader = `#include "frame.wgsl"
#include "lit_pass.wgsl"
#include "material.wgsl"
#include "mesh.wgsl"
struct Flat { @builtin(position) @invariant pos: vec4<f32>, @location(0) color: vec4<f32> }
@vertex fn vs_main(in: VSIn) -> Flat { return Flat(clip_position(in), material.base_color); }
@fragment fn fs_main(in: Flat) -> @location(0) vec4<f32> { return in.color.xyz; }
`

// FlatShader is the fixed version: the material's base colour, unlit.
func FlatShader() string { return strings.Replace(BrokenShader, "in.color.xyz", "in.color", 1) }

// errorScene is three spheres; the middle one's material has a shader that
// does not compile and draws with the magenta error material.
func errorScene(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
	m, err := uploadMeshes(r)
	if err != nil {
		return nil, err
	}
	if err := r.RegisterShader(r.MaterialProgram("test.broken", BrokenShader)); err != nil {
		return nil, err
	}
	p := &gfx.FramePacket{Frame: 1, Revision: 1, Sun: Sun(mgl32.Vec3{-0.5, -1, -0.6}, 2, false),
		Environment: gfx.Environment{Sky: daySky()}}
	for i, shader := range []string{"", "test.broken", ""} {
		mat, err := r.CreateMaterial(&gfx.MaterialDesc{Label: fmt.Sprint("sphere", i), Shader: shader,
			Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0.2, 0.6, 0.3, 1}, Roughness: 0.4}})
		if err != nil {
			return nil, err
		}
		p.Instances = append(p.Instances, Instance(m.sphere, mat, mgl32.Translate3D(float32(i-1)*2.2, 0, 0)))
	}
	p.Views = []gfx.View{Camera(w, h, mgl32.Vec3{0, 1, 6}, mgl32.Vec3{0, 0, 0}, 45)}
	return p, nil
}

// uvSphere is a unit sphere with texture coordinates and tangents.
func uvSphere(rings, segs int) *gfx.MeshData {
	m := &gfx.MeshData{Label: "uv-sphere", Format: gfx.MeshPosNormalUVTangent}
	for i := 0; i <= rings; i++ {
		v := float64(i) / float64(rings)
		th := v * math.Pi
		for j := 0; j <= segs; j++ {
			u := float64(j) / float64(segs)
			ph := u * 2 * math.Pi
			x, y, z := float32(math.Sin(th)*math.Cos(ph)), float32(math.Cos(th)), float32(math.Sin(th)*math.Sin(ph))
			tx, tz := float32(-math.Sin(ph)), float32(math.Cos(ph))
			m.Vertices = append(m.Vertices, x, y, z, x, y, z, float32(u), float32(v), tx, 0, tz, 1)
		}
	}
	for i := range rings {
		for j := range segs {
			a := uint32(i*(segs+1) + j)
			b := a + uint32(segs+1)
			m.Indices = append(m.Indices, a, a+1, b, a+1, b+1, b)
		}
	}
	return m
}

// Quad is a unit quad in the XZ plane facing +Y, from -1 to 1, with U
// along +X and V along +Z.
func Quad() *gfx.MeshData {
	v := func(x, z, u, w float32) []float32 { return []float32{x, 0, z, 0, 1, 0, u, w, 1, 0, 0, -1} }
	return &gfx.MeshData{Label: "quad", Format: gfx.MeshPosNormalUVTangent,
		Vertices: slices.Concat(v(-1, -1, 0, 0), v(1, -1, 1, 0), v(1, 1, 1, 1), v(-1, 1, 0, 1)),
		Indices:  []uint32{0, 2, 1, 0, 3, 2}}
}
