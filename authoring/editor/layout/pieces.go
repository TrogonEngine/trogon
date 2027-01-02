package layout

import (
	"crypto/sha256"
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Projection is one of a layout's two scenes in a scene.
type Projection uint8

// Projections.
const (
	// Flat is a top-down map on the XY plane, Z = 0: a room's X is X and
	// its Z is Y. Package map2d reads its walls and gates as tiles, its
	// triggers as goals and its player as the player.
	Flat Projection = iota
	// Space is a level on the XZ plane with floors at Y = 0, walls 2.5 m
	// high and a character at spawn.
	Space
)

func (p Projection) String() string { return [...]string{"2D", "3D"}[p] }

// View selects the same pieces for Studio and the layout route.
func (p Projection) View() map2d.View {
	if p == Flat {
		return map2d.XYView
	}
	return map2d.XZView
}

// Role is what a piece is.
type Role uint8

// Roles. Walls, gates and floors are box colliders; rooms, keys and the
// objective box triggers; the player a character body.
const (
	Wall      Role = iota
	Gate           // the half of a locked door in one room; key N opens it
	Floor          // 3D only
	Room           // a checkpoint trigger over the room's floor
	Key            // key N, a trigger at the room's centre
	Objective      // a trigger at the room's centre
	Player         // at spawn's centre
)

// Piece is one entity of a projection. Each room owns its pieces: its
// own wall on every side, with a two-metre doorway where there is a door
// and a gate across it where the door is locked. The neighbour has the
// other half. IDs depend only on the host, the projection and what the
// room is, so a locked room's pieces have the same IDs in every layout.
type Piece struct {
	ID         uuid.UUID
	Projection Projection
	Room       Cell
	Role       Role
	N          int // the key or lock number
	Name       string
	// Min and Max bound the piece in the scene, in metres. A player's
	// box is its character's.
	Min, Max [3]float32
}

// Sizes of the projections, in metres.
const (
	WallThickness = .25
	WallHeight    = 2.5
	Doorway       = 2
	PlayerRadius  = .3
)

// Pieces returns the entities of both projections, room by room, for a
// layout whose host is host.
func (l *Layout) Pieces(host uuid.UUID) []Piece {
	var out []Piece
	for p := range Space + 1 {
		for z := range l.Config.Depth {
			for x := range l.Config.Width {
				out = append(out, l.room(Cell{X: x, Z: z}).pieces(host, p, float32(l.Config.RoomSize))...)
			}
		}
	}
	return out
}

// footprint is a box on the layout's plane, X and Z.
type footprint struct{ x0, z0, x1, z1 float32 }

func (r room) pieces(host uuid.UUID, p Projection, s float32) []Piece {
	x0, z0 := float32(r.Cell.X)*s, float32(r.Cell.Z)*s
	cx, cz := x0+s/2, z0+s/2
	var out []Piece
	add := func(key string, role Role, n int, name string, f footprint, y0, y1 float32) {
		piece := Piece{
			ID:         id(host, fmt.Sprintf("%s/%d,%d/%s", p, r.Cell.X, r.Cell.Z, key)),
			Projection: p, Room: r.Cell, Role: role, N: n,
			Name: fmt.Sprintf("%s %d,%d", name, r.Cell.X, r.Cell.Z),
		}
		if p == Flat {
			piece.Min, piece.Max = [3]float32{f.x0, f.z0, 0}, [3]float32{f.x1, f.z1, 0}
		} else {
			piece.Min, piece.Max = [3]float32{f.x0, y0, f.z0}, [3]float32{f.x1, y1, f.z1}
		}
		out = append(out, piece)
	}
	t, g := float32(WallThickness), float32(Doorway)
	if p == Space {
		add("floor", Floor, 0, "Floor", footprint{x0, z0, x0 + s, z0 + s}, -.2, 0)
	}
	add("room", Room, 0, "Room", footprint{x0 + t, z0 + t, x0 + s - t, z0 + s - t}, 0, .1)
	for side, lock := range r.Sides {
		// The side's full wall, then its two parts around the doorway.
		var full footprint
		along := side%2 == 1 // the wall runs along X
		switch side {
		case 0:
			full = footprint{x0 + s - t, z0, x0 + s, z0 + s}
		case 1:
			full = footprint{x0, z0 + s - t, x0 + s, z0 + s}
		case 2:
			full = footprint{x0, z0, x0 + t, z0 + s}
		case 3:
			full = footprint{x0, z0, x0 + s, z0 + t}
		}
		dir := [...]string{"+x", "+z", "-x", "-z"}[side]
		if lock == wall {
			add("wall/"+dir, Wall, 0, "Wall "+dir, full, 0, WallHeight)
			continue
		}
		lo, gap, hi := full, full, full
		if along {
			lo.x1, gap.x0, gap.x1, hi.x0 = cx-g/2, cx-g/2, cx+g/2, cx+g/2
		} else {
			lo.z1, gap.z0, gap.z1, hi.z0 = cz-g/2, cz-g/2, cz+g/2, cz+g/2
		}
		add("wall/"+dir+"/0", Wall, 0, "Wall "+dir, lo, 0, WallHeight)
		add("wall/"+dir+"/1", Wall, 0, "Wall "+dir, hi, 0, WallHeight)
		if lock >= 0 {
			add(fmt.Sprintf("gate/%s/%d", dir, lock), Gate, lock, fmt.Sprintf("Gate %d %s", lock, dir), gap, 0, WallHeight)
		}
	}
	for _, k := range r.Keys {
		add(fmt.Sprintf("key/%d", k), Key, k, fmt.Sprintf("Key %d", k), footprint{cx - .25, cz - .25, cx + .25, cz + .25}, 0, 1)
	}
	if r.Objective {
		add("objective", Objective, 0, "Objective", footprint{cx - .5, cz - .5, cx + .5, cz + .5}, 0, 2)
	}
	if r.Spawn {
		pr := float32(PlayerRadius)
		top := float32(0) // a top-down 2D player is a square
		if p == Space {
			top = 1.8
		}
		add("player", Player, 0, "Player", footprint{cx - pr, cz - pr, cx + pr, cz + pr}, 0, top)
	}
	return out
}

// id derives a stable entity ID from the host and a piece key.
func id(host uuid.UUID, key string) uuid.UUID {
	sum := sha256.Sum256(append(append(host[:], "layout/"...), key...))
	var u uuid.UUID
	copy(u[:], sum[:16])
	u[6] = u[6]&0x0f | 0x80 // version 8: custom
	u[8] = u[8]&0x3f | 0x80
	return u
}

// Entity returns the piece's scene entity. A box's transform is at its
// centre and scaled to its size, so its collider keeps the default half
// extents of 0.5 and Studio's 3D markers draw it to size. A player's
// transform is at its feet.
func (p Piece) Entity() world.SceneEntity {
	var centre, size [3]float32
	for i := range 3 {
		centre[i], size[i] = (p.Min[i]+p.Max[i])/2, p.Max[i]-p.Min[i]
	}
	if p.Projection == Flat {
		size[2] = 1
	}
	common := []world.SceneComponent{
		{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(core.MustText(p.Name))}}},
		{Name: "map2d.projection", Fields: []world.SceneField{{ID: 1, Value: core.BoolValue(p.Projection == Space)}}},
	}
	if p.Role == Player {
		feet := centre
		feet[1] = p.Min[1]
		c := world.SceneComponent{Name: "physics.character", Fields: []world.SceneField{{ID: 1, Value: core.Float32Value(PlayerRadius)}}}
		if p.Projection == Flat {
			c.Fields = append(c.Fields, world.SceneField{ID: 2, Value: core.Float32Value(0)})
		}
		return world.SceneEntity{ID: p.ID, Components: append(common,
			world.SceneComponent{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value(feet)}}}, c)}
	}
	collider := world.SceneComponent{Name: "physics.collider", Fields: []world.SceneField{{ID: 1, Value: core.UintValue(uint64(physics.ShapeBox))}}}
	if p.Role == Room || p.Role == Key || p.Role == Objective {
		collider.Fields = append(collider.Fields, world.SceneField{ID: 7, Value: core.BoolValue(true)})
	}
	return world.SceneEntity{ID: p.ID, Components: append(common,
		world.SceneComponent{Name: "world.transform", Fields: []world.SceneField{
			{ID: 1, Value: core.Vec3Value(centre)},
			{ID: 3, Value: core.Vec3Value(size)},
		}}, collider)}
}
