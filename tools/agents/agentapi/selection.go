//go:build agentapi

package agentapi

// selection.*: agents select entities as the human does in the editor,
// by UUID, pixel or rectangle, see what the human has selected, and move
// the selection as one undo step. presence.go keeps the selections; the
// host draws them.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func (p *Plugin) selectionGet(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.SelectionGetParams](params)
	if err != nil {
		return nil, err
	}
	res := &agent.SelectionResult{}
	err = p.do(ctx, func() error {
		w, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		p.fillSelection(c.sess, w, ws, res)
		return nil
	})
	return res, err
}

func (p *Plugin) selectionSet(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.SelectionSetParams](params)
	if err != nil {
		return nil, err
	}
	s := c.sess
	if !slices.Contains([]string{"", agent.SelectReplace, agent.SelectAdd, agent.SelectRemove, agent.SelectToggle}, prm.Mode) {
		return nil, errorf(core.CodeInvalid, "mode %q is not replace, add, remove or toggle", prm.Mode)
	}
	ways := 0
	for _, used := range []bool{len(prm.Entities) > 0, prm.At != nil, prm.Rect != nil} {
		if used {
			ways++
		}
	}
	if ways > 1 {
		return nil, errorf(core.CodeInvalid, "give one of entities, at and rect")
	}
	if len(prm.Entities) > agent.MaxSelection {
		return nil, errorf(core.CodeQuota, "%d entities; a selection holds at most %d", len(prm.Entities), agent.MaxSelection)
	}
	cam, width, height, err := p.viewportSetup(c, &agent.ViewportParams{World: prm.World, Camera: prm.Camera, Width: prm.Width, Height: prm.Height})
	if err != nil {
		return nil, err
	}
	pixels := s.pixels
	if at := prm.At; at != nil {
		if at[0] < 0 || at[1] < 0 || at[0] >= width || at[1] >= height {
			return nil, errorf(core.CodeInvalid, "pixel %v is outside the %dx%d viewport; send the width and height of the capture it comes from", *at, width, height)
		}
		if err := pixels.take(int64(width*height), p.now(), "capture pixels"); err != nil {
			return nil, err
		}
	}
	if r := prm.Rect; r != nil && (r.W < 1 || r.H < 1) {
		return nil, errorf(core.CodeInvalid, "rect %+v is empty", *r)
	}
	res := &agent.SelectionResult{}
	err = p.do(ctx, func() error {
		w, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		ids := prm.Entities
		switch {
		case prm.At != nil:
			id, method, err := p.pickAt(w, ws, cam, width, height, *prm.At)
			if err != nil {
				return err
			}
			res.Method = method
			if id != (uuid.UUID{}) {
				ids = []uuid.UUID{id}
			}
		case prm.Rect != nil:
			ids = p.pickRect(w, ws, cam, width, height, *prm.Rect)
		default:
			if err := requireEntities(ws, ids); err != nil {
				return err
			}
		}
		next := combine(p.liveSelection(s, w, ws), ids, prm.Mode)
		if len(next) > agent.MaxSelection {
			return errorf(core.CodeQuota, "the selection would hold %d entities; the limit is %d", len(next), agent.MaxSelection)
		}
		p.updatePresence(s, w.Name(), func(v *sessionPresence) { v.selection = next })
		p.fillSelection(s, w, ws, res)
		return nil
	})
	if err == nil && prm.At != nil {
		s.pixels = pixels
	}
	return res, err
}

// requireEntities refuses IDs that name no entity, all at once.
func requireEntities(ws *worldState, ids []uuid.UUID) error {
	var missing []string
	for _, id := range ids {
		if !ws.ents.Has(id) {
			missing = append(missing, "no entity "+id.String())
		}
	}
	if len(missing) > 0 {
		return &apiError{code: core.CodeNotFound, msg: missing[0], details: missing, rev: ws.rev}
	}
	return nil
}

// combine applies a selection mode, keeping order and dropping repeats.
// The result is a new slice.
func combine(have, ids []uuid.UUID, mode string) []uuid.UUID {
	named := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		named[id] = true
	}
	held := make(map[uuid.UUID]bool, len(have))
	out := []uuid.UUID{}
	if mode != "" && mode != agent.SelectReplace {
		for _, id := range have {
			held[id] = true
			if !named[id] || mode == agent.SelectAdd {
				out = append(out, id)
			}
		}
	}
	if mode == agent.SelectRemove {
		return out
	}
	for _, id := range ids {
		if !held[id] {
			held[id] = true
			out = append(out, id)
		}
	}
	return out
}

