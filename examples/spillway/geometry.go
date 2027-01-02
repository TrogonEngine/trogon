package main

import (
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

type scene struct {
	sim             *simulation
	r               *render.Renderer
	surface         *render.Ocean
	static, gate    []gfx.Instance
	lights          []gfx.Light
	shards          []gfx.MeshID
	wood, cut, glow gfx.MaterialID
	block, sphere   gfx.MeshID
	year            float64
	yaw             float32
	rays            bool
}

func pose(p, scale vec) mgl32.Mat4 {
	return mgl32.Translate3D(p[0], p[1], p[2]).Mul4(mgl32.Scale3D(scale[0], scale[1], scale[2]))
}

func part(mesh gfx.MeshID, mat gfx.MaterialID, t mgl32.Mat4, c vec) gfx.Instance {
	return gfx.Instance{Mesh: mesh, Material: mat, Transform: t, Color: c.Vec4(1)}
}

// One mesh for the stone channel. Displacement is baked before upload,
// so the moving water meets the same geometry in depth and colour.
func paving() (*gfx.MeshData, surfaces.Set, error) {
	const n = 128
	a, err := surfaces.Generate(surfaces.Slate, n)
	if err != nil {
		return nil, a, err
	}
	b, err := surfaces.Generate(surfaces.Cobble, n)
	if err != nil {
		return nil, a, err
	}
	mask := make([]byte, n*n)
	for i := range mask {
		u, v := float64(i%n)/n, float64(i/n)/n
		mask[i] = byte(128 + 68*math.Sin(2*math.Pi*u) + 50*math.Cos(4*math.Pi*v))
	}
	finish, err := a.Blend(surfaces.Layer{Finish: b, Mask: mask, HeightBias: .6, Transition: .7})
	if err != nil {
		return nil, a, err
	}
	m := gfx.MeshData{Label: "riverbed", Format: gfx.MeshPosNormalUVTangent}
	for j := range side {
		for i := range side {
			x, z := float32(i-40)*spacing, float32(j-40)*spacing
			m.Vertices = append(m.Vertices, x, 0, z, 0, 1, 0, x*.5, z*.5, 1, 0, 0, 1)
			if i > 0 && j > 0 {
				k := uint32(j*side + i)
				m.Indices = append(m.Indices, k-side-1, k-1, k, k-side-1, k, k-side)
			}
		}
	}
	bed, err := finish.Displace(m, .04, .5)
	return &bed, finish, err
}

// A small fan of tapered leaves. Vertex heights are relative to the root.
func reedMesh() *gfx.MeshData {
	m := &gfx.MeshData{Label: "reeds", Format: gfx.MeshPosNormal}
	for i := range 11 {
		angle := float64(i) * 2.39996
		axis := vec{float32(math.Cos(angle)), 0, float32(math.Sin(angle))}
		cross := vec{axis[2], 0, -axis[0]}
		lean := .13 + .03*float32(i)
		for j := range 5 {
			t := float32(j) * .25
			center := axis.Mul(lean * t * t)
			center[1] = t*(1-.035*float32(i)) - .3*lean*t*t
			normal := axis.Mul(-1).Add(vec{0, 2 * lean * t, 0}).Normalize()
			k := uint32(len(m.Vertices) / 6)
			for _, sign := range []float32{-1, 1} {
				p := center.Add(cross.Mul(sign * .027 * (1 - .96*t*t)))
				m.Vertices = append(m.Vertices, p[0], p[1], p[2], normal[0], normal[1], normal[2])
			}
			if j > 0 {
				m.Indices = append(m.Indices, k-2, k, k-1, k-1, k, k+1)
			}
		}
	}
	return m
}

func pineMesh() *gfx.MeshData {
	m := &gfx.MeshData{Label: "fir", Format: gfx.MeshPosNormal}
	for level := range 5 {
		for i := range 12 {
			k := uint32(len(m.Vertices) / 6)
			for _, j := range []int{i + 1, i, -1} {
				a := float64(j)*math.Pi/6 + .45*float64(level)
				r := .26 - .032*float32(level)
				y := float32(level) * .15
				if j < 0 {
					r = 0
					y += .4
				}
				if j%2 == 1 {
					r *= .77
					y += .04
				}
				x, z := float32(math.Cos(a)), float32(math.Sin(a))
				m.Vertices = append(m.Vertices, r*x, y, r*z, x, .6, z)
			}
			m.Indices = append(m.Indices, k, k+1, k+2)
		}
	}
	return m
}

func (s *scene) build() error {
	bed, finish, err := paving()
	if err != nil {
		return err
	}
	tiles, err := finish.Upload(s.r)
	if err != nil {
		return err
	}
	timber, err := surfaces.Generate(surfaces.Timber, 128)
	if err != nil {
		return err
	}
	grain, err := timber.Upload(s.r)
	if err != nil {
		return err
	}
	s.surface, err = s.r.NewOcean(render.OceanConfig{Grid: side - 1, CellSize: spacing, Amplitude: .014, Workers: 2, ReflectionSize: 256})
	if err != nil {
		return err
	}
	block := &gfx.MeshData{Label: "bevel", Format: gfx.MeshPosNormalUVTangent}
	if err = (surfaces.RoundedBlock{Half: vec{1, 1, 1}, Radius: .082}).AppendTo(block); err != nil {
		return err
	}
	upload := func(data *gfx.MeshData) gfx.MeshID {
		if err != nil {
			return 0
		}
		var id gfx.MeshID
		id, err = s.r.CreateMesh(data)
		return id
	}
	s.block = upload(block)
	s.sphere = upload(shapes.SphereMesh(10, 16))
	rim := surfaces.Tube{Radius: .036, Sides: 8, Closed: true}
	for i := range 32 {
		a := float64(i) * math.Pi / 16
		rim.Path = append(rim.Path, vec{.34 * float32(math.Cos(a)), .34 * float32(math.Sin(a)), 0})
	}
	wheel := &gfx.MeshData{Label: "sluice wheel", Format: gfx.MeshPosNormalUVTangent}
	if e := rim.AppendTo(wheel); e != nil {
		return e
	}
	ring := upload(wheel)
	leaves, trees, rock, river := upload(reedMesh()), upload(pineMesh()), upload(shapes.SphereMesh(5, 7)), upload(bed)
	material := func(desc gfx.MaterialDesc) gfx.MaterialID {
		if err != nil {
			return 0
		}
		var id gfx.MaterialID
		id, err = s.r.CreateMaterial(&desc)
		return id
	}
	white := vec{1, 1, 1}
	params := func(c vec, rough, metal float32) gfx.MaterialParams {
		return gfx.MaterialParams{BaseColor: c.Vec4(1), Roughness: rough, Metallic: metal}
	}
	stone := material(gfx.MaterialDesc{Label: "wet slate", Textures: tiles, Params: params(vec{.52, .57, .54}, .95, 0), Surface: &gfx.SurfaceGraph{Parallax: .025}})
	s.wood = material(gfx.MaterialDesc{Label: "timber", Textures: grain, Params: params(vec{.38, .14, .047}, 1, 0)})
	s.cut = material(gfx.MaterialDesc{Label: "fresh wood", Params: params(vec{.67, .37, .13}, .81, 0)})
	brass := material(gfx.MaterialDesc{Label: "polished brass", Params: params(vec{.93, .54, .17}, .17, .94)})
	iron := material(gfx.MaterialDesc{Label: "dark iron", Params: params(vec{.092, .16, .165}, .31, .79)})
	leaf := material(gfx.MaterialDesc{Label: "reed", DoubleSided: true, Params: params(white, .9, 0)})
	glow := params(white, .59, 0)
	glow.Emissive = vec{4, 1.08, .14}
	s.glow = material(gfx.MaterialDesc{Label: "lantern", NoCastShadows: true, Params: glow})
	if err != nil {
		return err
	}
	rng := rand.New(rand.NewPCG(94, 158))
	add := func(mesh gfx.MeshID, mat gfx.MaterialID, p, half, c vec) {
		s.static = append(s.static, part(mesh, mat, pose(p, half), c))
	}
	box := func(mat gfx.MaterialID, p, half vec) { add(s.block, mat, p, half, white) }
	s.static = append(s.static, part(river, stone, mgl32.Ident4(), white))
	box(stone, vec{0, .76, -5.45}, vec{6, 1, .45})
	lantern := func(x, y, z float32) {
		box(iron, vec{x, y - .14, z}, vec{.14, .045, .14})
		box(iron, vec{x, y + .14, z}, vec{.15, .04, .15})
		box(brass, vec{x, y + .2, z}, vec{.061, .034, .061})
		box(s.glow, vec{x, y, z}, vec{.091, .12, .091})
		for _, dx := range []float32{-.092, .092} {
			box(iron, vec{x + dx, y, z + .09}, vec{.012, .12, .012})
		}
		s.lights = append(s.lights, gfx.Light{Position: vec{x, y, z + .12}, Color: vec{1, .38, .084}, Intensity: .78, Range: 3.5})
	}
	for _, sign := range []float32{-1, 1} {
		// Quay, pier, coping stones, iron tie bars and small guide lamps.
		box(stone, vec{sign * 4, .45, 2}, vec{1.5, .54, 3.3})
		box(stone, vec{sign * 4, .84, -3}, vec{1.5, 1.0, 2})
		for j := range 9 {
			x, z := sign*2.65, float32(j)*.67-.48
			box(stone, vec{x, .59, z}, vec{.22, .52, .326})
			box(iron, vec{x, 1.1, z}, vec{.2, .027, .31})
			if j%3 == 1 {
				lantern(x, 1.31, z)
			}
		}
		for j := range 8 {
			half := vec{.73, .197, .56}
			if j == 0 || j == 5 || j == 7 {
				half[0] += .09
				half[2] += .08
			}
			box(stone, vec{sign * 1.95, .2 + .4*float32(j), gateZ}, half)
		}
		box(iron, vec{sign * 1.91, 1.73, gateZ + .58}, vec{.19, 1.25, .047})
		box(brass, vec{sign * 1.91, 1.72, gateZ + .64}, vec{.035, 1.24, .022})
		box(stone, vec{sign * 1.95, 3.27, gateZ}, vec{.83, .09, .69})
		lantern(sign*1.95, 3.54, gateZ)
		lantern(sign*1.91, 1.85, gateZ+.83)
		for range 50 {
			x, z := sign*(1.59+rng.Float32()*.96), .05+4.36*rng.Float32()
			sc := .12 + rng.Float32()*.24
			t := pose(vec{x, .04, z}, vec{sc, sc * 1.23, sc * .84}).Mul4(mgl32.HomogRotate3DY(rng.Float32() * 6))
			s.static = append(s.static, part(rock, 0, t, vec{.17, .22, .21}.Mul(.45+rng.Float32())))
		}
	}
	for i := range s.sim.reeds {
		inst := &s.sim.reeds[i].Rest
		inst.Mesh, inst.Material = leaves, leaf
	}
	// Radial voussoirs frame the opening.
	for i := range 15 {
		angle := (float64(i) + .5) * math.Pi / 15
		x, y := float32(math.Cos(angle)), float32(math.Sin(angle))
		h := float32(.26)
		if i == 7 {
			h = .36
		}
		t := mgl32.Translate3D(x*1.46, 2.02+y*1.46, gateZ).Mul4(mgl32.HomogRotate3DZ(float32(angle))).Mul4(mgl32.Scale3D(h, .181, .53))
		s.static = append(s.static, part(s.block, stone, t, white.Mul(.85+rng.Float32()*.3)))
	}
	// Torch bowl. The flame and its light go out together on flooding.
	box(stone, brazier.Sub(vec{0, .29, 0}), vec{.26, .25, .26})
	box(brass, brazier, vec{.35, .037, .35})
	box(iron, brazier.Add(vec{0, .048, 0}), vec{.31, .032, .31})
	for range 115 {
		x, z := rng.Float32()*30-15, -6-rng.Float32()*16
		h := 2.3 + rng.Float32()*4
		add(trees, 0, vec{x, 1, z}, vec{h, h, h}, vec{.036, .107, .089}.Mul(.4+rng.Float32()))
	}
	for range 36 {
		x, z := rng.Float32()*36-18, -6-rng.Float32()*20
		add(rock, 0, vec{x, -1, z}, vec{3, 3 + rng.Float32()*3, 3}, vec{.18, .23, .26})
	}
	for i := range 8 {
		p := gatePos.Add(vec{(float32(i) - 3.5) * .295, 0, 0})
		s.gate = append(s.gate, part(s.block, s.wood, pose(p, vec{.146, 1, .15}), white))
	}
	for _, y := range []float32{.45, 1.68} {
		s.gate = append(s.gate, part(s.block, iron, pose(vec{0, y, gateZ + .169}, vec{1.19, .093, .035}), white))
		for x := -3; x <= 3; x++ {
			s.gate = append(s.gate, part(s.sphere, brass, pose(vec{float32(x) * .32, y, gateZ + .204}, vec{.037, .037, .026}), white))
		}
	}
	hub := vec{0, 1.075, gateZ + .27}
	s.gate = append(s.gate, part(ring, brass, pose(hub, white), white),
		part(s.sphere, brass, pose(hub, vec{.118, .118, .145}), white))
	for i := range 4 {
		t := mgl32.Translate3D(hub[0], hub[1], hub[2]).Mul4(mgl32.HomogRotate3DZ(float32(i) * math.Pi / 4)).Mul4(mgl32.Scale3D(.32, .021, .026))
		s.gate = append(s.gate, part(s.block, brass, t, white))
	}
	for i := range s.gate {
		s.gate[i].ReflectInWater = true
	}
	for i := range s.static {
		inst := &s.static[i]
		inst.ReflectInWater = inst.Mesh == s.block && inst.Transform[13] > .4
	}
	return nil
}
