package studio

import (
	"image"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	contract "github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/debugdraw"
	sim "github.com/trogonengine/trogon/simulation/physics"
)

// colliderView draws what the physics feels over the 3D view. The 2D view
// always shows these shapes, they are its tiles.
type colliderView struct {
	on     bool
	owner  *render.Renderer
	pass   *debugdraw.Pass
	broken bool // the renderer refused the pass

	drawn  uint64 // the view's generation of the lines
	shown  bool
	shapes map[meshShape][][2]mgl32.Vec3 // edges in the mesh's own space
}

type meshShape struct {
	mesh     uuid.UUID
	revision uint32
	shape    uint8
}

// Lines of the meshes in one scene. A bigger mesh shows as its box, which
// says where it is and can still be read.
const (
	maxMeshEdges  = 6000
	maxSceneLines = 120000
)

// Linear light, as debugdraw wants it.
var (
	solidLine     = debugdraw.Style{Color: mgl32.Vec4{.06, .75, .30, 1}, Width: 1.5, Hidden: .25}
	triggerLine   = debugdraw.Style{Color: mgl32.Vec4{.95, .50, .03, 1}, Width: 1.5, Hidden: .25}
	shapeLine     = debugdraw.Style{Color: mgl32.Vec4{1, .55, .08, 1}, Width: 1.5, Hidden: .2}
	meshLine      = debugdraw.Style{Color: mgl32.Vec4{.42, .52, .55, 1}, Width: 1, Hidden: 0}
	characterLine = debugdraw.Style{Color: mgl32.Vec4{.10, .45, 1, 1}, Width: 1.5, Hidden: .25}
)

func (e *studio) toggleColliders() {
	c := &e.colliders
	c.on = !c.on
	e.status = "Colliders are hidden"
	if c.on {
		e.status = "Colliders    /    Green blocks, orange is a trigger, blue is a character"
	}
	e.redraw()
}

// prepareColliders runs before the renderer draws. It makes the lines again
// only after the view changed.
func (e *studio) prepareColliders(r *render.Renderer) {
	c := &e.colliders
	if r == nil {
		return
	}
	if c.owner != r { // also after the graphics device was lost
		c.owner, c.pass, c.broken, c.shown = r, nil, false, false
	}
	shapes := e.shownShapes()
	show := (e.navVisible() || c.on || len(shapes) > 0 || e.view.shade == shadeLines) && !c.broken && !e.flat && !e.design.on && !e.char.on && e.previewDoc == nil && e.surfaceEditor == nil && e.game.host == nil && e.scene != nil
	if !show {
		if c.shown {
			c.pass.Clear()
			c.shown = false
		}
		return
	}
	if c.pass == nil {
		pass, err := debugdraw.Register(r)
		if err != nil {
			c.broken = true
			e.log.Warn("studio: colliders cannot be drawn", "err", err)
			return
		}
		c.pass = pass
	}
	if c.shown && c.drawn == e.view.generation {
		return
	}
	c.pass.Clear()
	c.shown, c.drawn = true, e.view.generation
	e.drawMeshLines()
	e.drawNavigation()
	for _, n := range shapes {
		for _, l := range e.viewLines(n) {
			c.pass.Line(l[0], l[1], shapeLine)
		}
	}
	if !c.on {
		return
	}
	st := e.store()
	for i := range st.Len() {
		obj := st.At(i)
		if len(e.veiled) > 0 && e.veiled[st.ID(obj)] {
			continue
		}
		shape, _ := st.Get(obj, physics.ColliderComponentID).(*physics.Collider)
		body, _ := st.Get(obj, physics.CharacterBodyComponentID).(*physics.CharacterBody)
		if shape == nil && body == nil {
			continue
		}
		pose, ok := world.WorldTransform(st, obj)
		if !ok {
			continue
		}
		if body != nil {
			// The controller ignores rotation and scale: the capsule stands.
			low := pose.Position.Add(vec{0, body.Radius, 0})
			c.pass.Capsule(low, low.Add(vec{0, body.Height, 0}), body.Radius, characterLine)
		}
		if shape != nil {
			e.drawCollider(shape, pose)
		}
	}
}

