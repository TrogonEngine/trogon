// Package map2d is the 2D tile map: a grid of tiles painted from a tileset
// image, in layers, as Studio paints it, the 2D scene draws it and 2D
// physics collides with it.
//
// The map lies on the XY plane, X right and Y up, with its bottom left corner
// at the entity's origin. Cells are squares, diamonds or hexagons (see
// [Grid]); in a square map cell (0, 0) is at that corner. A scene stores it as
// the component named [Component]: JSON in the form [Tilemap.Marshal]
// writes, kept by the scene as an opaque component (see [Decode] and
// [Encode]). It is not a schema component: a busy map holds hundreds of
// thousands of cells, more than a schema array holds, and a painted map
// changes too often to intern its cells.
//
// # Solid tiles
//
// A layer marked Solid collides: every cell of it that holds a tile is
// solid, whatever the tile. Paint walls and floors on a solid layer and
// decoration on the others.
//
// # Terrains
//
// A [Terrain] knows which tile to use for each edge and corner of a kind of
// ground. Studio fits them while it paints. A game that changes the map calls
// [Tilemap.FitTerrain] itself.
//
// # Changes
//
// [Tilemap.Rev] tells a renderer or a physics space that keeps something
// built from a map when to build it again. Every method that changes a map
// moves it on; whoever changes an exported field calls [Tilemap.Touch].
package map2d

import (
	"errors"
	"fmt"
	"image"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Component is the name of the scene component that holds a map.
const Component = "map2d.tilemap"

// Limits a map read from a file is checked against before it allocates.
const (
	MaxSide   = 1024    // cells along X or Y
	MaxCells  = 1 << 20 // cells in one layer
	MaxLayers = 16
	MaxTile   = 1<<24 - 1 // the highest tile index: a tileset of 4096 by 4096 tiles
	MaxPixels = 1024      // a tile's width or height, margin or spacing in pixels
	MaxCell   = 64        // a cell's side in metres
)

// Tile is the index of a tile in the tileset, left to right and top to
// bottom, or Empty.
type Tile int32

// Empty is a cell without a tile.
const Empty Tile = -1

// Point is a cell: X counts columns from the left, Y rows from the bottom.
type Point struct{ X, Y int }

// Sheet slices a tileset image into tiles of Tile pixels, with Margin
// pixels around the whole grid and Spacing pixels between tiles.
type Sheet struct {
	Texture assets.GUID `json:"texture,omitzero"`
	Tile    [2]int      `json:"tile"`
	Margin  int         `json:"margin,omitempty"`
	Spacing int         `json:"spacing,omitempty"`
}

// Grid returns how many columns and rows of tiles an image of size holds.
func (s Sheet) Grid(size image.Point) (cols, rows int) {
	if s.Tile[0] <= 0 || s.Tile[1] <= 0 || s.Margin < 0 || s.Spacing < 0 {
		return 0, 0
	}
	fit := func(n, tile int) int { return max(0, (n-2*s.Margin+s.Spacing)/(tile+s.Spacing)) }
	return fit(size.X, s.Tile[0]), fit(size.Y, s.Tile[1])
}

// Rect returns the pixels of tile t in an image of size, Y down from the
// image's top, and whether the image holds that tile.
func (s Sheet) Rect(t Tile, size image.Point) (image.Rectangle, bool) {
	cols, rows := s.Grid(size)
	if t < 0 || int(t) >= cols*rows {
		return image.Rectangle{}, false
	}
	x, y := int(t)%cols, int(t)/cols
	at := image.Pt(s.Margin+x*(s.Tile[0]+s.Spacing), s.Margin+y*(s.Tile[1]+s.Spacing))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(s.Tile[0], s.Tile[1]))}, true
}

// Slice returns the rectangle of every tile of an image of bounds b, in
// tile order. A tile index is its position in the slice.
func (s Sheet) Slice(b image.Rectangle) []image.Rectangle {
	cols, rows := s.Grid(b.Size())
	out := make([]image.Rectangle, 0, cols*rows)
	for t := range cols * rows {
		r, _ := s.Rect(Tile(t), b.Size())
		out = append(out, r.Add(b.Min))
	}
	return out
}

