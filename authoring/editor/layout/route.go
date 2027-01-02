package layout

import (
	"bytes"
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// The route's movement: one axis at a time at Speed, 60 ticks a second.
const (
	Speed       = 4 // m/s
	TickSeconds = float32(1) / 60
	eps         = 1e-4
)

// Move holds a direction on the layout's plane for a number of ticks.
type Move struct {
	Ticks  int
	DX, DZ int8
}

// Script is a route as input: the moves from room centre to room centre
// along the solver's walk. It is the same for both projections.
type Script []Move

// ScriptFor scripts the walk route through rooms size metres apart.
func ScriptFor(route []Cell, size int32) Script {
	var s Script
	ticks := int(size) * 60 / Speed
	for i := 1; i < len(route); i++ {
		a, b := route[i-1], route[i]
		s = append(s, Move{Ticks: ticks, DX: int8(b.X - a.X), DZ: int8(b.Z - a.Z)})
	}
	return s
}

// Len is the script's length in ticks.
func (s Script) Len() uint64 {
	var n uint64
	for _, m := range s {
		n += uint64(m.Ticks)
	}
	return n
}

// At returns the move of tick (from 1), or none past the end.
func (s Script) At(tick uint64) Move {
	for _, m := range s {
		if tick <= uint64(m.Ticks) {
			return m
		}
		tick -= uint64(m.Ticks)
	}
	return Move{}
}

// Checkpoints lists the logical checkpoints a walk passes, in order: each
// room it enters ("room X,Z"), each key it picks up there ("key K") and
// finally "objective". A projection's run records the same list.
func (l *Layout) Checkpoints(route []Cell) []string {
	var out []string
	held := map[int]bool{}
	for i, c := range route {
		out = append(out, roomName(c))
		if i == len(route)-1 && c == l.Objective {
			return append(out, "objective")
		}
		for k, at := range l.Keys {
			if at == c && !held[k] {
				held[k] = true
				out = append(out, fmt.Sprintf("key %d", k))
			}
		}
	}
	return out
}

func roomName(c Cell) string { return fmt.Sprintf("room %d,%d", c.X, c.Z) }

// Result is what a run did.
type Result struct {
	Projection  Projection
	Checkpoints []string
	Reached     bool   // the player touched the objective
	Ticks       uint64 // ticks run
	Done        bool
	X, Z        float32 // the player's centre on the layout's plane
}

func (r Result) String() string {
	end := fmt.Sprintf("tick %d", r.Ticks)
	switch {
	case r.Reached:
		end = fmt.Sprintf("objective at tick %d", r.Ticks)
	case r.Done:
		end = fmt.Sprintf("stopped at %.2f, %.2f, tick %d", r.X, r.Z, r.Ticks)
	}
	return fmt.Sprintf("%s    /    %d checkpoints    /    %s", r.Projection, len(r.Checkpoints), end)
}

// Run walks a script through one projection of a layout. Its Step is a
// project.Step for a Play copy: each tick it reads the projection's
// pieces from the copy, so edits made in Play count, sweeps the player's
// box against walls and closed gates, and moves the player's
// world.transform. Picking up key K opens every gate K. Pieces are found
// by ID, so a room's role in the layout does not depend on its names.
type Run struct {
	proj   Projection
	script Script
	pieces []Piece // the projection's, by ID
	player uuid.UUID
	keys   map[int]bool
	room   Cell
	inRoom bool
	res    Result
}

// NewRun returns a run of the layout's route through projection p of
// the layout whose host is host.
func NewRun(l *Layout, host uuid.UUID, p Projection) (*Run, error) {
	route, err := l.Route()
	if err != nil {
		return nil, err
	}
	r := &Run{proj: p, script: ScriptFor(route, l.Config.RoomSize), keys: map[int]bool{}, res: Result{Projection: p}}
	for _, pc := range l.Pieces(host) {
		if pc.Projection != p {
			continue
		}
		if pc.Role == Player {
			r.player = pc.ID
		}
		r.pieces = append(r.pieces, pc)
	}
	slices.SortFunc(r.pieces, func(a, b Piece) int { return bytes.Compare(a.ID[:], b.ID[:]) })
	return r, nil
}

// Done reports whether the run ended: at the objective or out of input.
func (r *Run) Done() bool { return r.res.Done }

// Result returns the run so far.
func (r *Run) Result() Result {
	res := r.res
	res.Checkpoints = slices.Clone(res.Checkpoints)
	return res
}

// box is a rectangle on the layout's plane: X, then Z (2D: Y).
type box struct{ lo, hi [2]float32 }

func (b box) overlaps(o box) bool {
	return b.lo[0] < o.hi[0]-eps && b.hi[0] > o.lo[0]+eps && b.lo[1] < o.hi[1]-eps && b.hi[1] > o.lo[1]+eps
}

func (b box) contains(x, z float32) bool {
	return x >= b.lo[0] && x < b.hi[0] && z >= b.lo[1] && z < b.hi[1]
}

// bounds is an entity's rectangle on the plane: in 2D the map2d box, in
// 3D the collider or character footprint on XZ.
func (r *Run) bounds(st world.Store, e world.Entity) box {
	if r.proj == Flat {
		b, _ := map2d.Bounds(st, e)
		return box{[2]float32{b.MinX, b.MinY}, [2]float32{b.MaxX, b.MaxY}}
	}
	g, _ := world.WorldTransform(st, e)
	p, s := g.Position, g.Scale
	if c, ok := st.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody); ok {
		return box{[2]float32{p[0] - c.Radius*abs(s[0]), p[2] - c.Radius*abs(s[2])}, [2]float32{p[0] + c.Radius*abs(s[0]), p[2] + c.Radius*abs(s[2])}}
	}
	if c, ok := st.Get(e, physics.ColliderComponentID).(*physics.Collider); ok {
		cx, cz := p[0]+c.Center[0]*s[0], p[2]+c.Center[2]*s[2]
		hx, hz := c.HalfExtents[0]*abs(s[0]), c.HalfExtents[2]*abs(s[2])
		return box{[2]float32{cx - hx, cz - hz}, [2]float32{cx + hx, cz + hz}}
	}
	return box{[2]float32{p[0], p[2]}, [2]float32{p[0], p[2]}}
}

