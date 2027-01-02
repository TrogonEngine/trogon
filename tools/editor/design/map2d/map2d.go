// Package map2d reads a side-view 2D map from a scene's entities and walks
// a scripted route across it, tick by tick, with the same result every
// time the same map and route run.
//
// The map is the engine's physics components seen on the XY plane (X
// right, Y up, Z ignored): a [physics.Collider] is a solid tile, or a
// goal when it is a trigger, and the first [physics.CharacterBody] by
// stable ID is the player, its origin at the feet. A [Body] can turn
// a solid tile into a movable box, circle, capsule or convex [Polygon].
//
// [Run] applies route input and gravity to an upright box in simulation/physics/flat.
// It runs as a Play step on the copy and never touches the authored scene.
package map2d

import (
	"errors"
	"fmt"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/exact"
	"github.com/trogonengine/trogon/simulation/physics/flat"
)

// Plugin registers the physics components a map is authored with, for an
// App without the physics plugin, such as the editor's.
type Plugin struct{ core.BasePlugin }

// ID implements [core.Plugin].
func (Plugin) ID() string { return "map2d.types" }

// Requires implements [core.Plugin].
func (Plugin) Requires() []core.Capability { return []core.Capability{world.Capability} }

// Build registers physics, map and layout projection components.
func (Plugin) Build(a *core.App) error {
	return world.Register(a,
		world.Define[physics.Collider](physics.DefaultCollider()),
		world.Define[physics.CharacterBody](physics.DefaultCharacterBody()),
		world.Define[Platform](Platform{}),
		world.Define[Body](DefaultBody()),
		world.Define[Movement](DefaultMovement()),
		world.Define[Projection](Projection{}),
		world.Define[Polygon](DefaultPolygon(mgl32.Vec2{.5, .5})))
}

// Role is what an entity is in the map.
type Role uint8

// Roles.
const (
	Marker      Role = iota // no collider or character: drawn, ignored by the route
	Solid                   // a collider that blocks the player
	Goal                    // a trigger the route must reach
	Player                  // a character body
	Unsupported             // a mesh has no 2D shape
)

// Box is a rectangle on the XY plane, in metres.
type Box struct {
	ID                     uuid.UUID
	MinX, MinY, MaxX, MaxY float32
}

// Bounds returns the axis-aligned rectangle around e and its role. A
// marker is a half-metre square at its position.
func Bounds(st world.Store, e world.Entity) (Box, Role) {
	b, role, _ := Project(st, e)
	return b, role
}

// Silhouette describes the part of a projected rectangle covered by a
// collider. Its zero value fills the rectangle. A positive Count selects
// a polygon. Otherwise it is a box with the given half extents, turned
// around its centre by the angle with
// sine Sin and cosine Cos. A positive Radius adds round caps at the two
// ends of its local Y axis. A zero-length capsule is a circle.
type Silhouette struct {
	HalfWidth, HalfHeight, Radius float32
	Sin, Cos                      float32
	// When Count is positive, Vertices[:Count] are offsets from the
	// bounding box centre in world metres, Y up, in authored order.
	Count    int
	Vertices [MaxVertices]mgl32.Vec2
}

// Project returns the bounds, role and silhouette of e on the XY plane.
func Project(st world.Store, e world.Entity) (Box, Role, Silhouette) {
	g, _ := world.WorldTransform(st, e)
	return ProjectAt(st, e, g)
}

// ProjectAt is Project for a caller that already has e's world transform
// g, such as one read right after Store.Propagate.
func ProjectAt(st world.Store, e world.Entity, g world.GlobalTransform) (Box, Role, Silhouette) {
	id := st.ID(e)
	if c, ok := st.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody); ok {
		return playerBounds(id, g, c), Player, Silhouette{}
	}
	if c, ok := st.Get(e, physics.ColliderComponentID).(*physics.Collider); ok {
		p, _ := st.Get(e, PolygonComponentID).(*Polygon)
		_, b, role, shape, _ := tile(id, g, c, p)
		return b, role, shape
	}
	return rectangle(id, g.Position[0], g.Position[1], .25, .25), Marker, Silhouette{}
}