func (e *studio) drawCollider(c *physics.Collider, pose world.GlobalTransform) {
	line := solidLine
	if c.Trigger {
		line = triggerLine
	}
	pass := e.colliders.pass
	at := func(p mgl32.Vec3) mgl32.Vec3 {
		return pose.Position.Add(pose.Rotation.Rotate(vec{p[0] * pose.Scale[0], p[1] * pose.Scale[1], p[2] * pose.Scale[2]}))
	}
	m := mgl32.Translate3D(at(c.Center).Elem()).Mul4(pose.Rotation.Mat4())
	big := max(mgl32.Abs(pose.Scale[0]), mgl32.Abs(pose.Scale[1]), mgl32.Abs(pose.Scale[2]))
	switch c.Shape {
	case physics.ShapeBox:
		half := c.HalfExtents
		for i := range half {
			half[i] = mgl32.Abs(half[i] * pose.Scale[i])
		}
		pass.OrientedBox(m, half, line)
	case physics.ShapeSphere:
		pass.Sphere(at(c.Center), c.Radius*big, line)
	case physics.ShapeCapsule:
		up := pose.Rotation.Rotate(vec{0, c.Height * big / 2, 0})
		pass.Capsule(at(c.Center).Sub(up), at(c.Center).Add(up), c.Radius*big, line)
	default:
		state := e.view.meshes.get(c.Mesh)
		if !state.ok {
			return // it comes, or the problems list says why not
		}
		edges := e.shapeEdges(c.Mesh, state, c.Shape)
		if edges == nil || pass.Lines()+len(edges) > maxSceneLines {
			half := state.half
			for i := range half {
				half[i] = mgl32.Abs(half[i] * pose.Scale[i])
			}
			box := mgl32.Translate3D(at(c.Center.Add(state.center)).Elem()).Mul4(pose.Rotation.Mat4())
			pass.OrientedBox(box, half, line)
			return
		}
		for _, s := range edges {
			pass.Line(at(s[0].Add(c.Center)), at(s[1].Add(c.Center)), line)
		}
	}
}

func (e *studio) drawMeshLines() {
	if e.view.shade != shadeLines {
		return
	}
	pass := e.colliders.pass
	e.meshLines(func(a, b vec) {
		if pass.Lines() < maxSceneLines {
			pass.Line(a, b, meshLine)
		}
	})
}

// withoutHelp runs draw while the renderer has no outlines, colliders or
// shapes of lights, and brings them back.
func (e *studio) withoutHelp(r *render.Renderer, draw func()) {
	e.drawOutlines(r, true)
	if c := &e.colliders; c.owner == r && c.pass != nil && c.shown {
		c.pass.Clear()
		e.drawMeshLines()
		defer func() {
			c.drawn = e.view.generation - 1 // out of date
			e.prepareColliders(r)
		}()
	}
	draw()
	e.drawOutlines(r, false)
}

// shapeEdges are the lines of a mesh as a collider of the given shape.
func (e *studio) shapeEdges(id uuid.UUID, state *meshState, shape uint8) [][2]mgl32.Vec3 {
	return e.colliders.edges(meshShape{id, state.revision, shape}, func() *contract.Mesh {
		mesh, _ := e.view.meshes.reg.Mesh(state.h)
		return mesh
	})
}

func (e *studio) meshEdges(id uuid.UUID, state *meshState) [][2]mgl32.Vec3 {
	return e.shapeEdges(id, state, physics.ShapeMesh)
}

// edges are the lines of a mesh collider, or nil if it has too many or makes
// no shape.
func (c *colliderView) edges(key meshShape, load func() *contract.Mesh) [][2]mgl32.Vec3 {
	if list, ok := c.shapes[key]; ok {
		return list
	}
	if c.shapes == nil {
		c.shapes = map[meshShape][][2]mgl32.Vec3{}
	}
	for old := range c.shapes {
		if old.mesh == key.mesh && old.revision != key.revision {
			delete(c.shapes, old)
		}
	}
	list := colliderEdges(load(), key.shape)
	c.shapes[key] = list
	return list
}

func colliderEdges(m *contract.Mesh, shape uint8) [][2]mgl32.Vec3 {
	if m == nil || m.IndexCount() == 0 || m.IndexCount() > 3*maxMeshEdges {
		return nil
	}
	points := make([]mgl32.Vec3, m.VertexCount)
	for i := range points {
		points[i] = m.Position(i)
	}
	var hulls []sim.Hull
	switch shape {
	case physics.ShapeHull:
		h, err := sim.NewHull(points)
		if err != nil {
			return nil
		}
		hulls = []sim.Hull{h}
	case physics.ShapeCompound:
		index := make([]uint32, m.IndexCount())
		for i := range index {
			index[i] = m.Index(i)
		}
		var err error
		if hulls, err = sim.DecomposeMesh(points, index); err != nil {
			return nil
		}
	}
	var list [][2]mgl32.Vec3
	seen := map[[2]mgl32.Vec3]bool{}
	add := func(a, b mgl32.Vec3) {
		if !seen[[2]mgl32.Vec3{a, b}] && !seen[[2]mgl32.Vec3{b, a}] {
			seen[[2]mgl32.Vec3{a, b}] = true
			list = append(list, [2]mgl32.Vec3{a, b})
		}
	}
	if shape == physics.ShapeMesh {
		for i := 0; i+2 < m.IndexCount(); i += 3 {
			a, b, c := points[m.Index(i)], points[m.Index(i+1)], points[m.Index(i+2)]
			add(a, b)
			add(b, c)
			add(c, a)
		}
	}
	for _, h := range hulls {
		for _, f := range h.Faces {
			for i := range f {
				add(h.Points[f[i]], h.Points[f[(i+1)%len(f)]])
			}
		}
	}
	if len(list) > maxMeshEdges {
		return nil
	}
	return list
}

// prepareView runs before each frame of the 3D view.
func (e *studio) prepareView(r *render.Renderer, out image.Point) {
	e.prepareMap(r, out)
	e.prepareColliders(r)
	e.beginStats(r, time.Now())
}