func (s Sheet) check() error {
	for _, v := range []int{s.Tile[0], s.Tile[1], s.Margin, s.Spacing} {
		if v < 0 || v > MaxPixels {
			return fmt.Errorf("tileset sizes must be 0 to %d pixels", MaxPixels)
		}
	}
	return nil
}

// Layer is one grid of cells. Later layers draw over earlier ones. A
// hidden layer is neither drawn nor, when solid, collided with.
type Layer struct {
	Name   string
	Hidden bool
	Solid  bool   // its tiles collide
	cells  []Tile // row by row from the bottom
}

// Tilemap is a grid of Width by Height cells, each Cell metres wide. Change the size with [Tilemap.Resize] and the layers with their methods.
type Tilemap struct {
	Width, Height int
	Cell          float32
	Grid          Grid // the shape of the cells
	Sheet         Sheet
	Layers        []Layer
	Terrains      []Terrain // see [Tilemap.FitTerrain]

	rev uint64
}

// New returns an empty map with one layer.
func New(width, height int, cell float32, sheet Sheet) (*Tilemap, error) {
	m := &Tilemap{Width: width, Height: height, Cell: cell, Sheet: sheet}
	if err := m.Check(); err != nil {
		return nil, err
	}
	m.AddLayer("Ground")
	return m, nil
}

// Check reports whether the map's size, cell and tileset are within the
// limits, and its layers hold its cells.
func (m *Tilemap) Check() error {
	switch {
	case m.Width < 1 || m.Height < 1 || m.Width > MaxSide || m.Height > MaxSide || m.Width*m.Height > MaxCells:
		return fmt.Errorf("map2d: a tile map is 1 to %d cells on a side", MaxSide)
	case !(m.Cell > 0 && m.Cell <= MaxCell):
		return fmt.Errorf("map2d: a tile map's cell is more than 0 and at most %d m", MaxCell)
	case m.Grid >= grids:
		return errors.New("map2d: unknown grid")
	case len(m.Layers) > MaxLayers:
		return fmt.Errorf("map2d: a tile map has at most %d layers", MaxLayers)
	case len(m.Terrains) > MaxTerrains:
		return fmt.Errorf("map2d: a tile map has at most %d terrains", MaxTerrains)
	}
	for i := range m.Terrains {
		if err := m.Terrains[i].check(); err != nil {
			return err
		}
	}
	for _, l := range m.Layers {
		if len(l.cells) != m.Width*m.Height {
			return errors.New("map2d: a layer does not match the map's size")
		}
	}
	if err := m.Sheet.check(); err != nil {
		return fmt.Errorf("map2d: %w", err)
	}
	return nil
}

// Rev is the map's revision: it moves on at every change made through the
// map's methods, and at [Tilemap.Touch]. A copy from [Tilemap.Clone]
// starts at its source's revision.
func (m *Tilemap) Rev() uint64 { return m.rev }

// Touch moves the revision on, after a change to an exported field.
func (m *Tilemap) Touch() { m.rev++ }

// Clone returns a deep copy of m.
func (m *Tilemap) Clone() *Tilemap {
	c := *m
	c.Layers = slices.Clone(m.Layers)
	c.Terrains = slices.Clone(m.Terrains)
	for i := range c.Layers {
		c.Layers[i].cells = slices.Clone(m.Layers[i].cells)
	}
	return &c
}

// Equal reports whether two maps hold the same cells and settings. The
// revision is not compared.
func (m *Tilemap) Equal(o *Tilemap) bool {
	if m.Width != o.Width || m.Height != o.Height || m.Cell != o.Cell || m.Grid != o.Grid || m.Sheet != o.Sheet || len(m.Layers) != len(o.Layers) || !slices.Equal(m.Terrains, o.Terrains) {
		return false
	}
	for i, l := range m.Layers {
		k := o.Layers[i]
		if l.Name != k.Name || l.Hidden != k.Hidden || l.Solid != k.Solid || !slices.Equal(l.cells, k.cells) {
			return false
		}
	}
	return true
}

