package replicate

import (
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

// cellKey names a cube of the grid that the entities are in, so that a player
// asks only for what is near. A cell is as wide as a player sees, so all that
// is in sight is in the player's cell or in one beside it.
type cellKey [3]int32

func (s *Server) cellAt(at mgl32.Vec3) cellKey {
	// A little wider than needed, because distances are rounded.
	width := float64(s.cfg.Radius) * hideAt * 1.001
	var k cellKey
	for i, x := range at {
		// All that is farther than this shares the last cell. A place that is
		// not a number is out of everyone's reach, in any cell.
		if n := math.Floor(float64(x) / width); n == n {
			k[i] = int32(min(max(n, -1<<30), 1<<30))
		}
	}
	return k
}

// put moves an entity to the cell where it is now.
func (s *Server) put(t *entity) {
	k := s.cellAt(t.at)
	if t.inCell && t.cell == k {
		return
	}
	s.takeOut(t)
	t.cell, t.inCell, t.slot = k, true, len(s.cells[k])
	s.cells[k] = append(s.cells[k], t)
}

func (s *Server) takeOut(t *entity) {
	if !t.inCell {
		return
	}
	in := s.cells[t.cell]
	last := in[len(in)-1]
	in[t.slot], last.slot = last, t.slot
	if in = slices.Delete(in, len(in)-1, len(in)); len(in) == 0 {
		delete(s.cells, t.cell)
	} else {
		s.cells[t.cell] = in
	}
	t.inCell = false
}

// sort puts every entity where the players look for it.
func (s *Server) sort() {
	s.shared, s.ended = s.shared[:0], s.ended[:0]
	for _, t := range s.entities {
		if t.gone {
			s.ended = append(s.ended, t)
			s.takeOut(t)
			continue
		}
		if o := t.opt.Owner; o != nil {
			if o.counted != s.sends {
				o.counted, o.own = s.sends, o.own[:0]
			}
			o.own = append(o.own, t)
		}
		switch {
		case t.opt.Always || s.cfg.Radius == 0:
			s.shared = append(s.shared, t)
			s.takeOut(t)
		case t.placed:
			s.put(t)
		default:
			s.takeOut(t)
		}
	}
}

// around calls visit for every entity that the player may have in reach, and
// for some that are a little farther. The player's own may come twice.
func (c *Client) around(visit func(*entity)) {
	s := c.server
	for _, t := range s.shared {
		visit(t)
	}
	if c.counted == s.sends {
		for _, t := range c.own {
			visit(t)
		}
	}
	if !c.seeing || len(s.cells) == 0 {
		return
	}
	at := s.cellAt(c.eye)
	for x := at[0] - 1; x <= at[0]+1; x++ {
		for y := at[1] - 1; y <= at[1]+1; y++ {
			for z := at[2] - 1; z <= at[2]+1; z++ {
				for _, t := range s.cells[cellKey{x, y, z}] {
					visit(t)
				}
			}
		}
	}
}