func abs(v float32) float32 { return max(v, -v) }

// Step runs one tick on the running copy st. Once the run ends it
// changes nothing.
func (r *Run) Step(st world.Store, tick uint64) error {
	if r.res.Done {
		return nil
	}
	st.Propagate()
	pe, ok := st.Lookup(r.player)
	view := r.proj.View()
	if !ok || !view.Includes(st, pe) {
		return fmt.Errorf("the %s layout has no player", r.proj)
	}
	body := r.bounds(st, pe)
	var solids []box
	type trigger struct {
		piece Piece
		b     box
	}
	var triggers []trigger
	for _, pc := range r.pieces {
		e, ok := st.Lookup(pc.ID)
		if !ok || !view.Includes(st, e) {
			continue
		}
		switch pc.Role {
		case Wall:
			solids = append(solids, r.bounds(st, e))
		case Gate:
			if !r.keys[pc.N] {
				solids = append(solids, r.bounds(st, e))
			}
		case Room, Key, Objective:
			triggers = append(triggers, trigger{pc, r.bounds(st, e)})
		}
	}
	m := r.script.At(tick)
	step := float32(Speed * TickSeconds)
	var moved [2]float32
	for axis, d := range []int8{m.DX, m.DZ} {
		if d != 0 {
			moved[axis] = sweep(body, axis, float32(d)*step, solids)
			body.lo[axis] += moved[axis]
			body.hi[axis] += moved[axis]
		}
	}
	if tr, ok := st.Get(pe, world.TransformComponentID).(*world.Transform); ok && moved != [2]float32{} {
		tr.Position[0] += moved[0]
		tr.Position[[...]int{Flat: 1, Space: 2}[r.proj]] += moved[1]
		st.Touch()
	}
	x, z := (body.lo[0]+body.hi[0])/2, (body.lo[1]+body.hi[1])/2
	r.res.Ticks, r.res.X, r.res.Z = tick, x, z
	// Rooms first, then keys by number, then the objective.
	slices.SortStableFunc(triggers, func(a, b trigger) int {
		return int(a.piece.Role) - int(b.piece.Role)
	})
	for _, t := range triggers {
		switch t.piece.Role {
		case Room:
			if t.b.contains(x, z) && (!r.inRoom || r.room != t.piece.Room) {
				r.room, r.inRoom = t.piece.Room, true
				r.res.Checkpoints = append(r.res.Checkpoints, roomName(t.piece.Room))
			}
		case Key:
			if t.b.overlaps(body) && !r.keys[t.piece.N] && !r.res.Reached {
				r.keys[t.piece.N] = true
				r.res.Checkpoints = append(r.res.Checkpoints, fmt.Sprintf("key %d", t.piece.N))
			}
		case Objective:
			if t.b.overlaps(body) && !r.res.Reached {
				r.res.Reached, r.res.Done = true, true
				r.res.Checkpoints = append(r.res.Checkpoints, "objective")
			}
		}
	}
	if tick >= r.script.Len() {
		r.res.Done = true
	}
	return nil
}

// sweep moves body by d along axis and stops it at the first solid.
func sweep(body box, axis int, d float32, solids []box) float32 {
	o := 1 - axis
	for _, s := range solids {
		if s.lo[o] >= body.hi[o]-eps || s.hi[o] <= body.lo[o]+eps {
			continue
		}
		if d > 0 && s.lo[axis] >= body.hi[axis]-eps && body.hi[axis]+d > s.lo[axis] {
			d = s.lo[axis] - body.hi[axis]
		}
		if d < 0 && s.hi[axis] <= body.lo[axis]+eps && body.lo[axis]+d < s.hi[axis] {
			d = s.hi[axis] - body.lo[axis]
		}
	}
	return d
}

// Same reports whether the runs recorded the same checkpoints, and the
// first difference if not.
func Same(a, b Result) (bool, string) {
	if slices.Equal(a.Checkpoints, b.Checkpoints) {
		return true, ""
	}
	for i := range min(len(a.Checkpoints), len(b.Checkpoints)) {
		if a.Checkpoints[i] != b.Checkpoints[i] {
			return false, fmt.Sprintf("checkpoint %d: %s %s, %s %s", i+1, a.Projection, a.Checkpoints[i], b.Projection, b.Checkpoints[i])
		}
	}
	return false, fmt.Sprintf("%s %d checkpoints, %s %d", a.Projection, len(a.Checkpoints), b.Projection, len(b.Checkpoints))
}
