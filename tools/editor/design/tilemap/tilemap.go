// Package tilemap adds what Studio's tile tools need to the engine's tile map,
// [map2d.Tilemap]: the brush operations and the edits of a document.
//
// The document journals, undoes and saves a map as one opaque component: one
// [Write] is one undo step.
package tilemap

import (
	"github.com/trogonengine/trogon/foundation/core/contracts/map2d"
)

const (
	Component = map2d.Component
	MaxSide   = map2d.MaxSide
	MaxLayers = map2d.MaxLayers
	MaxTile   = map2d.MaxTile
	Empty     = map2d.Empty
)

type (
	Tile    = map2d.Tile
	Point   = map2d.Point
	Sheet   = map2d.Sheet
	Layer   = map2d.Layer
	Terrain = map2d.Terrain
)

// Map is a tile map with brushes.
type Map struct{ map2d.Tilemap }

// New returns an empty map with one layer.
func New(width, height int, cell float32, sheet Sheet) (*Map, error) {
	return wrap(map2d.New(width, height, cell, sheet))
}

// Unmarshal reads a map from its component's JSON.
func Unmarshal(data []byte) (*Map, error) { return wrap(map2d.Unmarshal(data)) }

func wrap(m *map2d.Tilemap, err error) (*Map, error) {
	if err != nil {
		return nil, err
	}
	return &Map{*m}, nil
}

// Clone returns a deep copy of m.
func (m *Map) Clone() *Map { return &Map{*m.Tilemap.Clone()} }

// Equal reports whether two maps hold the same cells and settings.
func (m *Map) Equal(o *Map) bool { return m.Tilemap.Equal(&o.Tilemap) }
