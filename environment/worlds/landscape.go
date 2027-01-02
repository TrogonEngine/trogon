package worlds

import (
	"maps"
	"slices"

	"github.com/trogonengine/trogon/environment/procedural"
)

// BiomeMask selects ground painted by earlier layers or by the generator.
type BiomeMask uint8

const AllBiomes BiomeMask = 1<<(Path+1) - 1

// Mask returns the bit for this biome. Combine masks with |.
func (b Biome) Mask() BiomeMask { return 1 << b }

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
	Mask     BiomeMask // zero applies to all biomes
	Density  int32     // percent of eligible plant sites, zero means full coverage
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

// Painted returns a copy with a replacement top layer on the ground, and
// with props in place of its own, less those outside the region. Props that
// stay where they were keep their IDs. The roads stay roads, even below a
// river, and Stamps still describes the ground without the layer.
func (n *Network) Painted(samples map[procedural.Cell]PaintedSample, props []procedural.Instance) *Network {
	next := *n
	// Placement edits target the generated network, before the layer.
	next.generated = n.Revision()
	gr := *n.ground
	gr.height, gr.biome = slices.Clone(gr.height), slices.Clone(gr.biome)
	next.ground = &gr
	for i := range gr.height {
		if s, ok := samples[gr.cell(int32(i))]; ok {
			gr.height[i], gr.biome[i] = s.HeightCM, s.Biome
		}
	}
	next.Landmarks = slices.Clone(n.Landmarks)
	for i, l := range next.Landmarks {
		next.Landmarks[i].HeightCM = gr.height[gr.at(l.Cell)]
	}
	type site struct {
		asset string
		cell  procedural.Cell
	}
	at := func(p procedural.Instance) site { return site{p.Asset, procedural.Cell{X: p.X, Z: p.Z}} }
	ids := make(map[site]string, len(n.Props))
	for i, p := range n.Props {
		ids[at(p)] = n.PropID(i)
	}
	next.Props, next.propIDs = nil, nil
	for _, p := range props {
		if _, ok := gr.index(at(p).cell); ok {
			next.Props = append(next.Props, p)
		}
	}
	// PropID still falls back on the site, which names a new prop.
	names := make([]string, len(next.Props))
	for i, p := range next.Props {
		id, ok := ids[at(p)]
		if !ok {
			id = next.PropID(i)
		}
		names[i] = id
	}
	next.propIDs = names
	return &next
}