// liveSelection is s's selection in w without entities deleted since.
func (p *Plugin) liveSelection(s *session, w *core.World, ws *worldState) []uuid.UUID {
	return live(ws, p.selectionOf(s, w.Name()))
}

func live(ws *worldState, ids []uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if ws.ents.Has(id) {
			out = append(out, id)
		}
	}
	return out
}

// fillSelection describes every selection in w, on the App goroutine.
func (p *Plugin) fillSelection(s *session, w *core.World, ws *worldState, res *agent.SelectionResult) {
	res.Revision = ws.rev
	b := groupBounds{p: p, w: w, ws: ws}
	res.Selection = b.describe(p.liveSelection(s, w, ws))
	if p.cfg.HumanSelection != nil {
		ids := live(ws, p.cfg.HumanSelection(w))
		res.Human = b.describe(ids[:min(len(ids), agent.MaxSelection)])
	}
	for _, o := range p.Presence(w.Name()) {
		if ids := live(ws, o.Selection); o.Session != s.id && len(ids) > 0 {
			res.Others = append(res.Others, agent.AgentSelection{Session: o.Session, AgentID: untrusted(o.AgentID, "agent_id"), Entities: ids})
		}
	}
}

// groupBounds finds the bounds of entities as a human sees them: an
// entity that draws nothing but has children that do, such as a prefab
// root, has the bounds of those.
type groupBounds struct {
	p        *Plugin
	w        *core.World
	ws       *worldState
	children map[uuid.UUID][]uuid.UUID
}

func (b *groupBounds) describe(ids []uuid.UUID) []agent.SelectedEntity {
	out := make([]agent.SelectedEntity, len(ids))
	for i, id := range ids {
		out[i] = agent.SelectedEntity{Entity: id, Name: untrusted(b.ws.ents.Name(id), "entity.name")}
		if lo, hi, ok := b.of(id); ok {
			out[i].Min, out[i].Max = &lo, &hi
		}
	}
	return out
}

func (b *groupBounds) of(id uuid.UUID) (lo, hi [3]float32, ok bool) {
	if b.p.cfg.Bounds != nil || b.draws(id) {
		return b.p.bounds(b.w, b.ws, id)
	}
	if b.children == nil {
		b.children = map[uuid.UUID][]uuid.UUID{}
		b.ws.ents.Each(func(id uuid.UUID) bool {
			if parent := b.ws.ents.Parent(id); parent != (uuid.UUID{}) {
				b.children[parent] = append(b.children[parent], id)
			}
			return true
		})
	}
	seen := map[uuid.UUID]bool{id: true}
	for todo := slices.Clone(b.children[id]); len(todo) > 0; {
		child := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[child] {
			continue
		}
		seen[child] = true
		todo = append(todo, b.children[child]...)
		if !b.draws(child) {
			continue
		}
		if l, h, found := b.p.bounds(b.w, b.ws, child); found {
			if !ok {
				lo, hi, ok = l, h, true
			}
			for a := range 3 {
				lo[a], hi[a] = min(lo[a], l[a]), max(hi[a], h[a])
			}
		}
	}
	if ok {
		return lo, hi, true
	}
	return b.p.bounds(b.w, b.ws, id)
}

func (b *groupBounds) draws(id uuid.UUID) bool {
	return slices.Contains(b.ws.ents.Components(id), gfx.MeshInstanceComponentID)
}

