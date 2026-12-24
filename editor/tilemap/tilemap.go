// Package tilemap is a grid of tiles painted from a tileset image: the
// map, its layers, the brush operations Studio's tile tools use and the
// slicing of a tileset into a palette.
//
// The map lies on the XY plane of the 2D view, X right and Y up, with
// cell (0, 0) at the bottom left and its corner at the entity's origin.
// Core has no tile map component yet, so a scene keeps the map as the
// opaque JSON component [Component], which the document journals, undoes
// and saves like a level manifest: one [Write] is one undo step.
package tilemap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"slices"
	"strconv"

	"github.com/trogonengine/trogon/core/contracts/assets"
)

// Component is the scene component that holds a map.
const Component = "map2d.tilemap"

// Limits a map read from a file is checked against before it allocates.
const (
	MaxSide   = 1024    // cells along X or Y
	MaxCells  = 1 << 20 // cells in one layer
	MaxLayers = 16
	MaxTile   = 1<<16 - 1 // the highest tile index
	MaxPixels = 1024      // a tile's width or height, margin or spacing in pixels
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

// Slice returns the rectangle of every tile of an image of bounds b, in
// tile order. A tile index is its position in the slice.
func (s Sheet) Slice(b image.Rectangle) []image.Rectangle {
	cols, rows := s.Grid(b.Size())
	out := make([]image.Rectangle, 0, cols*rows)
	for y := range rows {
		for x := range cols {
			at := b.Min.Add(image.Pt(s.Margin+x*(s.Tile[0]+s.Spacing), s.Margin+y*(s.Tile[1]+s.Spacing)))
			out = append(out, image.Rectangle{Min: at, Max: at.Add(image.Pt(s.Tile[0], s.Tile[1]))})
		}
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

// Layer is one grid of cells. Later layers draw over earlier ones.
type Layer struct {
	Name   string
	Hidden bool
	cells  []Tile // row by row from the bottom
}

// Map is a grid of Width by Height cells, each Cell metres square.
type Map struct {
	Width, Height int
	Cell          float32
	Sheet         Sheet
	Layers        []Layer
}

// New returns an empty map with one layer.
func New(width, height int, cell float32, sheet Sheet) (*Map, error) {
	m := &Map{Width: width, Height: height, Cell: cell, Sheet: sheet}
	if err := m.check(); err != nil {
		return nil, err
	}
	m.AddLayer("Ground")
	return m, nil
}

func (m *Map) check() error {
	switch {
	case m.Width < 1 || m.Height < 1 || m.Width > MaxSide || m.Height > MaxSide || m.Width*m.Height > MaxCells:
		return fmt.Errorf("a tile map is 1 to %d cells on a side", MaxSide)
	case !(m.Cell > 0 && m.Cell <= 64):
		return errors.New("a tile map's cell is more than 0 and at most 64 m")
	}
	return m.Sheet.check()
}

// Clone returns a deep copy of m.
func (m *Map) Clone() *Map {
	c := *m
	c.Layers = slices.Clone(m.Layers)
	for i := range c.Layers {
		c.Layers[i].cells = slices.Clone(m.Layers[i].cells)
	}
	return &c
}

// Equal reports whether two maps hold the same cells and settings.
func (m *Map) Equal(o *Map) bool {
	if m.Width != o.Width || m.Height != o.Height || m.Cell != o.Cell || m.Sheet != o.Sheet || len(m.Layers) != len(o.Layers) {
		return false
	}
	for i, l := range m.Layers {
		k := o.Layers[i]
		if l.Name != k.Name || l.Hidden != k.Hidden || !slices.Equal(l.cells, k.cells) {
			return false
		}
	}
	return true
}

// AddLayer adds an empty layer on top and returns its index, or -1 at
// MaxLayers.
func (m *Map) AddLayer(name string) int {
	if len(m.Layers) >= MaxLayers {
		return -1
	}
	cells := make([]Tile, m.Width*m.Height)
	for i := range cells {
		cells[i] = Empty
	}
	m.Layers = append(m.Layers, Layer{Name: name, cells: cells})
	return len(m.Layers) - 1
}

// RemoveLayer removes layer i. A map keeps at least one layer.
func (m *Map) RemoveLayer(i int) bool {
	if len(m.Layers) < 2 || i < 0 || i >= len(m.Layers) {
		return false
	}
	m.Layers = slices.Delete(m.Layers, i, i+1)
	return true
}

// Resize changes the map to w by h cells. Cells keep their coordinates;
// those now outside are dropped and new ones are empty.
func (m *Map) Resize(w, h int) error {
	next := Map{Width: w, Height: h, Cell: m.Cell, Sheet: m.Sheet}
	if err := next.check(); err != nil {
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
	return nil
}

// Contains reports whether p is a cell of the map.
func (m *Map) Contains(p Point) bool {
	return p.X >= 0 && p.Y >= 0 && p.X < m.Width && p.Y < m.Height
}

// At returns the tile of cell p on layer l, Empty outside the map.
func (m *Map) At(l int, p Point) Tile {
	if l < 0 || l >= len(m.Layers) || !m.Contains(p) {
		return Empty
	}
	return m.Layers[l].cells[p.Y*m.Width+p.X]
}

// Row returns the cells of row y of layer l, left to right. The caller
// must not change them.
func (m *Map) Row(l, y int) []Tile { return m.Layers[l].cells[y*m.Width : (y+1)*m.Width] }

// CellAt returns the cell under the point (x, y) of the plane, for a map
// whose bottom left corner is at origin, and whether it is in the map.
func (m *Map) CellAt(origin [2]float32, x, y float32) (Point, bool) {
	fx, fy := (x-origin[0])/m.Cell, (y-origin[1])/m.Cell
	p := Point{floor(fx), floor(fy)}
	return p, m.Contains(p)
}

func floor(v float32) int {
	i := int(v)
	if float32(i) > v {
		i--
	}
	return i
}

// Count returns how many cells of layer l hold a tile.
func (m *Map) Count(l int) int {
	n := 0
	for _, t := range m.Layers[l].cells {
		if t != Empty {
			n++
		}
	}
	return n
}

// wire is a map as its component stores it. A layer's cells are runs:
// a flat array of pairs of a count and a tile, row by row from the
// bottom, written and read without reflection since a busy map has
// hundreds of thousands of them.
type wire struct {
	Width  int         `json:"width"`
	Height int         `json:"height"`
	Cell   float32     `json:"cell"`
	Sheet  Sheet       `json:"sheet"`
	Layers []wireLayer `json:"layers"`
}

type wireLayer struct {
	Name   string          `json:"name"`
	Hidden bool            `json:"hidden,omitempty"`
	Runs   json.RawMessage `json:"runs"`
}

// Marshal returns the component's JSON.
func (m *Map) Marshal() ([]byte, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	w := wire{Width: m.Width, Height: m.Height, Cell: m.Cell, Sheet: m.Sheet, Layers: make([]wireLayer, len(m.Layers))}
	for i, l := range m.Layers {
		w.Layers[i] = wireLayer{Name: l.Name, Hidden: l.Hidden, Runs: appendRuns(nil, l.cells)}
	}
	return json.Marshal(w)
}

func appendRuns(dst []byte, cells []Tile) []byte {
	dst = append(dst, '[')
	for at := 0; at < len(cells); {
		t, n := cells[at], 1
		for at+n < len(cells) && cells[at+n] == t {
			n++
		}
		if at > 0 {
			dst = append(dst, ',')
		}
		dst = strconv.AppendInt(dst, int64(n), 10)
		dst = append(dst, ',')
		dst = strconv.AppendInt(dst, int64(t), 10)
		at += n
	}
	return append(dst, ']')
}

// readRuns expands runs into exactly size cells.
func readRuns(data []byte, size int) ([]Tile, error) {
	data = bytes.TrimSpace(data)
	if len(data) < 2 || data[0] != '[' || data[len(data)-1] != ']' {
		return nil, errors.New("runs are not an array")
	}
	cells := make([]Tile, 0, size)
	var pair [2]int
	k := 0
	for f := range bytes.SplitSeq(data[1:len(data)-1], []byte{','}) {
		v, err := strconv.Atoi(string(bytes.TrimSpace(f)))
		if err != nil {
			return nil, errors.New("runs hold a value that is not an integer")
		}
		pair[k], k = v, 1-k
		if k == 1 {
			continue
		}
		n, t := pair[0], pair[1]
		if n < 1 || n > size-len(cells) || t < int(Empty) || t > MaxTile {
			return nil, errors.New("a run is out of range")
		}
		for range n {
			cells = append(cells, Tile(t))
		}
	}
	if k != 0 || len(cells) != size {
		return nil, fmt.Errorf("runs cover %d cells, want %d", len(cells), size)
	}
	return cells, nil
}

// Unmarshal reads a map from its component's JSON, checking every limit
// before it allocates the cells.
func Unmarshal(data []byte) (*Map, error) {
	var w wire
	if err := json.Unmarshal(data, &w); err != nil {
		return nil, fmt.Errorf("tile map: %w", err)
	}
	m := &Map{Width: w.Width, Height: w.Height, Cell: w.Cell, Sheet: w.Sheet}
	if err := m.check(); err != nil {
		return nil, fmt.Errorf("tile map: %w", err)
	}
	if len(w.Layers) < 1 || len(w.Layers) > MaxLayers {
		return nil, fmt.Errorf("tile map: 1 to %d layers", MaxLayers)
	}
	for _, wl := range w.Layers {
		cells, err := readRuns(wl.Runs, m.Width*m.Height)
		if err != nil {
			return nil, fmt.Errorf("tile map: layer %q: %w", wl.Name, err)
		}
		m.Layers = append(m.Layers, Layer{Name: wl.Name, Hidden: wl.Hidden, cells: cells})
	}
	return m, nil
}
