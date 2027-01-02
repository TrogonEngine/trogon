// Package land is the simulation half of the terrain plugin: what a terrain
// is made of, the collision grounds around the foci and the road props. It
// knows no renderer. What it does in a tick depends only on its arguments
// and on the world; everything it remembers between ticks it could work out
// again.
//
//god3:sim
package land

import (
	"cmp"
	"context"
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
	"uuid"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Limit is how far from the origin the terrain reaches on X and Z, in
// metres: there a float32 still tells half metres apart.
const Limit = 1 << 22

// Spec is everything the component says about what the terrain is.
type Spec struct {
	Seed         uint64
	Size         int32 // of a patch, metres
	PathZ        int32
	PathHeightCM int32
	Roads        bool
	Landmarks    int32
	PropSpacing  int32
}

// Land is a generated terrain. It is never changed, so any goroutine may
// use it.
type Land struct {
	paint   map[procedural.Cell]worlds.PaintedSample
	props   []procedural.Instance
	patches map[procedural.Cell][]procedural.Instance // props by patch
	Spec    Spec
	Network *worlds.Network // nil without roads
	key     uint64          // names everything the land was made from
	terrain *worlds.Terrain
	cuts    crossings
}

// New compiles the terrain and generates its road network.
func New(s Spec, roads worlds.RoadConfig, workers int, edits worlds.Edits, cuts []worlds.Crossing, strokes []worlds.Stroke) (*Land, error) {
	cfg := worlds.DefaultConfig()
	cfg.PathZ, cfg.PathHeightCM = s.PathZ, int64(s.PathHeightCM)
	t, err := worlds.New(cfg)
	if err != nil {
		return nil, err
	}
	if _, err := t.Window(s.Seed, s.Size); err != nil {
		return nil, err
	}
	l := &Land{Spec: s, terrain: t}
	h := fnv.New64a()
	fmt.Fprintf(h, "%v", s)
	if s.Roads {
		roads.Landmarks, roads.PropSpacing = int(s.Landmarks), s.PropSpacing
		r, err := t.Roads(roads)
		if err != nil {
			return nil, err
		}
		if l.Network, err = r.GenerateEdited(context.Background(), s.Seed, workers, edits); err != nil {
			return nil, err
		}
		fmt.Fprintf(h, "%v", roads) // fmt prints maps in key order
		if len(edits) > 0 {
			// Changing the layer invalidates the placement marker and
			// collision identities, even on a snapshot of the same seed.
			data, err := edits.Encode()
			if err != nil {
				return nil, err
			}
			// A newer generator can produce a different layout from
			// identical inputs. Never reuse a snapshot's old placement
			// marker in that case.
			h.Write([]byte(l.Network.Revision()))
			h.Write(data)
		}
	}
	if len(cuts) > 0 {
		fmt.Fprintf(h, "/crossings:%v", cuts)
		if err := l.cut(cuts); err != nil {
			return nil, err
		}
	}
	if l.Network != nil {
		l.props = l.Network.Props
	}
	if len(strokes) > 0 {
		if err := l.sculpt(strokes); err != nil {
			return nil, err
		}
		fmt.Fprintf(h, "/landscape:%#v", strokes)
	}
	l.patches = l.byPatch()
	l.key = h.Sum64()
	return l, nil
}

// Window returns an empty window on the land, roads included.
func (l *Land) Window() (*worlds.Window, error) {
	w, err := l.terrain.Window(l.Spec.Seed, l.Spec.Size)
	if err == nil && (l.Network != nil || len(l.cuts.extra) > 0) {
		var stamps []worlds.Stamp
		if l.Network != nil {
			stamps = l.Network.Stamps()
		}
		err = w.Stamp(append(stamps, l.cuts.extra...))
	}
	return w, err
}

// Cell returns the patch that holds the point x, z, and false for a point
// beyond Limit.
func (l *Land) Cell(x, z float32) (procedural.Cell, bool) {
	if !(x > -Limit && x < Limit && z > -Limit && z < Limit) {
		return procedural.Cell{}, false
	}
	s := float64(l.Spec.Size)
	return procedural.Cell{X: int32(math.Floor(float64(x) / s)), Z: int32(math.Floor(float64(z) / s))}, true
}

func (l *Land) sample(x, z int32) (int32, worlds.Biome) {
	c := procedural.Cell{X: x, Z: z}
	if v, ok := l.paint[c]; ok {
		return v.HeightCM, v.Biome
	}
	if h, ok := l.cuts.samples[c]; ok {
		return h, worlds.Path
	}
	if l.Network != nil {
		if h, b, ok := l.Network.Ground(c); ok {
			return h, b
		}
	}
	h, b, _ := l.terrain.Sample(l.Spec.Seed, c) // cannot fail within Limit
	return h, b
}

// Height returns the height in metres of the ground at x, z: that of the
// full-detail mesh, and of what is stood on.
func (l *Land) Height(x, z float32) (float32, bool) {
	if _, ok := l.Cell(x, z); !ok {
		return 0, false
	}
	fx, fz := math.Floor(float64(x)), math.Floor(float64(z))
	i, j, u, v := int32(fx), int32(fz), float64(x)-fx, float64(z)-fz
	at := func(i, j int32) float64 { h, _ := l.sample(i, j); return float64(h) / 100 }
	// The two triangles of a cell, as in Patches.Mesh.
	low, high, across := at(i, j), at(i+1, j+1), 0.0
	if v > u {
		across = at(i, j+1)
		return float32(low + float64(v*(across-low)) + float64(u*(high-across))), true
	}
	across = at(i+1, j)
	return float32(low + float64(u*(across-low)) + float64(v*(high-across))), true
}

// Biome returns the biome of the sample nearest to x, z.
func (l *Land) Biome(x, z float32) (worlds.Biome, bool) {
	if _, ok := l.Cell(x, z); !ok {
		return 0, false
	}
	_, b := l.sample(int32(math.Floor(float64(x)+0.5)), int32(math.Floor(float64(z)+0.5)))
	return b, true
}

// tag starts every stable ID of one kind, so that what a terrain left in a
// world is found again without remembering it.
type tag [6]byte

var (
	groundTag = tag{'t', 'r', 'n', 'g', 'n', 'd'}
	propTag   = tag{'t', 'r', 'n', 'p', 'r', 'p'}
)

func (t tag) on(id uuid.UUID) bool { return tag(id[:6]) == t }

// id derives the stable ID of what stands at x, z of the land of entity
// terrain. A land made from anything else, or another salt, gives others.
func (t tag) id(terrain uuid.UUID, l *Land, salt uint32, x, z int32) uuid.UUID {
	var in uuid.UUID
	binary.BigEndian.PutUint64(in[:], l.key^uint64(salt)*0x9E3779B97F4A7C15)
	binary.BigEndian.PutUint32(in[8:], uint32(x))
	binary.BigEndian.PutUint32(in[12:], uint32(z))
	id := world.SubID(terrain, in)
	copy(id[:], t[:])
	return id
}

func compareIDs(a, b uuid.UUID) int {
	return cmp.Or(cmp.Compare(binary.BigEndian.Uint64(a[:8]), binary.BigEndian.Uint64(b[:8])),
		cmp.Compare(binary.BigEndian.Uint64(a[8:]), binary.BigEndian.Uint64(b[8:])))
}

func compareCells(a, b procedural.Cell) int {
	return cmp.Or(cmp.Compare(a.Z, b.Z), cmp.Compare(a.X, b.X))
}
