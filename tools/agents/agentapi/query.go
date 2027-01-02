//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/textmatch"
)

// entityGet serves entity.get: one entity as world.tree returns it, with
// every component's fields unless a mask names some.
func (p *Plugin) entityGet(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.EntityGetParams](params)
	if err != nil {
		return nil, err
	}
	if prm.Entity == (uuid.UUID{}) {
		return nil, errorf(core.CodeInvalid, "entity: name the UUID of the entity to read")
	}
	res := &agent.EntityGetResult{}
	err = p.do(ctx, func() error {
		_, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		mask, err := ws.mask(prm.Components)
		if err != nil {
			return err
		}
		if !ws.ents.Has(prm.Entity) {
			return &apiError{code: core.CodeNotFound, rev: ws.rev, msg: fmt.Sprintf("entity %s does not exist", prm.Entity)}
		}
		if len(prm.Components) == 0 {
			for _, id := range ws.ents.Components(prm.Entity) {
				if s, ok := ws.reg.Component(id); ok {
					mask = append(mask, s)
				}
			}
		}
		res.Revision = ws.rev
		res.Entity, _ = ws.entity(prm.Entity, mask)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil // encodeResult refuses one over the byte cap with quota
}

// findFilter is entity.find's filters, checked.
type findFilter struct {
	name string // lower case
	with []*core.ComponentSchema
}

// checkFind checks entity.find's parameters that need no world.
func checkFind(prm *agent.EntityFindParams) error {
	switch {
	case prm.Name == "" && len(prm.With) == 0 && prm.Bounds == nil:
		return errorf(core.CodeInvalid, "give a name, with or bounds to look for; world.tree lists every entity")
	case len(prm.Name) > maxNameLen:
		return errorf(core.CodeInvalid, "name is longer than %d bytes", maxNameLen)
	case prm.Limit < 0:
		return errorf(core.CodeInvalid, "limit must not be negative")
	}
	if b := prm.Bounds; b != nil {
		for i := range 3 {
			lo, hi := float64(b.Min[i]), float64(b.Max[i])
			if math.IsNaN(lo) || math.IsNaN(hi) || math.IsInf(lo, 0) || math.IsInf(hi, 0) || lo > hi {
				return errorf(core.CodeInvalid, "bounds: min must not be above max on axis %d (%v, %v)", i, b.Min[i], b.Max[i])
			}
		}
	}
	return nil
}

// candidates visits the rows matching name and components in stable order.
// The built-in stores can seek past the cursor and filter on a row directly.
// Custom stores keep the Entities traversal contract.
func (f findFilter) candidates(ents Entities, after uuid.UUID, visit func(uuid.UUID) bool) {
	switch m := ents.(type) {
	case *storeEntities:
		f.storeCandidates(m.s, after, nil, visit)
	case *memEntities:
		start := 0
		if after != (uuid.UUID{}) {
			start = sort.Search(len(m.ordered), func(i int) bool { return m.ordered[i].id.Compare(after) > 0 })
		}
	rows:
		for _, e := range m.ordered[start:] {
			for _, c := range f.with {
				if _, ok := m.component(e, c.ID); !ok {
					continue rows
				}
			}
			if f.name != "" && !textmatch.Contains(e.name, f.name, strings.ToLower) {
				continue
			}
			if !visit(e.id) {
				return
			}
		}
	default:
		ents.Each(func(id uuid.UUID) bool {
			if id.Compare(after) <= 0 {
				return true
			}
			if len(f.with) != 0 {
				comps := ents.Components(id)
				for _, c := range f.with {
					if !slices.Contains(comps, c.ID) {
						return true
					}
				}
			}
			if f.name != "" && !textmatch.Contains(ents.Name(id), f.name, strings.ToLower) {
				return true
			}
			return visit(id)
		})
	}
}

func (f findFilter) matchesName(s world.Store, names world.Accessor, e world.Entity) bool {
	var name *world.Name
	if names != nil {
		name, _ = names.Get(e).(*world.Name)
	} else {
		name, _ = s.Get(e, world.NameComponentID).(*world.Name)
	}
	return name != nil && textmatch.Contains(name.Text.String(), f.name, strings.ToLower)
}

func (f findFilter) storeCandidates(s world.Store, after uuid.UUID, inBounds func(world.Entity) bool, visit func(uuid.UUID) bool) {
	start, end := 0, s.Len()
	if after != (uuid.UUID{}) {
		start = sort.Search(end, func(i int) bool { return s.ID(s.At(i)).Compare(after) > 0 })
	}
	// Resolve the name column once. Custom stores can still use Get.
	var names world.Accessor
	if f.name != "" {
		if r, ok := s.(world.Resolver); ok {
			names = r.Resolve(world.NameComponentID)
		}
	}

	// A short page over a common component can finish before a query would
	// pay for itself. Probe a few rows, then query only the unvisited suffix.
	const probe = 8
	var ordered world.OrderedRows
	if len(f.with) != 0 && end-start > probe {
		ordered, _ = s.(world.OrderedRows)
		if ordered != nil {
			end = start + probe
		}
	}
rows:
	for i := start; i < end; i++ {
		e := s.At(i)
		for _, c := range f.with {
			if !s.Has(e, c.ID) {
				continue rows
			}
		}
		if f.name != "" && !f.matchesName(s, names, e) {
			continue
		}
		if inBounds != nil && !inBounds(e) {
			continue
		}
		if !visit(s.ID(e)) {
			return
		}
	}
	if ordered == nil {
		return
	}
	ids := make([]core.ComponentID, len(f.with))
	for i, c := range f.with {
		ids[i] = c.ID
	}
	if f.name == "" && inBounds == nil {
		ordered.EachOrdered(ids, end, func(_ world.Entity, id uuid.UUID) bool { return visit(id) })
		return
	}
	ordered.EachOrdered(ids, end, func(e world.Entity, id uuid.UUID) bool {
		if f.name != "" && !f.matchesName(s, names, e) {
			return true
		}
		if inBounds != nil && !inBounds(e) {
			return true
		}
		return visit(id)
	})
}

func intersects(b *agent.Bounds, lo, hi [3]float32) bool {
	for i := range 3 { // a NaN bound fails both tests
		if !(lo[i] <= b.Max[i] && hi[i] >= b.Min[i]) {
			return false
		}
	}
	return true
}

// entityFind serves entity.find: the entities that pass every filter, in
// UUID order, one page at a time.
func (p *Plugin) entityFind(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.EntityFindParams](params)
	if err != nil {
		return nil, err
	}
	if err := checkFind(&prm); err != nil {
		return nil, err
	}
	limit := p.limits.MaxTreePage
	if prm.Limit > 0 {
		limit = min(prm.Limit, limit)
	}
	var after uuid.UUID
	var cursorRev uint64
	if prm.Cursor != "" {
		if cursorRev, after, err = parseCursor(prm.Cursor); err != nil {
			return nil, err
		}
	}
	// Leave room for the envelope under the response cap.
	budget := p.limits.MaxResponseBytes - 4096
	res := &agent.EntityFindResult{Entities: []agent.Entity{}}
	err = p.do(ctx, func() error {
		w, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		res.Revision = ws.rev
		if prm.Cursor != "" && cursorRev != ws.rev {
			return &apiError{code: core.CodeConflict, rev: ws.rev,
				msg: fmt.Sprintf("the cursor is from revision %d; the world is at %d: start again", cursorRev, ws.rev)}
		}
		f := findFilter{name: strings.ToLower(prm.Name)}
		if f.with, err = ws.mask(prm.With); err != nil {
			return err
		}
		for _, s := range f.with {
			if propertyComponent(s.ID) {
				return errorf(core.CodeInvalid, "with: %q is shown as the entity's name or parent, not as a component", s.Name)
			}
		}
		mask, err := ws.mask(prm.Components)
		if err != nil {
			return err
		}
		size := 0
		visit := func(id uuid.UUID) bool {
			if len(res.Entities) >= limit || size >= budget {
				res.Truncated = true
				return false
			}
			e, n := ws.entity(id, mask)
			res.Entities = append(res.Entities, e)
			size += n
			return true
		}
		if prm.Bounds == nil {
			f.candidates(ws.ents, after, visit)
		} else if a, ok := ws.ents.(*storeEntities); ok && p.cfg.Bounds == nil {
			// Native rows already have a live handle. Resolve the UUID
			// only for hits or the stand-in rule.
			f.storeCandidates(a.s, after, func(e world.Entity) bool {
				lo, hi, ok := storeBounds(a.s, e, p.cfg.LocalBounds)
				if !ok {
					lo, hi, ok = standinBounds(ws, a.s.ID(e))
				}
				return ok && intersects(prm.Bounds, lo, hi)
			}, visit)
		} else {
			f.candidates(ws.ents, after, func(id uuid.UUID) bool {
				lo, hi, ok := p.bounds(w, ws, id)
				if !ok || !intersects(prm.Bounds, lo, hi) {
					return true
				}
				return visit(id)
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// The estimate stopped the scan; the encoded size decides the page, off
	// the App goroutine, so a page never fails for its last entity's sake.
	// An entity over the cap by itself is left for encodeResult to refuse.
	size := 0
	for i := range res.Entities {
		b, err := json.Marshal(&res.Entities[i])
		if err != nil {
			return nil, errorf(core.CodeInternal, "encoding entity %s failed: %v", res.Entities[i].ID, err)
		}
		if size += len(b) + 1; size > budget && i > 0 {
			res.Entities, res.Truncated = res.Entities[:i], true
			break
		}
	}
	if res.Truncated {
		res.NextCursor = makeCursor(res.Revision, res.Entities[len(res.Entities)-1].ID)
	}
	return res, nil
}
