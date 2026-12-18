package land

import (
	"context"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core/contracts/physics"
	"github.com/trogonengine/procedural"
	"github.com/trogonengine/worlds"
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

	have   []uuid.UUID
	window *worlds.Window // on land; nil until a ground is made
}

// Update adds the missing grounds of l and removes every other ground a
// terrain put in sp; a nil l has none. Afterwards sp has exactly the grounds
// l and a name, whatever it had before. It allocates nothing when sp has
// them already and the foci are where they were.
func (g *Grounds) Update(sp physics.Space, l *Land, a Around, workers int) error {
	g.want(l, a)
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
	for _, id := range g.have {
		if _, ok := slices.BinarySearchFunc(g.ids, id, compareIDs); !ok {
			sp.RemoveGround(id)
		}
	}
	if l == nil {
		g.window = nil
		return nil
	}
	if g.window == nil {
		w, err := l.Window()
		if err != nil {
			return err
		}
		g.window = w
	}
	if _, err := g.window.Move(context.Background(), g.cells, workers); err != nil {
		return err
	}
	for _, c := range g.cells {
		id := groundTag.id(a.Terrain, l, a.Layer, c.X, c.Z)
		if _, ok := slices.BinarySearchFunc(g.have, id, compareIDs); ok {
			continue
		}
		p, _ := g.window.Patch(c)
		if err := sp.SetGround(id, ground(p, c, l.Spec.Size, a.Layer)); err != nil {
			return err
		}
	}
	return nil
}

// want works out ids and cells.
func (g *Grounds) want(l *Land, a Around) {
	if l == g.land && a.Terrain == g.around.Terrain && a.Layer == g.around.Layer && a.Radius == g.around.Radius && slices.Equal(a.Foci, g.around.Foci) {
		return
	}
	if l != g.land {
		g.window = nil
	}
	foci := append(g.around.Foci[:0], a.Foci...)
	g.land, g.around = l, a
	g.around.Foci = foci
	g.cells, g.ids = g.cells[:0], g.ids[:0]
	if l == nil || a.Radius < 0 {
		return
	}
	for _, f := range foci {
		for z := f.Z - a.Radius; z <= f.Z+a.Radius; z++ {
			for x := f.X - a.Radius; x <= f.X+a.Radius; x++ {
				g.cells = append(g.cells, procedural.Cell{X: x, Z: z})
			}
		}
	}
	g.cells = SortCells(g.cells)
	for _, c := range g.cells {
		g.ids = append(g.ids, groundTag.id(a.Terrain, l, a.Layer, c.X, c.Z))
	}
	slices.SortFunc(g.ids, compareIDs)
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
