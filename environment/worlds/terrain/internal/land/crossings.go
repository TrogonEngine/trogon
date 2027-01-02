package land

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Both drawing and simulation read these immutable clipped boxes. A
// patch owns just its part, so unloading one never removes its neighbour.
type crossings struct {
	samples map[procedural.Cell]int32
	extra   []worlds.Stamp // stamps outside the road network
	detail  map[procedural.Cell]bool
	decks   map[procedural.Cell][]physics.GroundDeck
}

// cut runs once per generated terrain. The plugin has already checked
// bounds, clearance, disjoint footprints and the layer's sample budget.
func (l *Land) cut(cs []worlds.Crossing) error {
	u := &l.cuts
	u.samples = make(map[procedural.Cell]int32)
	u.detail = make(map[procedural.Cell]bool)
	u.decks = make(map[procedural.Cell][]physics.GroundDeck)
	var stamps []worlds.Stamp
	size := l.Spec.Size
	patch := func(x, z int32) procedural.Cell {
		c, _ := l.Cell(float32(x), float32(z))
		return c
	}
	for _, c := range cs {
		b, f := c.Bounds(), c.Floor
		for z := b.MinZ; z <= b.MaxZ; z++ {
			for x := b.MinX; x <= b.MaxX; x++ {
				// Grade both banks using integer centimetres, including
				// the run onto the deck. The passage itself stays level.
				bank := int64(max(c.BankM, 1))
				run := min(bank, int64(max(0, f.MinX-x, x-f.MaxX, f.MinZ-z, z-f.MaxZ)))
				h := c.FloorCM + int32(int64(c.TopCM-c.FloorCM)*run/bank)
				at := procedural.Cell{X: x, Z: z}
				u.samples[at] = h
				s := worlds.Stamp{Cell: at, HeightCM: h, Path: true}
				if l.Network != nil {
					if _, _, ok := l.Network.Ground(at); ok {
						stamps = append(stamps, s)
						continue
					}
				}
				u.extra = append(u.extra, s)
			}
		}
		// Include adjacent patches so seam decimation cannot erase a bank.
		a, d := patch(b.MinX, b.MinZ), patch(b.MaxX, b.MaxZ)
		for z := a.Z - 1; z <= d.Z+1; z++ {
			for x := a.X - 1; x <= d.X+1; x++ {
				u.detail[procedural.Cell{X: x, Z: z}] = true
			}
		}
		for _, span := range c.Covers {
			r := c.Deck(span)
			a, d := patch(r.MinX, r.MinZ), patch(r.MaxX-1, r.MaxZ-1)
			for z := a.Z; z <= d.Z; z++ {
				for x := a.X; x <= d.X; x++ {
					at := procedural.Cell{X: x, Z: z}
					lo := mgl32.Vec3{float32(max(x*size, r.MinX)), float32(float64(c.TopCM-c.ThicknessCM) / 100), float32(max(z*size, r.MinZ))}
					hi := mgl32.Vec3{float32(min((x+1)*size, r.MaxX)), float32(float64(c.TopCM) / 100), float32(min((z+1)*size, r.MaxZ))}
					u.decks[at] = append(u.decks[at], physics.GroundDeck{Center: lo.Add(hi).Mul(.5), HalfExtents: hi.Sub(lo).Mul(.5)})
				}
			}
		}
	}
	if len(stamps) > 0 {
		n, err := l.Network.WithPassages(stamps)
		if err != nil {
			return err
		}
		l.Network = n
	}
	return nil
}

// FullDetail reports patches that must preserve the passage profile.
func (l *Land) FullDetail(c procedural.Cell) bool { return l.cuts.detail[c] }

// Geometry returns the immutable deck geometry for drawing, without IDs.
func (l *Land) Geometry(c procedural.Cell) []physics.GroundDeck { return l.cuts.decks[c] }

// Decks gives each piece its own collider ID under the patch's stable ID.
func (l *Land) Decks(c procedural.Cell, parent uuid.UUID) []physics.GroundDeck {
	pieces := l.Geometry(c)
	if len(pieces) == 0 {
		return nil
	}
	out := make([]physics.GroundDeck, len(pieces))
	for i, d := range pieces {
		d.ID = world.SubID(parent, uuid.UUID{'d', 'e', 'c', 'k', 12: byte(i >> 24), byte(i >> 16), byte(i >> 8), byte(i)})
		out[i] = d
	}
	return out
}

// OwnsSurface distinguishes terrain from other colliders on the same layer.
func (l *Land) OwnsSurface(sp physics.Space, terrain uuid.UUID, layer uint32, x, z int32, hit uuid.UUID) bool {
	id := groundTag.id(terrain, l, layer, x, z)
	g, ok := sp.Ground(id)
	if !ok {
		return false
	}
	if id == hit {
		return true
	}
	for _, d := range g.Decks {
		if d.ID == hit {
			return true
		}
	}
	return false
}