func rectangle(id uuid.UUID, x, y, hx, hy float32) Box {
	return Box{ID: id, MinX: x - hx, MaxX: x + hx, MinY: y - hy, MaxY: y + hy}
}

func playerBounds(id uuid.UUID, g world.GlobalTransform, c *physics.CharacterBody) Box {
	hw := c.Radius * abs(g.Scale[0])
	h := (c.Height + 2*c.Radius) * abs(g.Scale[1])
	x, y := g.Position[0], g.Position[1]
	return Box{ID: id, MinX: x - hw, MaxX: x + hw, MinY: y, MaxY: y + h}
}

// Use the same twist around Z and scaled centre offset for the simulation,
// inspector bounds and inverse mapping of pointer edits.
func tileFrame(id uuid.UUID, g world.GlobalTransform, c *physics.Collider) (flat.Collider, float32, float32) {
	f := flat.Collider{ID: id, Layer: c.Layer, Mask: c.Mask, Trigger: c.Trigger, Motion: flat.Motion(c.Motion)}
	z, w := float64(g.Rotation.V[2]), float64(g.Rotation.W)
	f.Rotation = float32(exact.Atan2(2*z*w, float64(w*w)-float64(z*z)))
	s, co := exact.Sincos(float64(f.Rotation))
	sn, cs := float32(s), float32(co)
	dx, dy := float32(c.Center[0]*g.Scale[0]), float32(c.Center[1]*g.Scale[1])
	x := g.Position[0] + (float32(dx*cs) - float32(dy*sn))
	y := g.Position[1] + (float32(dx*sn) + float32(dy*cs))
	f.Position = mgl32.Vec2{x, y}
	return f, sn, cs
}

func tile(id uuid.UUID, g world.GlobalTransform, c *physics.Collider, p *Polygon) (flat.Collider, Box, Role, Silhouette, error) {
	f, sn, cs := tileFrame(id, g, c)
	x, y := f.Position[0], f.Position[1]
	if p != nil && p.Enabled {
		if c.Shape != physics.ShapeBox {
			return invalidPolygon(f, errors.New("requires a box collider"))
		}
		return projectPolygon(p, g.Scale, f, sn, cs)
	}
	sx, sy := abs(g.Scale[0]), abs(g.Scale[1])
	var shape Silhouette
	var hx, hy float32
	switch c.Shape {
	case physics.ShapeBox:
		a, b := float32(c.HalfExtents[0]*sx), float32(c.HalfExtents[1]*sy)
		f.Shape = flat.Box(mgl32.Vec2{a, b})
		if sn != 0 && cs != 0 {
			shape = Silhouette{HalfWidth: a, HalfHeight: b, Sin: sn, Cos: cs}
		}
		hx, hy = abs(a*cs)+abs(b*sn), abs(a*sn)+abs(b*cs)
	case physics.ShapeSphere, physics.ShapeCapsule:
		scale := max(sx, sy)
		r := float32(c.Radius * scale)
		hx, hy = r, r
		f.Shape = flat.Circle(r)
		shape = Silhouette{HalfWidth: r, Radius: r, Sin: sn, Cos: cs}
		if c.Shape == physics.ShapeCapsule {
			h := float32(c.Height*scale) / 2
			shape.HalfHeight = h
			f.Shape = flat.Capsule(mgl32.Vec2{0, -h}, mgl32.Vec2{0, h}, r)
			hx += abs(float32(h * sn))
			hy += abs(float32(h * cs))
		}
	default:
		return f, rectangle(id, x, y, .25, .25), Unsupported, Silhouette{}, nil
	}
	role := Solid
	if f.Trigger {
		role = Goal
	}
	return f, rectangle(id, x, y, hx, hy), role, shape, nil
}

func abs(v float32) float32 { return max(v, -v) }

