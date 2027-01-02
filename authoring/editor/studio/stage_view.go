package studio

import (
	"fmt"
	"image"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// stageCamera orbits a point. Angles are in degrees: yaw 0 looks at the face
// and 90 at the character's left side.
type stageCamera struct {
	target           vec
	yaw, pitch, dist float64
}

// The lens is long, as for a portrait, so that faces keep their shape.
const stageFOV = 26

var stageAngles = []struct {
	name string
	yaw  float64
}{{"Front", 0}, {"¾", 35}, {"Left", 90}, {"Right", -90}, {"Back", 180}}

func (c stageCamera) view() mgl32.Mat4 {
	sy, cy := math.Sincos(rad(c.yaw))
	sp, cp := math.Sincos(rad(c.pitch))
	d := vec{float32(sy * cp), float32(sp), float32(cy * cp)}.Mul(float32(c.dist))
	return mgl32.LookAtV(c.target.Add(d), c.target, vec{0, 1, 0})
}

func (st *stage) height(e *studio) float32 { return max(1e-3, e.char.mesh.extent[1]) }

// frame aims the camera at a part of the body, or at two characters.
func (st *stage) frame(e *studio, name string, now bool) {
	m := &e.char.mesh
	asm := e.char.ed.Assembly()
	if asm == nil || !m.prepare(e.root, asm) {
		return
	}
	center, extent := m.center, m.extent
	switch name {
	case "Face":
		if t, ok := m.targets[""]; ok && t.extent[1] > 0 {
			center, extent = t.center, t.extent.Mul(1.25)
		} else {
			center[1] += extent[1] * .42
			extent = extent.Mul(.2)
		}
	case "Legs":
		center[1] -= extent[1] * .26
		extent[1] *= .5
		extent[0] *= .5
	}
	// Arms in the bind pose reach further than when it moves.
	extent[0] = min(extent[0], extent[1]*.8)
	aspect := 1.6
	if v := e.viewRect(e.size); v.Dy() > 0 {
		aspect = float64(v.Dx()) / float64(v.Dy())
	}
	if st.pair != pairOff {
		extent[0] += 2 * st.spread(e)
		if name == "Body" { // the names go over the heads
			center[1] += extent[1] * .06
			extent[1] *= 1.16
		}
	}
	half := math.Tan(rad(stageFOV / 2))
	st.framing = name
	st.goal.target = center
	st.goal.dist = 1.18*max(float64(extent[1])/2/half, float64(extent[0])/2/half/aspect) + float64(m.extent[2])/2
	if now {
		st.camera = st.goal
	}
	st.changed()
}

// spread is how far each of two characters stands from the middle.
func (st *stage) spread(e *studio) float32 { return .27 * st.height(e) }

func (st *stage) turn(yaw float64) {
	st.spin = false
	// The short way round.
	st.goal.yaw = st.camera.yaw + math.Remainder(yaw-st.camera.yaw, 360)
	st.goal.pitch = 0
	st.changed()
}

func (st *stage) zoom(steps float64) {
	st.goal.dist *= math.Pow(1.12, steps)
	st.changed()
}

func (st *stage) moveCamera(ticks int) bool {
	was := st.camera
	if st.spin && st.drag == nil {
		st.goal.yaw += .4 * float64(ticks)
	}
	k := 1 - math.Pow(.82, float64(ticks))
	c, g := &st.camera, &st.goal
	ease := func(v *float64, to, near float64) {
		if *v += (to - *v) * k; math.Abs(to-*v) < near {
			*v = to
		}
	}
	ease(&c.yaw, g.yaw, .02)
	ease(&c.pitch, g.pitch, .02)
	ease(&c.dist, g.dist, 1e-4*g.dist)
	for i := range c.target {
		v := float64(c.target[i])
		ease(&v, float64(g.target[i]), 1e-5*g.dist)
		c.target[i] = float32(v)
	}
	return *c != was
}

// dragTo turns the camera with the pointer, or moves it with Shift.
func (st *stage) dragTo(e *studio, pt image.Point) {
	d := st.drag
	if !d.bar.Empty() {
		k := float64(pt.X-d.bar.Min.X) / float64(max(1, d.bar.Dx()))
		st.seek(durationPart(st.duration(), k))
		e.painted = image.Point{}
		return
	}
	dx, dy := float64(pt.X-d.last.X), float64(pt.Y-d.last.Y)
	d.last = pt
	if d.pan || e.access.shift {
		view := st.camera.view()
		k := float32(2 * st.camera.dist * math.Tan(rad(stageFOV/2)) / float64(max(1, e.viewRect(e.size).Dy())))
		right, up := view.Row(0).Vec3(), view.Row(1).Vec3()
		st.goal.target = st.goal.target.Add(right.Mul(-float32(dx) * k)).Add(up.Mul(float32(dy) * k))
		st.camera.target = st.goal.target
	} else {
		st.goal.yaw -= dx * .4
		st.goal.pitch = max(-5, min(80, st.goal.pitch+dy*.3))
		st.camera.yaw, st.camera.pitch = st.goal.yaw, st.goal.pitch
	}
	st.changed()
}

// scenery is what stands around the character.
type scenery struct {
	name       string
	sun        gfx.DirectionalLight
	env        gfx.Environment
	set        uint32 // the colour of the backdrop or the ground
	outdoor    bool
	key, rim   float32
	keyC, rimC vec
}

var sceneries = func() []scenery {
	out := []scenery{
		{name: "Studio", set: 0x969ba1, key: 7, rim: 11, keyC: vec{1, .95, .88}, rimC: vec{.82, .91, 1},
			sun: gfx.DirectionalLight{Direction: vec{-.45, -1, -.75}, Color: vec{1.15, 1.1, 1.03}, Angle: .09},
			env: gfx.Environment{Sky: weather.Sky{Zenith: vec{.40, .415, .44}, Horizon: vec{.27, .28, .30}, Ground: vec{.14, .137, .134}}, Exposure: .85}},
		{name: "Dark studio", set: 0x25282d, key: 10, rim: 34, keyC: vec{1, .92, .82}, rimC: vec{.5, .72, 1},
			sun: gfx.DirectionalLight{Direction: vec{-.6, -1, -.5}, Color: vec{.8, .76, .7}, Angle: .09},
			env: gfx.Environment{Sky: weather.Sky{Zenith: vec{.10, .11, .13}, Horizon: vec{.06, .065, .075}, Ground: vec{.03, .03, .03}}, Exposure: 1.1}},
	}
	for _, l := range stageLooks {
		out = append(out, scenery{name: l.Name, set: 0x77756c, outdoor: true, sun: l.Sun, env: l.Environment})
	}
	for i := range out {
		s := &out[i]
		s.sun.Direction, s.sun.Shadows = s.sun.Direction.Normalize(), true
		s.env.AO = gfx.AmbientOcclusion{Horizon: true, Strength: .8}
		s.env.Bloom = .02
		if i > 1 {
			// The looks light a landscape. A character's face is on the +Z side.
			s.sun.Direction[2] = -max(s.sun.Direction[2], -s.sun.Direction[2])
		}
	}
	return out
}()

// scene is the picture for a panel.
func (st *stage) scene(e *studio, front figureActor, panel image.Rectangle) *figureScene {
	st.sync(e)
	set := sceneries[st.scenery]
	m := front.mesh
	h := st.height(e)
	unit := h / 1.75
	floor := m.center[1] - m.extent[1]/2

	front.pose, front.bind = st.pose, st.bind != 0
	cast := e.char.ed.Cast()
	front.weights, front.colors = st.weights(cast, st.pose), st.colors(cast)
	s := &figureScene{actors: []figureActor{front}, sun: set.sun, env: set.env}
	if mate := st.partner(e); mate != nil {
		mesh := st.mesh(e, mate.Assembly)
		if mesh.prepare(e.root, mate.Assembly) {
			side := st.spread(e)
			s.actors[0].at[0] = -side
			s.actors = append(s.actors, figureActor{asm: mate.Assembly, mesh: mesh, pose: st.mate, bind: st.bind != 0, weights: st.weights(mate, st.mate), colors: st.colors(mate),
				at: vec{side, floor - (mesh.center[1] - mesh.extent[1]/2), m.center[2] - mesh.center[2]}})
		} else if err := mesh.problem(); err != nil {
			e.fail(err)
			st.pair = pairOff
		}
	}

	// A small room must hold the camera.
	limit := 60 * float64(unit)
	if st.backdrop && !set.outdoor {
		limit = 7.6 * float64(unit)
	}
	low := .12 * float64(unit)
	st.goal.dist, st.camera.dist = max(low, min(limit, st.goal.dist)), max(low, min(limit, st.camera.dist))
	near := float32(st.camera.dist) * .05
	s.view = gfx.View{View: st.camera.view(), Proj: gfx.PerspectiveReverseZ(float32(rad(stageFOV)), float32(panel.Dx())/float32(panel.Dy()), near), Clear: gfx.Color{R: .02, G: .022, B: .026, A: 1}}
	s.sun.ShadowDistance = float32(st.camera.dist) + 4*unit
	s.env.AO.Radius = .25 * unit
	place := mgl32.Translate3D(m.center[0], floor, m.center[2]).Mul4(mgl32.Scale3D(unit, unit, unit))
	if st.backdrop {
		name := "sweep"
		if set.outdoor {
			name = "ground"
		}
		s.props = []figureProp{{name: name, color: set.set, at: place}}
	} else {
		// Light without a sky, so that nothing but the character shows.
		sky := s.env.Sky
		s.env.Sky = weather.Sky{}
		mean := sky.Zenith.Add(sky.Horizon).Add(sky.Ground).Mul(1. / 3)
		bright := max(.01, (s.sun.Color[0]+s.sun.Color[1]+s.sun.Color[2])/3)
		s.sun.Ambient = (mean[0] + mean[1] + mean[2]) / 3 / bright
	}
	lamp := func(at vec, size, power float32, c vec) {
		if power == 0 {
			return
		}
		from := mgl32.TransformCoordinate(at, place)
		aim := mgl32.TransformCoordinate(vec{0, 1.15, 0}, place)
		s.lights = append(s.lights, gfx.Light{Type: gfx.LightRect, Position: from, Direction: aim.Sub(from).Normalize(), Color: c, Intensity: power * unit * unit, Range: 5.5 * unit, Width: size * unit, Height: size * unit})
	}
	lamp(vec{-1.9, 2.5, 2.6}, 1.3, set.key, set.keyC)
	lamp(vec{1.9, 2.3, -2.2}, 1, set.rim, set.rimC)
	lamp(vec{-2.1, 2.0, -1.9}, .8, set.rim*.5, set.rimC)
	level := st.reduced
	if st.quality > 0 {
		level = st.quality - 1
	}
	if level > 0 {
		s.env.NoAO, s.env.NoContactShadows, s.env.NoBloom = true, true, true
	}
	if level > 1 {
		s.sun.Shadows, s.lights = false, nil
	}

	st.request(e)
	if c := st.capture; c != nil {
		s.capture = c
		if st.shot {
			c.view = s.view
			c.view.Proj = gfx.PerspectiveReverseZ(float32(rad(stageFOV)), float32(c.size.X)/float32(c.size.Y), near)
		} else {
			st.sitting(e, s)
		}
	}
	return s
}

// mesh is the drawn form of a character.
func (st *stage) mesh(e *studio, asm *character.Assembly) *characterMesh {
	if asm == e.char.ed.Assembly() {
		return &e.char.mesh
	}
	if st.meshes == nil {
		st.meshes = map[*character.Assembly]*characterMesh{}
	}
	m := st.meshes[asm]
	if m == nil {
		m = &characterMesh{}
		st.meshes[asm] = m
	}
	return m
}

// request asks for the next missing roster picture, one per frame.
func (st *stage) request(e *studio) {
	if st.capture != nil || st.thumbSize.X == 0 {
		return
	}
	for _, en := range st.cards(st.group) {
		if img := st.thumbs[en.Path]; st.failed[en.Path] || img != nil && img.Rect.Size() == st.thumbSize {
			continue
		}
		name := en.Path
		if en.Problem != nil {
			st.failed[name] = true
			continue
		}
		st.sitter = name
		st.capture = &figureCapture{size: st.thumbSize, done: func(img *image.RGBA, err error) {
			st.capture = nil
			opaque(img)
			st.thumbs[name] = img
			if err != nil {
				st.failed[name] = true
			}
			st.changed()
			e.painted = image.Point{}
		}}
		return
	}
}

// sitting has the character of a roster picture pose far below the stage,
// where only the picture's own camera sees it.
func (st *stage) sitting(e *studio, s *figureScene) {
	c, err := st.cast(e, st.sitter)
	var m *characterMesh
	if err == nil {
		m = st.mesh(e, c.Assembly)
		if !m.prepare(e.root, c.Assembly) {
			err = fmt.Errorf("%s: %w", st.sitter, m.problem())
		}
	}
	if err != nil {
		st.failed[st.sitter] = true
		st.capture, s.capture = nil, nil
		e.fail(err)
		return
	}
	pose, err := c.Perform("", nil)
	if err != nil {
		pose = nil
	}
	h := m.extent[1]
	center := m.center
	center[1] += h * .33
	size := h * .46
	if t, ok := m.targets[""]; ok && t.extent[1] > 0 {
		center, size = t.center, max(t.extent[1], t.extent[0])*1.35
	}
	at := vec{0, -400 * h, 0}
	s.actors = append(s.actors, figureActor{asm: c.Assembly, mesh: m, pose: pose, weights: poseWeights(c.Assembly, pose), colors: st.colors(c), at: at})
	cam := stageCamera{target: center.Add(at), yaw: 18, pitch: 3, dist: float64(size) / 2 / math.Tan(rad(stageFOV/2)) * 1.1}
	st.capture.view = gfx.View{View: cam.view(), Proj: gfx.PerspectiveReverseZ(float32(rad(stageFOV)), float32(st.capture.size.X)/float32(st.capture.size.Y), float32(cam.dist)*.05), Clear: gfx.Color{R: .1, G: .11, B: .12, A: 1}}
}

// prop uploads a set piece once.
func (g *figureLayer) prop(p figureProp) (gfx.Instance, error) {
	key := p
	key.at = mgl32.Mat4{}
	in, ok := g.props[key]
	if !ok {
		var data gfx.MeshData
		switch p.name {
		case "sweep":
			data = sweepMesh()
		default:
			data = lathe([][4]float32{{0, 0, 0, 1}, {60, 0, 0, 1}})
		}
		data.Label = p.name
		mesh, err := g.owner.CreateMesh(&data)
		if err != nil {
			return in, err
		}
		c := linearColor(p.color)
		var glow vec
		if p.name == "sweep" {
			// Some of it does not depend on the lamps, so that no side of the
			// room falls dark.
			glow = vec(c).Mul(.3)
			c = vec(c).Mul(.75)
		}
		mat, err := g.owner.CreateMaterial(&gfx.MaterialDesc{Label: p.name, NoCastShadows: true, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{c[0], c[1], c[2], 1}, Emissive: glow, Roughness: .92}})
		if err != nil {
			_ = g.owner.DestroyMesh(mesh)
			return in, err
		}
		in = gfx.Instance{Mesh: mesh, Material: mat, Color: mgl32.Vec4{1, 1, 1, 1}}
		if g.props == nil {
			g.props = map[figureProp]gfx.Instance{}
		}
		g.props[key] = in
	}
	in.Transform = p.at
	return in, nil
}

