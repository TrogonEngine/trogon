package map2d

import (
	"fmt"
	"math/bits"
)

// A terrain is a set of tiles that show the same ground, one for each way
// its edges can run. Paint any of them, then let [Tilemap.FitTerrain] choose
// the tile that joins the neighbours.

const (
	MaxTerrains  = 16
	TerrainTiles = 20
	maxTerrain   = 64 // bytes of a name
)

// The sides on which a cell joins its own terrain. Their sum is the index
// of the tile in [Terrain.Tiles].
const (
	JoinUp = 1 << iota
	JoinRight
	JoinDown
	JoinLeft

	joinAll = JoinUp | JoinRight | JoinDown | JoinLeft
)

// The tiles of cells joined on all four sides, except at one corner.
const (
	InnerUpRight = 16 + iota
	InnerDownRight
	InnerDownLeft
	InnerUpLeft
)

// Terrain names its tiles by shape: 0 to 15 by the sides that join, then the
// four inner corners. A shape without a tile is Empty, and the closest one
// stands in for it. A tile belongs to the first terrain that has it.
type Terrain struct {
	Name  string             `json:"name"`
	Tiles [TerrainTiles]Tile `json:"tiles"`
}

// NewTerrain returns a terrain without tiles.
func NewTerrain(name string) Terrain {
	t := Terrain{Name: name}
	for i := range t.Tiles {
		t.Tiles[i] = Empty
	}
	return t
}

// Brush is the tile to paint the terrain with before it is fitted, or Empty
// for a terrain without tiles.
func (t *Terrain) Brush() Tile { return t.shape(joinAll) }

// Has reports whether tile belongs to the terrain.
func (t *Terrain) Has(tile Tile) bool {
	if tile == Empty {
		return false
	}
	for _, k := range t.Tiles {
		if k == tile {
			return true
		}
	}
	return false
}

func (t *Terrain) shape(joins int) Tile {
	if t.Tiles[joins] != Empty {
		return t.Tiles[joins]
	}
	best, apart := Empty, 5
	for i, k := range t.Tiles[:joinAll+1] {
		if n := bits.OnesCount(uint(i ^ joins)); k != Empty && n < apart {
			best, apart = k, n
		}
	}
	for _, k := range t.Tiles[joinAll+1:] {
		if best == Empty {
			best = k
		}
	}
	return best
}

func (t *Terrain) check() error {
	if t.Name == "" || len(t.Name) > maxTerrain {
		return fmt.Errorf("map2d: the name of a terrain has 1 to %d bytes", maxTerrain)
	}
	for _, k := range t.Tiles {
		if k < Empty || k > MaxTile {
			return fmt.Errorf("map2d: terrain %q has a tile out of range", t.Name)
		}
	}
	return nil
}

// TerrainOf returns the index of the terrain that tile belongs to, or -1.
func (m *Tilemap) TerrainOf(tile Tile) int {
	for i := range m.Terrains {
		if m.Terrains[i].Has(tile) {
			return i
		}
	}
	return -1
}

// Around returns cell p and the eight cells around it: the ones to fit after
// a change of p.
func Around(p Point) [9]Point {
	var out [9]Point
	for i := range out {
		out[i] = Point{p.X + i%3 - 1, p.Y + i/3 - 1}
	}
	return out
}

// FitTerrain gives each of the cells on layer l that holds a terrain the tile
// that joins its neighbours, and returns how many changed. The terrain goes
// on past the edge of the map. Other cells stay as they are, and so does a
// hexagonal map: a terrain has tiles for four neighbours.
func (m *Tilemap) FitTerrain(l int, cells ...Point) int {
	if l < 0 || l >= len(m.Layers) || m.Grid == Hexagonal {
		return 0
	}
	high := Empty
	for _, t := range m.Terrains {
		for _, k := range t.Tiles {
			high = max(high, k)
		}
	}
	// terrain[k] is the number of the terrain of tile k, from 1.
	terrain := make([]uint8, high+1)
	for i := len(m.Terrains) - 1; i >= 0; i-- {
		for _, k := range m.Terrains[i].Tiles {
			if k != Empty {
				terrain[k] = uint8(i + 1)
			}
		}
	}
	of := func(k Tile) uint8 {
		if k < 0 || k > high {
			return 0
		}
		return terrain[k]
	}
	n := 0
	for _, p := range cells {
		own := of(m.At(l, p))
		if own == 0 {
			continue
		}
		joins := func(dx, dy int) bool {
			q := Point{p.X + dx, p.Y + dy}
			return !m.Contains(q) || of(m.At(l, q)) == own
		}
		mask := 0
		for i, d := range [4][2]int{{0, 1}, {1, 0}, {0, -1}, {-1, 0}} {
			if joins(d[0], d[1]) {
				mask |= 1 << i
			}
		}
		t := &m.Terrains[own-1]
		tile := t.shape(mask)
		if mask == joinAll {
			for i, d := range [4][2]int{{1, 1}, {1, -1}, {-1, -1}, {-1, 1}} {
				if k := t.Tiles[InnerUpRight+i]; k != Empty && !joins(d[0], d[1]) {
					tile = k
					break
				}
			}
		}
		n += m.Set(l, p, tile)
	}
	return n
}
