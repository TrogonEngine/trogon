package physics

import (
	"errors"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

// MaxGroundSamples is the most samples a [Ground] may have on one side.
const MaxGroundSamples = 4097

// GroundDeck is a finite, axis-aligned solid in world metres. It shares
// the owning Ground's layer and lifetime. Its ID identifies this solid
// in queries and contacts and must be unique among colliders and grounds.
type GroundDeck struct {
	ID                  uuid.UUID
	Center, HalfExtents mgl32.Vec3
}

// Ground is a static piece of terrain: a grid of heights on the XZ plane.
// Terrain is many of them side by side, added and removed around the players
// with [Space].SetGround and RemoveGround; pieces that share their edge
// samples have no seam.
//
// It is solid from the surface down without end: whatever gets below comes
// up again, so a cave needs a place with no ground over it, or another
// layer. Where no other ground joins on, its sides are walls.
//
// Sample (i, j) is Heights[j*Width+i], at Origin + (i*Spacing, height,
// j*Spacing). Each cell is two triangles split along the diagonal from its
// lower X and Z corner to its higher one, as in the meshes of the worlds
// module, so what is drawn at full detail is what is stood on.
type Ground struct {
	Origin  mgl32.Vec3
	Spacing float32 // metres between samples
	// Width and Depth are the samples along X and Z, at least 2 each.
	Width, Depth int
	// Heights are in metres above Origin. The Space keeps the slice: do not
	// change it after SetGround.
	Heights []float32
	// Layer is the layers the ground is on, as in [Collider].
	Layer uint32
	// Decks are optional overhangs, such as a bridge above a lower
	// height field. As with Heights, keep this slice immutable.
	Decks []GroundDeck
}

// Check reports why g cannot be used, or nil.
func (g *Ground) Check() error {
	switch {
	case g.Width < 2 || g.Depth < 2 || g.Width > MaxGroundSamples || g.Depth > MaxGroundSamples:
		return errors.New("ground needs 2 to 4097 samples on each side")
	case len(g.Heights) != g.Width*g.Depth:
		return errors.New("ground heights are not Width by Depth samples")
	case !(g.Spacing > 0) || !finite(g.Spacing*float32(max(g.Width, g.Depth))):
		return errors.New("ground spacing is not a positive number")
	case !finite(g.Origin[0]) || !finite(g.Origin[1]) || !finite(g.Origin[2]):
		return errors.New("ground origin is not finite")
	case g.Layer == 0:
		return errors.New("ground is on no layer")
	}
	for i, d := range g.Decks {
		if d.ID == (uuid.UUID{}) {
			return errors.New("ground deck has zero ID")
		}
		for _, other := range g.Decks[:i] {
			if other.ID == d.ID {
				return errors.New("duplicate ground deck ID")
			}
		}
		for k, h := range d.HalfExtents {
			a, b := d.Center[k]-h, d.Center[k]+h
			if !finite(a) || !finite(b) || !(a < b) {
				return errors.New("ground deck needs positive finite dimensions")
			}
		}
	}
	for _, h := range g.Heights {
		if !finite(h) {
			return errors.New("ground has a height that is not finite")
		}
	}
	return nil
}

func finite(v float32) bool { return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0) }

// Grounds is the terrain of a [Space].
type Grounds interface {
	// SetGround adds the ground id, or replaces it. Queries report id as the
	// [Hit].Entity; it need not be an entity, but must not be the ID of a
	// collider. The change is seen at once, by queries too, and wakes the
	// rigid bodies over the old and the new ground. Grounds are world state:
	// checkpoints keep them and the state hash covers them, world files do
	// not. It refuses a ground that fails [Ground].Check and the zero id.
	SetGround(id uuid.UUID, g Ground) error
	// RemoveGround removes the ground id and reports whether there was one.
	RemoveGround(id uuid.UUID) bool
	// Ground returns the ground id. Do not change its Heights or Decks.
	Ground(id uuid.UUID) (Ground, bool)
	// GroundIDs appends the IDs of every ground to dst, sorted, and returns
	// the extended slice.
	GroundIDs(dst []uuid.UUID) []uuid.UUID
}
