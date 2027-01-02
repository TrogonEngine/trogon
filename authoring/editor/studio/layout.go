package studio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/layout"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Layout keys: Ctrl+R lays the scene's layout out again with the next
// seed that solves (or adds one), Ctrl+L locks or unlocks the room of the
// selected entity. See package layout.
const (
	keyRegenerate = platform.KeyR
	keyLockRoom   = platform.KeyL
	seedTries     = 32 // seeds Ctrl+R tries before it reports the first diagnostic
)

// layoutState is the scene's layout as last read from its host, and the
// panel's state: the parameters it edits, why the last regeneration
// published nothing and the last route of each projection.
type layoutState struct {
	host    uuid.UUID
	l       *layout.Layout
	raw     []byte
	pieces  map[uuid.UUID]*layout.Piece
	cfg     layout.Config // the panel's parameters for the next regeneration
	problem string
	results [2]*layout.Result
}

// loadLayout reads the scene's layout again when its payload changed.
func (s *session) loadLayout() {
	if s.scene == nil {
		return
	}
	doc := s.scene.Document
	ids := doc.OpaqueEntities(layout.Component)
	if len(ids) == 0 {
		s.layout = nil
		return
	}
	raw, err := doc.Opaque(ids[0], layout.Component)
	if s.layout != nil && s.layout.host == ids[0] && bytes.Equal(raw, s.layout.raw) {
		return
	}
	// A changed payload starts the panel afresh, its parameters included.
	st := &layoutState{host: ids[0], raw: raw}
	if err == nil {
		st.l, err = layout.Parse(raw)
	}
	if err != nil {
		st.problem = err.Error()
		s.layout = st
		return
	}
	st.cfg = st.l.Config
	st.pieces = map[uuid.UUID]*layout.Piece{}
	for _, p := range st.l.Pieces(st.host) {
		st.pieces[p.ID] = &p
	}
	s.layout = st
}

// front is the projection the view in front shows.
func (s *session) front() layout.Projection {
	if s.flat {
		return layout.Flat
	}
	return layout.Space
}

func (st *layoutState) piece(id uuid.UUID) *layout.Piece {
	if st == nil {
		return nil
	}
	return st.pieces[id]
}

// tint colours a piece: locked rooms in violet.
func (st *layoutState) tint(p *layout.Piece) uint32 {
	if p == nil {
		return 0
	}
	locked := st.l.IsLocked(p.Room)
	switch p.Role {
	case layout.Wall:
		if locked {
			return 0x8a7fc4
		}
		return 0x6f777f
	case layout.Gate:
		return theme.Danger
	case layout.Floor:
		return 0x30353a
	case layout.Room:
		if locked {
			return 0x3d3560
		}
		return 0x24403b
	case layout.Key:
		return theme.Warn
	case layout.Objective:
		return theme.Good
	}
	return theme.Orange
}

// regenerate lays the layout out for seed and cfg, or for the next of
// tries seeds that the solver accepts, as one undo step. When none is
// accepted it reports the first seed's diagnostic and changes nothing.
func (e *studio) regenerate(seed uint64, cfg layout.Config, tries int) error {
	if e.play != nil {
		return errors.New("stop Play before regenerating the layout")
	}
	var first error
	for i := range tries {
		l, err := layout.Regenerate(context.Background(), e.scene.Document, seed+uint64(i), cfg)
		if _, ok := errors.AsType[*worlds.Diagnostic](err); ok {
			if first == nil {
				first = err
			}
			continue
		}
		if err != nil {
			first = err
			break
		}
		e.loadLayout()
		e.layout.problem = ""
		e.status = fmt.Sprintf("Layout seed %d    /    %d locked rooms kept    /    Ctrl+Z undoes it", l.Seed, len(l.Locked))
		if i > 0 {
			e.status = fmt.Sprintf("Layout seed %d    /    %d seeds had no solution, first: %v", l.Seed, i, first)
		}
		return nil
	}
	if e.layout != nil {
		e.layout.problem = first.Error()
		if _, ok := errors.AsType[*worlds.Diagnostic](first); ok {
			// Keep the parameters: Ctrl+R tries them with the next seeds.
			e.layout.cfg = cfg
		}
	}
	return fmt.Errorf("layout not regenerated    /    %w", first)
}

