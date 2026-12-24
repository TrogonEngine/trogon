package worlds

import (
	"maps"

	"github.com/trogonengine/trogon/procedural"
)

// Stroke is one reversible landscape edit. X and Z are metres, Y is
// centimetres. A single control point makes a round brush.
type Stroke struct {
	Mode     BrushMode
	Points   []procedural.Point
	Radius   int32
	Disabled bool
	Biome    Biome
	Asset    string // empty clears vegetation
	Spacing  int32
}

type BrushMode uint8

const (
	Sculpt      BrushMode = iota // additive height with a smooth shoulder
	RoadSpline                   // target height and path material
	RiverSpline                  // carve a bed below the water plane
	PaintBiome
	Plant
)

type PaintedSample struct {
	HeightCM int32
	Biome    Biome
}

// Painted returns a copy with a replacement top layer. Windows and
// patch meshes read it after all stamps, including on shared borders.
func (t *Terrain) Painted(samples map[procedural.Cell]PaintedSample) *Terrain {
	c := *t
	c.paint = maps.Clone(samples)
	return &c
}