// Map is the part of a scene the route needs, sorted by stable ID.
type Map struct {
	Player        uuid.UUID
	Body          Box        // the player's box
	Feet          [2]float32 // the player's origin
	Mask          uint32
	Solids, Goals []Box
	Bodies        []uuid.UUID // dynamic bodies, including those outside the player mask
	Unsupported   int         // colliders without a 2D shape, left out
}

// ErrNoPlayer is returned by [Read] for a map without a character body.
var ErrNoPlayer = errors.New("the map has no player: add one with Ctrl+P")

// Read collects the XY map from st, excluding the 3D projection.
func Read(st world.Store) (Map, error) {
	var m Map
	err := m.read(st, XYView, nil)
	return m, err
}

// read reuses the caller's slices. Store.At already walks in stable ID
// order. Find the player first so the same mask applies to every solid.
func (m *Map) read(st world.Store, view View, tiles *[]flat.Collider) error {
	st.Propagate()
	*m = Map{Solids: m.Solids[:0], Goals: m.Goals[:0], Bodies: m.Bodies[:0]}
	var bodyMask uint32
	for i := range st.Len() {
		e := st.At(i)
		if !view.Includes(st, e) {
			continue
		}
		if b, ok := st.Get(e, BodyComponentID).(*Body); ok && b.Dynamic {
			col, _ := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
			if err := checkBody(st, e, col); err != nil {
				return err
			}
			m.Bodies = append(m.Bodies, st.ID(e))
			bodyMask |= col.Mask
		}
		if c, ok := st.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody); ok && m.Player == (uuid.UUID{}) {
			g, ok := st.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform)
			if !ok || !st.Has(e, world.TransformComponentID) {
				return fmt.Errorf("player %s has no transform", st.ID(e))
			}
			m.Player, m.Mask = st.ID(e), c.Mask
			m.Feet = [2]float32{g.Position[0], g.Position[1]}
			m.Body = playerBounds(m.Player, *g, c)
		}
	}
	if m.Player == (uuid.UUID{}) {
		return ErrNoPlayer
	}
	for i := range st.Len() {
		e := st.At(i)
		if !view.Includes(st, e) {
			continue
		}
		c, ok := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
		p, _ := st.Get(e, PolygonComponentID).(*Polygon)
		if !ok || st.Has(e, physics.CharacterBodyComponentID) {
			if p != nil && p.Enabled {
				return fmt.Errorf("polygon %s needs a box collider without a character", st.ID(e))
			}
			continue
		}
		g, ok := st.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform)
		if !ok || !st.Has(e, world.TransformComponentID) {
			return fmt.Errorf("collider %s has no transform", st.ID(e))
		}
		f, b, role, _, err := tile(st.ID(e), *g, c, p)
		if err != nil {
			return err
		}
		switch role {
		case Unsupported:
			m.Unsupported++
			continue
		case Goal:
			m.Goals = append(m.Goals, b)
		case Solid:
			if c.Layer&m.Mask != 0 {
				m.Solids = append(m.Solids, b)
			} else if c.Layer&bodyMask == 0 && !GetBody(st, e).Dynamic {
				continue
			}
			f.OneWay = OneWay(st, e)
		}
		if tiles != nil {
			*tiles = append(*tiles, f)
		}
	}
	return nil
}

// Floor returns the lowest edge of the level or the player's feet when
// there is no level geometry. A falling body cannot lower the fall boundary.
func (m Map) Floor() float32 {
	y, _ := m.floor()
	return y
}

func (m Map) floor() (float32, bool) {
	y, found := m.Body.MinY, false
	j := 0
	for _, s := range m.Solids {
		for j < len(m.Bodies) && m.Bodies[j].Compare(s.ID) < 0 {
			j++
		}
		if j < len(m.Bodies) && m.Bodies[j] == s.ID {
			continue
		}
		if !found || s.MinY < y {
			y, found = s.MinY, true
		}
	}
	return y, found
}