// regenerateNext is Ctrl+R: a first layout, or the next seed.
func (e *studio) regenerateNext() error {
	if e.layout == nil || e.layout.l == nil {
		if err := e.regenerate(1, layout.DefaultConfig(), seedTries); err != nil {
			return err
		}
		if e.flat {
			e.refresh(e.current().id)
			e.frameMap(e.layerSize())
		}
		return nil
	}
	return e.regenerate(e.layout.l.Seed+1, e.layout.cfg, seedTries)
}

// roomOf is the room of a node: a piece's own, or the one under it.
func (e *studio) roomOf(n node) (layout.Cell, error) {
	st := e.layout
	if st == nil || st.l == nil {
		return layout.Cell{}, layout.ErrNone
	}
	if n.piece != nil {
		return n.piece.Room, nil
	}
	size := float64(st.l.Config.RoomSize)
	z := n.pose.Position[2]
	if e.flat {
		z = n.pose.Position[1]
	}
	c := layout.Cell{X: int32(math.Floor(float64(n.pose.Position[0]) / size)), Z: int32(math.Floor(float64(z) / size))}
	if c.X < 0 || c.Z < 0 || c.X >= st.l.Config.Width || c.Z >= st.l.Config.Depth {
		return c, errors.New("select an entity in a room of the layout")
	}
	return c, nil
}

// lockRoom is Ctrl+L: it locks or unlocks the selected entity's room.
func (e *studio) lockRoom() error {
	if e.none() {
		return errors.New("select an entity in a room of the layout")
	}
	c, err := e.roomOf(e.current())
	if err != nil {
		return err
	}
	locked := !e.layout.l.IsLocked(c)
	if err := layout.SetLocked(e.scene.Document, c, locked); err != nil {
		return err
	}
	e.status = fmt.Sprintf("Unlocked room %d,%d    /    Regeneration replaces it", c.X, c.Z)
	if locked {
		e.status = fmt.Sprintf("Locked room %d,%d    /    Regeneration keeps its entities as they are", c.X, c.Z)
	}
	return nil
}

// startWalk prepares the layout route of the projection in front for Play.
func (e *studio) startWalk() error {
	e.walk = nil
	st := e.layout
	if st == nil || st.l == nil {
		return nil
	}
	run, err := layout.NewRun(st.l, st.host, e.front())
	if err != nil {
		return err
	}
	e.walk = run
	return nil
}

// walkStatus shows the layout route's result, and keeps it for the panel.
func (e *studio) walkStatus() string {
	r := e.walk.Result()
	if e.layout != nil {
		e.layout.results[r.Projection] = &r
	}
	return "Route " + r.String()
}

