package map2d

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strconv"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// wire is a map as its component stores it. A layer's cells are runs:
// a flat array of pairs of a count and a tile, row by row from the
// bottom, written and read without reflection since a busy map has
// hundreds of thousands of them.
type wire struct {
	Width  int         `json:"width"`
	Height int         `json:"height"`
	Cell   float32     `json:"cell"`
	Grid   string      `json:"grid,omitempty"`
	Sheet  Sheet       `json:"sheet"`
	Layers []wireLayer `json:"layers"`
	// Terrains comes last: most maps have none.
	Terrains []Terrain `json:"terrains,omitempty"`
}

type wireLayer struct {
	Name   string          `json:"name"`
	Hidden bool            `json:"hidden,omitempty"`
	Solid  bool            `json:"solid,omitempty"`
	Runs   json.RawMessage `json:"runs"`
}

// Marshal returns the component's JSON. It refuses a map that [Unmarshal]
// would not read.
func (m *Tilemap) Marshal() ([]byte, error) {
	if err := m.Check(); err != nil {
		return nil, err
	}
	w := wire{Width: m.Width, Height: m.Height, Cell: m.Cell, Grid: gridName(m.Grid), Sheet: m.Sheet, Layers: make([]wireLayer, len(m.Layers)), Terrains: m.Terrains}
	for i, l := range m.Layers {
		for _, t := range l.cells {
			if t < Empty || t > MaxTile {
				return nil, fmt.Errorf("map2d: tile map layer %q: tile %d is out of range", l.Name, t)
			}
		}
		w.Layers[i] = wireLayer{Name: l.Name, Hidden: l.Hidden, Solid: l.Solid, Runs: appendRuns(nil, l.cells)}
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
	at, end := 0, len(data)
	space := func() {
		for at < end && (data[at] == ' ' || data[at] == '\t' || data[at] == '\n' || data[at] == '\r') {
			at++
		}
	}
	// number reads an integer of at most 8 digits after an optional minus.
	number := func() (int, bool) {
		space()
		neg := at < end && data[at] == '-'
		if neg {
			at++
		}
		v, digits := 0, 0
		for ; at < end && data[at] >= '0' && data[at] <= '9'; at++ {
			if digits++; digits > 8 {
				return 0, false
			}
			v = v*10 + int(data[at]-'0')
		}
		if neg {
			v = -v
		}
		space()
		return v, digits > 0
	}
	space()
	if at == end || data[at] != '[' {
		return nil, errors.New("runs are not an array")
	}
	at++
	cells := make([]Tile, 0, size)
	space()
	if at < end && data[at] == ']' {
		at++
	} else {
		for {
			n, ok := number()
			if !ok || at == end || data[at] != ',' {
				return nil, errors.New("runs hold a value that is not an integer, or an odd number of values")
			}
			at++
			t, ok := number()
			if !ok || at == end {
				return nil, errors.New("runs hold a value that is not an integer, or an odd number of values")
			}
			if n < 1 || n > size-len(cells) || t < int(Empty) || t > MaxTile {
				return nil, errors.New("a run is out of range")
			}
			for range n {
				cells = append(cells, Tile(t))
			}
			if data[at] == ']' {
				at++
				break
			}
			if data[at] != ',' {
				return nil, errors.New("runs are not an array of integers")
			}
			at++
		}
	}
	if space(); at != end {
		return nil, errors.New("runs are not an array")
	}
	if len(cells) != size {
		return nil, fmt.Errorf("runs cover %d cells, want %d", len(cells), size)
	}
	return cells, nil
}

// Unmarshal reads a map from its component's JSON, checking every limit
// before it allocates the cells.
func Unmarshal(data []byte) (*Tilemap, error) {
	var w wire
	if err := json.Unmarshal(data, &w); err != nil {
		return nil, fmt.Errorf("map2d: tile map: %w", err)
	}
	grid, ok := gridOf(w.Grid)
	if !ok {
		return nil, fmt.Errorf("map2d: unknown grid %q", w.Grid)
	}
	m := &Tilemap{Width: w.Width, Height: w.Height, Cell: w.Cell, Grid: grid, Sheet: w.Sheet, Terrains: w.Terrains}
	if err := m.Check(); err != nil {
		return nil, err
	}
	if len(w.Layers) < 1 || len(w.Layers) > MaxLayers {
		return nil, fmt.Errorf("map2d: a tile map has 1 to %d layers", MaxLayers)
	}
	for _, wl := range w.Layers {
		cells, err := readRuns(wl.Runs, m.Width*m.Height)
		if err != nil {
			return nil, fmt.Errorf("map2d: tile map layer %q: %w", wl.Name, err)
		}
		m.Layers = append(m.Layers, Layer{Name: wl.Name, Hidden: wl.Hidden, Solid: wl.Solid, cells: cells})
	}
	return m, nil
}

// Decode reads the map of a scene component named [Component]. A scene
// keeps it opaque, in the component's Raw JSON.
func Decode(c world.SceneComponent) (*Tilemap, error) {
	if c.Name != Component || c.Raw == nil {
		return nil, fmt.Errorf("map2d: component %q is not an opaque %s", c.Name, Component)
	}
	return Unmarshal(c.Raw)
}

// Encode returns m as a scene component, canonical as a scene reads it.
func Encode(m *Tilemap) (world.SceneComponent, error) {
	data, err := m.Marshal()
	if err != nil {
		return world.SceneComponent{}, err
	}
	v := jsontext.Value(data)
	if err := v.Canonicalize(jsontext.CanonicalizeRawInts(false)); err != nil {
		return world.SceneComponent{}, fmt.Errorf("map2d: %w", err)
	}
	return world.SceneComponent{Name: Component, Raw: v}, nil
}

// Placed is a map and the scene entity that holds it.
type Placed struct {
	Entity uuid.UUID
	Map    *Tilemap
}

// Read returns the maps of a scene's entities, in the scene's entity
// order. world.Instantiate skips opaque components: a game reads the maps
// here and places each at its entity's world.global_transform.
func Read(sc *world.Scene) ([]Placed, error) {
	var out []Placed
	for _, e := range sc.Entities {
		for _, c := range e.Components {
			if c.Name != Component {
				continue
			}
			m, err := Decode(c)
			if err != nil {
				return nil, fmt.Errorf("entity %s: %w", e.ID, err)
			}
			out = append(out, Placed{Entity: e.ID, Map: m})
		}
	}
	return out, nil
}
