package flat

import (
	"fmt"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/map2d"
)

// TileRect is a rectangle of cells of a tile map: its bottom left cell and
// its size in cells.
type TileRect struct{ X, Y, W, H int }

// MergeTiles appends to dst rectangles that cover exactly the true cells of
// a w by h grid, row by row from the bottom, without overlap. It merges
// greedily: from the lowest, leftmost cell not yet covered, the longest run
// along the row, grown up while the whole run above is free. It takes the
// cells it covers out of solid. The rectangles come in the order of their
// bottom left cells, by row then column.
func MergeTiles(dst []TileRect, solid []bool, w, h int) []TileRect {
	for y := range h {
		row := solid[y*w : (y+1)*w]
		for x := 0; x < w; x++ {
			if !row[x] {
				continue
			}
			x1 := x + 1
			for x1 < w && row[x1] {
				x1++
			}
			y1 := y + 1
			for y1 < h && filled(solid[y1*w+x:y1*w+x1]) {
				y1++
			}
			for k := y; k < y1; k++ {
				for i := k*w + x; i < k*w+x1; i++ {
					solid[i] = false
				}
			}
			dst = append(dst, TileRect{x, y, x1 - x, y1 - y})
			x = x1
		}
	}
	return dst
}

func filled(cells []bool) bool {
	for _, c := range cells {
		if !c {
			return false
		}
	}
	return true
}

// Tiles keeps the static colliders of a tile map in a [Space]: one box per
// rectangle of [MergeTiles] over the map's solid cells (see
// [map2d.Tilemap.Solid]), so a 512 by 512 map of ground is a few boxes and
// not 262,144. [Tiles.Sync] builds them and builds them again when the map
// changes, adding and removing only the boxes that differ.
//
// A box's ID is derived from the Tiles' ID and the rectangle, so the same
// map gives the same colliders whatever it was before: a space that
// followed every edit and one built from the final map step alike.
type Tiles struct {
	// ID names the map, as its entity's ID does; the boxes' IDs derive
	// from it. Keep it unique among the maps of a space.
	ID uuid.UUID
	// Collider is what each box is besides its shape, position and ID:
	// its layers, and whether it is one-way. Its Motion and Trigger are
	// ignored: tiles are static and solid. A zero Layer means 1.
	Collider Collider

	built  []TileRect // sorted by bottom left cell, row first
	of     *map2d.Tilemap
	rev    uint64
	origin mgl32.Vec2
	cell   float32
	made   Collider

	solid     []bool
	next, add []TileRect
}

// Len returns how many boxes the map is now.
func (t *Tiles) Len() int { return len(t.built) }

// Rects returns the map's rectangles, by bottom left cell. The caller must
// not change them.
func (t *Tiles) Rects() []TileRect { return t.built }

// Sync makes s hold the colliders of m with its bottom left corner at
// origin, and reports whether it changed them. It does nothing while m is
// the map of the last Sync at the same revision, origin and Collider. A
// nil m removes them. On an error, from a box the space refuses, it holds
// none of the map's boxes.
func (t *Tiles) Sync(s *Space, m *map2d.Tilemap, origin mgl32.Vec2) (bool, error) {
	c := t.template()
	if m == nil {
		n := len(t.built)
		t.Remove(s)
		return n > 0, nil
	}
	if m == t.of && m.Rev() == t.rev && origin == t.origin && m.Cell == t.cell && c == t.made {
		return false, nil
	}
	if err := m.Check(); err != nil {
		return false, err
	}
	changed := false
	if origin != t.origin || m.Cell != t.cell || c != t.made {
		// Every box moves or changes: start again.
		changed = len(t.built) > 0
		t.Remove(s)
	}
	t.solid = m.Solid(t.solid)
	t.next = MergeTiles(t.next[:0], t.solid, m.Width, m.Height)
	t.of, t.rev, t.origin, t.cell, t.made = m, m.Rev(), origin, m.Cell, c

	// Both lists are sorted and keyed by their bottom left cells: remove
	// the old boxes that are not new, then add the new ones that were not
	// there. Unchanged boxes keep their IDs.
	t.add = t.add[:0]
	j := 0
	for _, r := range t.built {
		for j < len(t.next) && compareRect(t.next[j], r) < 0 {
			t.add = append(t.add, t.next[j])
			j++
		}
		if j < len(t.next) && t.next[j] == r {
			j++
			continue
		}
		s.Remove(t.boxID(r))
		changed = true
	}
	t.add = append(t.add, t.next[j:]...)
	for k, r := range t.add {
		box := c
		box.ID = t.boxID(r)
		half := mgl32.Vec2{float32(r.W) * m.Cell / 2, float32(r.H) * m.Cell / 2}
		box.Shape = Box(half)
		box.Position = mgl32.Vec2{origin[0] + float32(float32(r.X)*m.Cell) + half[0], origin[1] + float32(float32(r.Y)*m.Cell) + half[1]}
		if err := s.Add(box); err != nil {
			// Take out what is there: the new boxes before this one and
			// the old ones that stayed.
			a := 0
			for _, q := range t.next {
				if a < len(t.add) && t.add[a] == q {
					if a++; a > k {
						continue
					}
				}
				s.Remove(t.boxID(q))
			}
			t.built, t.of = t.built[:0], nil
			return true, fmt.Errorf("flat: tile map %s: %w", t.ID, err)
		}
		changed = true
	}
	t.built, t.next = t.next, t.built[:0]
	return changed, nil
}

// Remove takes the map's colliders out of s.
func (t *Tiles) Remove(s *Space) {
	for _, r := range t.built {
		s.Remove(t.boxID(r))
	}
	t.built, t.of = t.built[:0], nil
}

// Clone returns a copy that follows the colliders of a clone of the
// space, as [Space.Clone] does.
func (t *Tiles) Clone() *Tiles {
	c := *t
	c.built = slices.Clone(t.built)
	c.solid, c.next, c.add = nil, nil, nil
	return &c
}

func (t *Tiles) template() Collider {
	c := t.Collider
	c.ID, c.Shape, c.Position, c.Rotation, c.Motion, c.Trigger = uuid.UUID{}, Shape{}, mgl32.Vec2{}, 0, Static, false
	if c.Layer == 0 {
		c.Layer = 1
	}
	return c
}

func compareRect(a, b TileRect) int {
	if a.Y != b.Y {
		return a.Y - b.Y
	}
	return a.X - b.X
}

// boxID derives the ID of rectangle r: a bijection of the rectangle mixed
// into each half of the map's ID, so two rectangles of a map never share
// one.
func (t *Tiles) boxID(r TileRect) uuid.UUID {
	key := uint64(r.X) | uint64(r.Y)<<16 | uint64(r.W)<<32 | uint64(r.H)<<48
	var out uuid.UUID
	for half := range 2 {
		var v uint64
		for i := range 8 {
			v = v<<8 | uint64(t.ID[half*8+i])
		}
		v = mix(v ^ key ^ uint64(half)*0x9e3779b97f4a7c15)
		for i := range 8 {
			out[half*8+i] = byte(v >> (56 - 8*i))
		}
	}
	return out
}

// mix is splitmix64's finaliser, a bijection.
func mix(z uint64) uint64 {
	z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
	z = (z ^ z>>27) * 0x94d049bb133111eb
	return z ^ z>>31
}