// paintLayout draws the layout panel in place of the graph panel.
func (e *studio) paintLayout(p painter, dock image.Rectangle) {
	st := e.layout
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	y := p.panel(dock, "Layout", fmt.Sprintf("%s projection", e.front()))
	if st.l == nil {
		y = p.verdict(x0, x1, y+10, "warning", "Not generated", theme.Danger)
		p.paragraph(x0+22, x1, y, st.problem, theme.Soft, 6)
		return
	}
	l := st.l
	type param struct {
		name   string
		value  int64
		lo, hi float64 // of a typed value, those of layout.Config
		set    func(c *layout.Config, seed *uint64, v int64)
	}
	params := []param{
		{"Seed", int64(l.Seed), 0, endless, func(_ *layout.Config, seed *uint64, v int64) { *seed = uint64(max(v, 0)) }},
		{"Width", int64(st.cfg.Width), 1, 16, func(c *layout.Config, _ *uint64, v int64) { c.Width = int32(v) }},
		{"Depth", int64(st.cfg.Depth), 1, 16, func(c *layout.Config, _ *uint64, v int64) { c.Depth = int32(v) }},
		{"Room size", int64(st.cfg.RoomSize), 4, 32, func(c *layout.Config, _ *uint64, v int64) { c.RoomSize = int32(v) }},
		{"Locks", int64(st.cfg.Locks), 0, 8, func(c *layout.Config, _ *uint64, v int64) { c.Locks = int(v) }},
		{"Loops", int64(st.cfg.Loops), 0, 64, func(c *layout.Config, _ *uint64, v int64) { c.Loops = int(v) }},
	}
	set := func(pr param, v int64) error {
		cfg, seed := st.cfg, l.Seed
		pr.set(&cfg, &seed, v)
		err := e.regenerate(seed, cfg, 1)
		e.refresh(e.current().id)
		e.remember()
		return err
	}
	y += 10
	for _, pr := range params {
		var pair *[2]button
		if e.play == nil {
			pair = new([2]button)
			for i, dir := range []int64{-1, 1} {
				pair[i] = button{field: "layout/" + pr.name, step: int(dir), do: func() {
					if err := set(pr, pr.value+dir); err != nil {
						e.fail(err)
					}
				}}
			}
		}
		p.text(image.Rect(x0, y, x0+84, y+26), pr.name, theme.Small, theme.Quiet, false)
		p.stepNumber(image.Rect(x0+88, y, x1, y+26), "", fmt.Sprint(pr.value), 0, pair, number{now: float64(pr.value), lo: pr.lo, hi: pr.hi, whole: true, set: func(v float64) error {
			old := st.cfg
			err := set(pr, int64(v))
			if err != nil && e.layout != nil && e.layout.cfg != old {
				// The panel keeps the value for Ctrl+R and says why there is
				// no layout for it yet.
				e.fail(err)
				return nil
			}
			return err
		}})
		y += 31
	}

	y = p.section(dock, y+6, "Locked rooms", fmt.Sprint(len(l.Locked)))
	if len(l.Locked) == 0 {
		y = p.paragraph(x0, x1, y, "None. A locked room keeps its entities when the layout regenerates.", theme.Quiet, 3)
	} else {
		locked := make([]string, len(l.Locked))
		for i, c := range l.Locked {
			locked[i] = fmt.Sprintf("%d,%d", c.X, c.Z)
		}
		p.icon("lock", x0+7, y+8, 13, theme.Violet)
		y = p.paragraph(x0+22, x1, y, strings.Join(locked, "   "), theme.Soft, 2)
	}
	if st.problem != "" {
		y = p.verdict(x0, x1, y+12, "warning", "Not regenerated", theme.Danger)
		y = p.paragraph(x0+22, x1, y, st.problem, theme.Soft, 4)
	}

	y = p.section(dock, y+12, "Route", "")
	for i, r := range st.results {
		value, c := "not played", uint32(theme.Quiet)
		if r != nil {
			value, c = fmt.Sprintf("stopped, %d checkpoints", len(r.Checkpoints)), theme.Warn
			if r.Reached {
				value, c = fmt.Sprintf("reached, %d checkpoints", len(r.Checkpoints)), theme.Good
			}
		}
		y = p.pair(x0, x1, y, fmt.Sprint(layout.Projection(i)), value, c)
	}
	if a, b := st.results[0], st.results[1]; a != nil && b != nil {
		if same, diff := layout.Same(*a, *b); same {
			p.verdict(x0, x1, y+4, "check", "Same route in 2D and 3D", theme.Jade)
		} else {
			y = p.verdict(x0, x1, y+4, "warning", "Routes differ", theme.Danger)
			p.paragraph(x0+22, x1, y, diff, theme.Soft, 3)
		}
	}
	if e.play == nil {
		y := dock.Max.Y - pad - ctlH
		p.button(image.Rect(x0, y, x1, y+ctlH), action{icon: "lock", label: "Lock room", key: "Ctrl+L", tint: theme.Violet}, press(keyLockRoom, true))
		y -= ctlH + 10
		p.button(image.Rect(x0, y, x1, y+ctlH), action{icon: "refresh", label: "Regenerate", key: "Ctrl+R"}, press(keyRegenerate, true))
	}
}