// pickAt returns the entity at a pixel, or the nil UUID for background:
// the one drawn there, or where nothing can be drawn the one whose bounds are
// nearest there.
func (p *Plugin) pickAt(w *core.World, ws *worldState, cam agent.Camera, width, height int, at [2]int) (uuid.UUID, string, error) {
	r, _ := p.app.Resource[gfx.Renderer]()
	if reader, ok := r.(gfx.IDReader); ok && r.Caps().Backend != gfx.BackendNull {
		pk, pending, err := p.capturePacket(w, ws, cam, width, height)
		if err != nil {
			return uuid.UUID{}, "", err
		}
		settled := true
		if pending == 0 && len(pk.Instances) > 0 {
			if settled, err = p.renderSettled(r, &pk, make([]byte, width*height*4)); err != nil {
				return uuid.UUID{}, "", err
			}
		}
		if pending > 0 || !settled {
			return uuid.UUID{}, "", &apiError{code: core.CodeBusy, msg: "the viewport is still loading; the pixel may not show its entity yet", retry: 50 * time.Millisecond}
		}
		if len(pk.Instances) == 0 {
			return uuid.UUID{}, "ids", nil
		}
		ids, err := reader.ReadIDs(&pk)
		if err != nil {
			return uuid.UUID{}, "", errorf(core.CodeInternal, "reading the pixel's entity failed: %v", err)
		}
		return ids.At(at[0], at[1]), "ids", nil
	}
	view, _ := matrices(cam, width, height)
	slope := float32(math.Tan(float64(cam.FovY)/2)) * 2 / float32(height)
	dir := view.Row(0).Vec3().Mul((float32(at[0]) + .5 - float32(width)/2) * slope).
		Sub(view.Row(1).Vec3().Mul((float32(at[1]) + .5 - float32(height)/2) * slope)).
		Sub(view.Row(2).Vec3())
	var id uuid.UUID
	best := float32(math.Inf(1))
	for _, b := range p.project(w, ws, cam, width, height) {
		if at[0] < b.Box.X || at[0] >= b.Box.X+b.Box.W || at[1] < b.Box.Y || at[1] >= b.Box.Y+b.Box.H {
			continue
		}
		if t, hit := b.along(cam.Eye, dir); hit && t < best {
			id, best = b.Entity, t
		} else if id == (uuid.UUID{}) {
			id = b.Entity // beside a corner, or smaller than the pixel
		}
	}
	return id, "bounds", nil
}

// pickRect returns the entities whose centre projects into r, in UUID
// order.
func (p *Plugin) pickRect(w *core.World, ws *worldState, cam agent.Camera, width, height int, r agent.Rect) []uuid.UUID {
	view, proj := matrices(cam, width, height)
	vp := proj.Mul4(view)
	var out []uuid.UUID
	ws.ents.Each(func(id uuid.UUID) bool {
		lo, hi, ok := p.bounds(w, ws, id)
		if !ok {
			return true
		}
		clip := vp.Mul4x1(mgl32.Vec4{(lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2, (lo[2] + hi[2]) / 2, 1})
		if clip[3] <= cam.Near {
			return true // behind the camera
		}
		x := (clip[0]/clip[3]*.5 + .5) * float32(width)
		y := (.5 - clip[1]/clip[3]*.5) * float32(height)
		if x >= float32(r.X) && x < float32(r.X+r.W) && y >= float32(r.Y) && y < float32(r.Y+r.H) {
			out = append(out, id)
		}
		return true
	})
	return out
}

func finite(v ...float32) bool {
	for _, x := range v {
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return false
		}
	}
	return true
}

// motion is a checked selection.transform.
type motion struct {
	translate, scale mgl32.Vec3
	rotate           mgl32.Quat
	turns, scales    bool
	each             bool
	pivot            *[3]float32
}

