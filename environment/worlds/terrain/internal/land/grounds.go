package land

import (
	"encoding/binary"
	"hash/fnv"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// Around says which grounds a world should have: the patches within Radius
// patches of a focus, on X and on Z.
type Around struct {
	Terrain uuid.UUID // the terrain's entity
	Layer   uint32
	Radius  int32
	// Foci are the patches the foci are in, sorted with SortCells.
	Foci []procedural.Cell
}

// SortCells sorts cells and drops repeats, in place.
func SortCells(c []procedural.Cell) []procedural.Cell {
	slices.SortFunc(c, compareCells)
	return slices.Compact(c)
}

// Grounds keeps the terrain grounds of one world's Space. It holds no
// state of the simulation: only buffers and answers it would find again.
type Grounds struct {
	// What ids and cells were worked out for.
	land   *Land
	around Around
	ids    []uuid.UUID // wanted, sorted
	cells  []procedural.Cell

	margin  []procedural.Cell // scratch of PlaceProps
	have    []uuid.UUID
	added   []uuid.UUID
	propKey uint64
}

// HasGround checks the physics space itself. A wanted patch may not have
// been installed yet or the space may have been restored independently.
func (l *Land) HasGround(sp physics.Space, terrain uuid.UUID, layer uint32, c procedural.Cell) bool {
	_, ok := sp.Ground(groundTag.id(terrain, l, layer, c.X, c.Z))
	return ok
}

// Update installs the prepared collision patches only. Background samples
// may be resident in the same window but must never affect physics.
func (g *Grounds) Update(sp physics.Space, window *worlds.Window) error {
	l, a := g.land, g.around
	g.have = sp.GroundIDs(g.have[:0])
	n := 0
	for _, id := range g.have {
		if groundTag.on(id) {
			g.have[n] = id
			n++
		}
	}
	g.have = g.have[:n]
	if slices.Equal(g.have, g.ids) {
		return nil
	}
	// Keep the previous window intact until every new patch, including
	// its decks, has been accepted. Roll back additions on refusal.
	g.added = g.added[:0]
	for _, c := range g.cells {
		id := groundTag.id(a.Terrain, l, a.Layer, c.X, c.Z)
		if _, ok := slices.BinarySearchFunc(g.have, id, compareIDs); ok {
			continue
		}
		p, _ := window.Patch(c)
		gr := ground(p, c, l.Spec.Size, a.Layer)
		gr.Decks = l.Decks(c, id)
		if err := sp.SetGround(id, gr); err != nil {
			for _, added := range g.added {
				sp.RemoveGround(added)
			}
			return err
		}
		g.added = append(g.added, id)
	}
	for _, id := range g.have {
		if _, ok := slices.BinarySearchFunc(g.ids, id, compareIDs); !ok {
			sp.RemoveGround(id)
		}
	}
	return nil
}

// cellsAround appends the patches within radius patches of the foci to an
// empty slice, in row order.
func cellsAround(dst, foci []procedural.Cell, radius int32) []procedural.Cell {
	for _, f := range foci {
		for z := f.Z - radius; z <= f.Z+radius; z++ {
			for x := f.X - radius; x <= f.X+radius; x++ {
				dst = append(dst, procedural.Cell{X: x, Z: z})
			}
		}
	}
	return SortCells(dst)
}

// Prepare returns the required cells in row order and whether the set
// needs refreshing. Do not mutate the returned slice.
func (g *Grounds) Prepare(l *Land, a Around) ([]procedural.Cell, bool) {
	if l == g.land && a.Terrain == g.around.Terrain && a.Layer == g.around.Layer && a.Radius == g.around.Radius && slices.Equal(a.Foci, g.around.Foci) {
		return g.cells, false
	}
	foci := append(g.around.Foci[:0], a.Foci...)
	g.land, g.around = l, a
	g.around.Foci = foci
	g.cells, g.ids = g.cells[:0], g.ids[:0]
	if l == nil || a.Radius < 0 {
		return g.cells, true
	}
	g.cells = cellsAround(g.cells, foci, a.Radius)
	// Checkpoints retain the marker on the terrain. It must identify
	// the covered cells independently of focus order and previous ticks.
	h := fnv.New64a()
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], l.key)
	h.Write(buf[:])
	for _, c := range g.cells {
		binary.LittleEndian.PutUint32(buf[:4], uint32(c.X))
		binary.LittleEndian.PutUint32(buf[4:], uint32(c.Z))
		h.Write(buf[:])
		g.ids = append(g.ids, groundTag.id(a.Terrain, l, a.Layer, c.X, c.Z))
	}
	g.propKey = max(h.Sum64(), 1)
	slices.SortFunc(g.ids, compareIDs)
	return g.cells, true
}

// ground is the full-detail surface of a patch, edges included.
func ground(p *worlds.Patch, c procedural.Cell, size int32, layer uint32) physics.Ground {
	n := size + 1
	x0, z0 := c.X*size, c.Z*size
	h := make([]float32, 0, n*n)
	for j := range n {
		for i := range n {
			cm, _ := p.At(x0+i, z0+j)
			h = append(h, float32(float64(cm)/100))
		}
	}
	return physics.Ground{Origin: mgl32.Vec3{float32(x0), 0, float32(z0)}, Spacing: 1,
		Width: int(n), Depth: int(n), Heights: h, Layer: layer}
}
