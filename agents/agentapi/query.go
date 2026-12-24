//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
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
	name   string // lower case
	with   []*core.ComponentSchema
	bounds *agent.Bounds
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

// matches tests an entity, the cheapest filter first.
func (p *Plugin) matches(w *core.World, ws *worldState, id uuid.UUID, f *findFilter) bool {
	if len(f.with) > 0 {
		comps := ws.ents.Components(id)
		for _, s := range f.with {
			if !slices.Contains(comps, s.ID) {
				return false
			}
		}
	}
	if f.name != "" && !strings.Contains(strings.ToLower(ws.ents.Name(id)), f.name) {
		return false
	}
	if f.bounds == nil {
		return true
	}
	lo, hi, ok := p.bounds(w, ws, id)
	for i := range 3 { // a NaN bound fails both tests
		ok = ok && lo[i] <= f.bounds.Max[i] && hi[i] >= f.bounds.Min[i]
	}
	return ok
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
		f := &findFilter{name: strings.ToLower(prm.Name), bounds: prm.Bounds}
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
		ws.ents.Each(func(id uuid.UUID) bool {
			if prm.Cursor != "" && id.Compare(after) <= 0 || !p.matches(w, ws, id, f) {
				return true
			}
			if len(res.Entities) >= limit || size >= budget {
				res.Truncated = true
				return false
			}
			e, n := ws.entity(id, mask)
			res.Entities = append(res.Entities, e)
			size += n
			return true
		})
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