// name says what the motion does, for the history and the human.
func (m *motion) name() string {
	var verbs []string
	if m.translate != (mgl32.Vec3{}) {
		verbs = append(verbs, "move")
	}
	if m.turns {
		verbs = append(verbs, "rotate")
	}
	if m.scales {
		verbs = append(verbs, "scale")
	}
	s := strings.Join(verbs, " and ")
	if len(verbs) == 3 {
		s = "move, rotate and scale"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func motionOf(prm *agent.SelectionTransformParams) (motion, error) {
	m := motion{translate: prm.Translate, scale: mgl32.Vec3{1, 1, 1}, rotate: mgl32.QuatIdent(), pivot: prm.PivotAt}
	if !finite(prm.Translate[:]...) {
		return m, errorf(core.CodeInvalid, "translate is not finite")
	}
	switch prm.Pivot {
	case "", agent.PivotCenter:
	case agent.PivotEach:
		m.each = true
	default:
		return m, errorf(core.CodeInvalid, "pivot %q is not center or each; a point goes in pivot_at", prm.Pivot)
	}
	if prm.PivotAt != nil && (prm.Pivot != "" || !finite(prm.PivotAt[:]...)) {
		return m, errorf(core.CodeInvalid, "pivot_at is a finite point, sent without pivot")
	}
	if q := prm.Rotate; q != nil {
		m.rotate = mgl32.Quat{V: mgl32.Vec3{q[0], q[1], q[2]}, W: q[3]}
		if !finite(q[:]...) || math.Abs(float64(m.rotate.Len())-1) > 1e-2 {
			return m, errorf(core.CodeInvalid, "rotate is not a unit quaternion (x, y, z, w)")
		}
		m.rotate, m.turns = m.rotate.Normalize(), true
	}
	if s := prm.Scale; s != nil {
		if !finite(s[:]...) || s[0] <= 0 || s[1] <= 0 || s[2] <= 0 {
			return m, errorf(core.CodeInvalid, "scale factors are finite and above 0")
		}
		if !m.each && (s[0] != s[1] || s[1] != s[2]) {
			return m, errorf(core.CodeInvalid, `unequal scale factors need pivot "each": a group cannot be stretched without shearing its rotated members`)
		}
		m.scale, m.scales = *s, true
	}
	if m.translate == (mgl32.Vec3{}) && !m.turns && !m.scales {
		return m, errorf(core.CodeInvalid, "nothing to do: give translate, rotate or scale")
	}
	return m, nil
}

func (p *Plugin) selectionTransform(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.SelectionTransformParams](params)
	if err != nil {
		return nil, err
	}
	m, err := motionOf(&prm)
	if err != nil {
		return nil, err
	}
	s := c.sess
	if len(prm.Entities) > agent.MaxSelection {
		return nil, errorf(core.CodeQuota, "%d entities; a selection holds at most %d", len(prm.Entities), agent.MaxSelection)
	}
	if len(prm.IdempotencyKey) > 200 {
		return nil, errorf(core.CodeInvalid, "idempotency_key is at most 200 bytes")
	}
	// The key covers the motion, not the values it writes: a retry must
	// not move the selection again from where the first call left it.
	var payload [32]byte
	keyed := prm.IdempotencyKey != "" && !prm.DryRun
	if keyed {
		b, _ := json.Marshal(prm)
		payload = sha256.Sum256(append([]byte(agent.MethodSelectionTransform+"\x00"), b...))
		stored, err := p.idemLookup(s.agentID, prm.IdempotencyKey, payload)
		if err != nil {
			return nil, err
		}
		if stored != nil {
			var res agent.SelectionTransformResult
			if err := json.Unmarshal(stored, &res); err != nil {
				return nil, errorf(core.CodeInternal, "stored transform result is corrupt")
			}
			res.Replayed = true
			return &res, nil
		}
	}
	batch := agent.BatchParams{World: prm.World, Label: prm.Label, DryRun: prm.DryRun}
	if batch.Label == "" {
		batch.Label = m.name()
	}
	var ids []uuid.UUID
	if err := p.do(ctx, func() error {
		w, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		if ids = combine(nil, prm.Entities, ""); len(ids) == 0 {
			ids = p.liveSelection(s, w, ws)
		} else if err := requireEntities(ws, ids); err != nil {
			return err
		}
		if len(ids) == 0 {
			return errorf(core.CodeInvalid, "nothing is selected; call selection.set or name entities")
		}
		return p.moveCommands(w, ws, ids, m, &batch)
	}); err != nil {
		return nil, err
	}
	// The batch takes the lease and the quotas, and its preconditions
	// refuse it if anyone moved an entity since.
	raw, err := json.Marshal(batch)
	if err != nil {
		return nil, errorf(core.CodeInternal, "encoding the batch failed: %v", err)
	}
	applied, err := p.cmdBatch(ctx, c, raw)
	if err != nil {
		return nil, err
	}
	res := &agent.SelectionTransformResult{BatchResult: *applied.(*agent.BatchResult)}
	if !prm.DryRun {
		p.notePingPong(s, raw)
		if keyed { // before anything else can fail: the change is in
			if b, err := json.Marshal(res); err == nil {
				p.idemStore(s.agentID, prm.IdempotencyKey, payload, b)
			}
		}
		p.updatePresence(s, prm.World, func(v *sessionPresence) { v.selection = ids })
	}
	err = p.do(ctx, func() error {
		w, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		b := groupBounds{p: p, w: w, ws: ws}
		res.Selection = b.describe(live(ws, ids))
		return nil
	})
	if err != nil && !res.Applied {
		return nil, err
	}
	return res, nil
}

// moveCommands adds to batch the world.transform writes that apply m to
// ids. Entities below another of ids are left to their ancestor.
func (p *Plugin) moveCommands(w *core.World, ws *worldState, ids []uuid.UUID, m motion, batch *agent.BatchParams) error {
	st, ok := world.StoreOf(w)
	if !ok {
		return errorf(core.CodeInvalid, "this engine instance has no world store; write transforms with cmd.batch")
	}
	in := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		in[id] = true
	}
	var tops []uuid.UUID
	for _, id := range ids {
		carried := false
		// The depth bound ends a parent cycle.
		for a, n := ws.ents.Parent(id), 0; a != (uuid.UUID{}) && n < 1<<12 && !carried; a, n = ws.ents.Parent(a), n+1 {
			carried = in[a]
		}
		if !carried {
			tops = append(tops, id)
		}
	}
	var pivot mgl32.Vec3
	if m.pivot != nil {
		pivot = *m.pivot
	} else if !m.each && (m.turns || m.scales) {
		b := groupBounds{p: p, w: w, ws: ws}
		lo, hi, found := [3]float32{}, [3]float32{}, false
		for _, id := range tops {
			l, h, ok := b.of(id)
			if !ok {
				continue
			}
			if !found {
				lo, hi, found = l, h, true
			}
			for a := range 3 {
				lo[a], hi[a] = min(lo[a], l[a]), max(hi[a], h[a])
			}
		}
		for a := range 3 {
			pivot[a] = (lo[a] + hi[a]) / 2
		}
	}
	for _, id := range tops {
		e, _ := st.Lookup(id)
		local, ok := st.Get(e, world.TransformComponentID).(*world.Transform)
		if !ok {
			return errorf(core.CodeInvalid, "entity %s has no world.transform", id)
		}
		g, _ := world.WorldTransform(st, e)
		parent := world.IdentityGlobal()
		if pl, ok := st.Get(e, world.ParentComponentID).(*world.Parent); ok {
			if pe, ok := st.Lookup(pl.Entity); ok {
				if pg, ok := world.WorldTransform(st, pe); ok {
					parent = pg
				}
			}
		}
		about := pivot
		if m.each {
			about = g.Position
		}
		offset := g.Position.Sub(about)
		for a := range 3 {
			offset[a] *= m.scale[a]
		}
		pos := parent.Rotation.Conjugate().Rotate(about.Add(m.rotate.Rotate(offset)).Add(m.translate).Sub(parent.Position))
		for a := range 3 {
			if parent.Scale[a] == 0 {
				return errorf(core.CodeInvalid, "the parent of %s has zero scale", id)
			}
			pos[a] /= parent.Scale[a]
		}
		if !finite(pos[:]...) {
			return errorf(core.CodeInvalid, "the motion takes %s out of range", id)
		}
		rev, err := ws.ents.EntityRevision(id)
		if err != nil {
			return err
		}
		batch.Preconditions = append(batch.Preconditions, agent.Precondition{Entity: id, Rev: rev})
		set := func(field string, v any) {
			raw, _ := json.Marshal(v)
			batch.Commands = append(batch.Commands, agent.BatchCommand{Op: agent.OpSet, Entity: id, Component: "world.transform", Field: field, Value: raw})
		}
		set("position", pos)
		if m.turns {
			q := parent.Rotation.Conjugate().Mul(m.rotate).Mul(g.Rotation).Normalize()
			set("rotation", [4]float32{q.V[0], q.V[1], q.V[2], q.W})
		}
		if m.scales {
			s := local.Scale
			for a := range 3 {
				s[a] *= m.scale[a]
			}
			if !finite(s[:]...) {
				return errorf(core.CodeInvalid, "the motion scales %s out of range", id)
			}
			set("scale", s)
		}
	}
	return nil
}