// AddLayer adds an empty layer on top and returns its index, or -1 at
// MaxLayers.
func (m *Tilemap) AddLayer(name string) int {
	if len(m.Layers) >= MaxLayers {
		return -1
	}
	cells := make([]Tile, m.Width*m.Height)
	for i := range cells {
		cells[i] = Empty
	}
	m.Layers = append(m.Layers, Layer{Name: name, cells: cells})
	m.rev++
	return len(m.Layers) - 1
}

// RemoveLayer removes layer i. A map keeps at least one layer.
func (m *Tilemap) RemoveLayer(i int) bool {
	if len(m.Layers) < 2 || i < 0 || i >= len(m.Layers) {
		return false
	}
	m.Layers = slices.Delete(m.Layers, i, i+1)
	m.rev++
	return true
}

// Resize changes the map to w by h cells. Cells keep their coordinates;
// those now outside are dropped and new ones are empty.
func (m *Tilemap) Resize(w, h int) error {
	next := Tilemap{Width: w, Height: h, Cell: m.Cell, Grid: m.Grid, Sheet: m.Sheet}
	if err := next.Check(); err != nil {
		return err
	}
	for i := range m.Layers {
		l := &m.Layers[i]
		cells := make([]Tile, w*h)
		for y := range h {
			row := cells[y*w : (y+1)*w]
			for x := range row {
				row[x] = Empty
			}
			if y < m.Height {
				copy(row, l.cells[y*m.Width:y*m.Width+min(w, m.Width)])
			}
		}
		l.cells = cells
	}
	m.Width, m.Height = w, h
	m.rev++
	return nil
}

// Contains reports whether p is a cell of the map.
func (m *Tilemap) Contains(p Point) bool {
	return p.X >= 0 && p.Y >= 0 && p.X < m.Width && p.Y < m.Height
}

// At returns the tile of cell p on layer l, Empty outside the map.
func (m *Tilemap) At(l int, p Point) Tile {
	if l < 0 || l >= len(m.Layers) || !m.Contains(p) {
		return Empty
	}
	return m.Layers[l].cells[p.Y*m.Width+p.X]
}

// Set puts tile t in cell p of layer l and returns how many cells changed:
// 0 outside the map or where t already is, else 1. A map with a tile that is
// neither Empty nor 0 to MaxTile cannot be written.
func (m *Tilemap) Set(l int, p Point, t Tile) int {
	if l < 0 || l >= len(m.Layers) || !m.Contains(p) {
		return 0
	}
	c := &m.Layers[l].cells[p.Y*m.Width+p.X]
	if *c == t {
		return 0
	}
	*c = t
	m.rev++
	return 1
}

// Row returns the cells of row y of layer l, left to right. The caller
// must not change them.
func (m *Tilemap) Row(l, y int) []Tile { return m.Layers[l].cells[y*m.Width : (y+1)*m.Width] }

// Edit returns the cells of layer l, row by row from the bottom, for the
// caller to change in place, and moves the revision on. Changes made
// through the slice count as made at the call: call Edit again for later
// ones.
func (m *Tilemap) Edit(l int) []Tile {
	m.rev++
	return m.Layers[l].cells
}

func floor(v float32) int {
	i := int(v)
	if float32(i) > v {
		i--
	}
	return i
}

// Count returns how many cells of layer l hold a tile.
func (m *Tilemap) Count(l int) int {
	n := 0
	for _, t := range m.Layers[l].cells {
		if t != Empty {
			n++
		}
	}
	return n
}

// Solid returns, in dst grown to Width*Height, whether each cell is
// solid, row by row from the bottom: whether a shown solid layer holds a
// tile there.
func (m *Tilemap) Solid(dst []bool) []bool {
	n := m.Width * m.Height
	dst = slices.Grow(dst[:0], n)[:n]
	clear(dst)
	for _, l := range m.Layers {
		if !l.Solid || l.Hidden {
			continue
		}
		for i, t := range l.cells {
			if t != Empty {
				dst[i] = true
			}
		}
	}
	return dst
}