// sweepMesh is a photographer's backdrop all the way round: a floor that
// curves up into a wall.
func sweepMesh() gfx.MeshData {
	const flat, bend, top = 5, 3.4, 14
	profile := [][4]float32{{0, 0, 0, 1}, {flat, 0, 0, 1}}
	for i := 1; i <= 20; i++ {
		s, c := math.Sincos(float64(i) / 20 * math.Pi / 2)
		profile = append(profile, [4]float32{float32(flat + bend*s), float32(bend - bend*c), float32(-s), float32(c)})
	}
	return lathe(append(profile, [4]float32{flat + bend, top, -1, 0}))
}

// lathe turns a profile of radius, height and normal around the upright axis.
// It is seen from the inside and from above.
func lathe(profile [][4]float32) gfx.MeshData {
	const around = 96
	var m gfx.MeshData
	for _, p := range profile {
		for i := range around + 1 {
			sin, cos := math.Sincos(float64(i) / around * 2 * math.Pi)
			s, c := float32(sin), float32(cos)
			m.Vertices = append(m.Vertices, p[0]*s, p[1], p[0]*c, p[2]*s, p[3], p[2]*c)
		}
	}
	for j := range uint32(len(profile) - 1) {
		for i := range uint32(around) {
			a, b := j*(around+1)+i, (j+1)*(around+1)+i
			m.Indices = append(m.Indices, a, b, b+1, a, b+1, a+1)
		}
	}
	return m
}

// project finds a point of the stage in the viewport.
func (st *stage) project(at vec, view image.Rectangle) image.Point {
	proj := gfx.PerspectiveReverseZ(float32(rad(stageFOV)), float32(view.Dx())/float32(max(1, view.Dy())), .1)
	v := proj.Mul4(st.camera.view()).Mul4x1(at.Vec4(1))
	if v[3] <= 0 {
		return image.Pt(-1, -1)
	}
	return view.Min.Add(image.Pt(int((v[0]/v[3]+1)/2*float32(view.Dx())), int((1-v[1]/v[3])/2*float32(view.Dy()))))
}
