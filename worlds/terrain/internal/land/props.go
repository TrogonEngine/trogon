package land

import (
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/exact"
)

// Prop is what an entity standing for a prop is made of, besides its
// transform.
type Prop struct {
	Components []core.ComponentID
	Writes     []Write
}

// Write is the value of one field.
type Write struct {
	Component core.ComponentID
	Field     core.FieldID
	Value     core.Value
}

// PropsKey names the set of props the terrain should have, never 0, or is 0
// for none.
func (l *Land) PropsKey(props map[string]Prop, window *Grounds) uint64 {
	if l == nil || l.Network == nil && len(l.props) == 0 || len(props) == 0 {
		return 0
	}
	if window != nil {
		return window.propKey
	}
	return max(l.key, 1)
}

// PlaceProps queues commands that leave the road props of l and no others of
// a terrain in s; a nil l has none. A prop whose entity exists is left as it
// is. A component the world has no type for is left out.
func PlaceProps(s world.Store, b *world.CommandBuffer, terrain uuid.UUID, l *Land, props map[string]Prop, window *Grounds) {
	var wanted map[uuid.UUID]bool
	if l.PropsKey(props, window) != 0 {
		wanted = make(map[uuid.UUID]bool, len(l.props))
		for _, in := range l.props {
			p, ok := props[in.Asset]
			if !ok {
				continue
			}
			if window != nil {
				cell, inside := l.Cell(float32(in.X), float32(in.Z))
				if !inside {
					continue
				}
				if _, ok := slices.BinarySearchFunc(window.cells, cell, compareCells); !ok {
					continue
				}
			}
			id := propTag.id(terrain, l, 0, in.X, in.Z)
			wanted[id] = true
			if _, ok := s.Lookup(id); ok {
				continue
			}
			r := b.SpawnID(id)
			b.Add(r, world.TransformComponentID)
			t := world.IdentityTransform()
			t.Position = mgl32.Vec3{float32(in.X), float32(float64(in.Y) / 100), float32(in.Z)}
			t.Rotation = turned(float64(in.Yaw))
			for _, w := range Writes(&t) {
				b.Set(r, world.TransformComponentID, w.Field, w.Value)
			}
			for _, c := range p.Components {
				if _, ok := s.Types().ByID(c); ok {
					b.Add(r, c)
				}
			}
			for _, w := range p.Writes {
				if _, ok := s.Types().ByID(w.Component); ok {
					b.Set(r, w.Component, w.Field, w.Value)
				}
			}
		}
	}
	// Entities come in the order of their IDs, so those with the tag stand
	// together.
	var first uuid.UUID
	copy(first[:], propTag[:])
	lo, hi := 0, s.Len()
	for lo < hi {
		if mid := int(uint(lo+hi) >> 1); compareIDs(s.ID(s.At(mid)), first) < 0 {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	for ; lo < s.Len(); lo++ {
		id := s.ID(s.At(lo))
		if !propTag.on(id) {
			break
		}
		if !wanted[id] {
			b.Destroy(world.RefID(id))
		}
	}
}

// Writes lists the authored fields of a component.
func Writes[T any, PT interface {
	*T
	Schema() core.ComponentSchema
	GetField(core.FieldID) (core.Value, bool)
}](c PT) []Write {
	s := c.Schema()
	out := make([]Write, 0, len(s.Fields))
	for _, f := range s.Fields {
		if v, ok := c.GetField(f.ID); ok && f.Class == core.Authored {
			out = append(out, Write{Component: s.ID, Field: f.ID, Value: v})
		}
	}
	return out
}

// turned is the rotation by yaw degrees about the vertical.
func turned(yaw float64) mgl32.Quat {
	s, c := exact.Sincos(yaw * math.Pi / 360)
	return mgl32.Quat{W: float32(c), V: mgl32.Vec3{0, float32(s), 0}}
}
