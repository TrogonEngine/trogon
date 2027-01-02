//go:build agentapi

package agentapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// worldState is the API's state for one world, stored as the world's
// resource *worldState (world-scoped state lives in the world, P8). It is
// used only on the App goroutine.
type worldState struct {
	reg   *core.SchemaRegistry
	ents  Entities
	owner uint32 // the session that created the world through the API

	// rev is the world revision the API reports: the number of batches
	// applied, by any author. The command bus's own count misses batches
	// with only structural commands, which do not pass through it yet.
	rev uint64

	log   []agent.Change // oldest first, a window of logBuf
	floor uint64         // changes at or below this revision were dropped
	// logBuf backs log. Dropping the oldest revisions moves the start of
	// the window; the window moves back to the front of logBuf only when
	// it reaches the end, at most once per logSlack changes, instead of
	// moving the whole log on every drop.
	logBuf []agent.Change

	// pending holds the structural changes of the agent batch being
	// applied, logged with its field changes when the bus reports it.
	pending []agent.Change
	label   string
	author  core.Author

	// Checkpoints (simstate.go): sim.snapshot's, oldest first, and the
	// start checkpoint sim.reset returns to, taken before the first tick
	// the world ran through the API (started is set then, even when the
	// storage cannot be checkpointed).
	snaps    []*simSnapshot
	nextSnap uint64
	start    *simSnapshot
	started  bool

	// shear holds the shear_residual of the last keep_world reparent of
	// each entity that had one, for world.diagnostics
	// (diagnostics.go).
	shear map[uuid.UUID]agent.Diagnostic
}

// maxLog bounds the change log behind world.diff; older revisions are
// dropped whole and a diff from before them gets resync_required.
const maxLog = 1 << 16

// logSlack is the room past a full log that its buffer keeps for appends.
const logSlack = maxLog / 4

// attachWorld is the world hook: it gives every new world its entity
// storage and API state.
func (p *Plugin) attachWorld(w *core.World) error {
	reg := w.App().Schemas()
	var ents Entities
	switch {
	case p.cfg.Entities != nil:
		var err error
		if ents, err = p.cfg.Entities(w); err != nil {
			return err
		}
	case p.useStore:
		a, err := newStoreEntities(w)
		if err != nil {
			return err
		}
		ents = a
	default:
		m := newMemEntities(reg)
		w.Commands().SetTarget(m)
		if err := w.AddStateHashSource("agentapi.standin", m.hash); err != nil {
			return err
		}
		ents = m
	}
	ws := &worldState{reg: reg, ents: ents}
	w.Commands().OnResult(ws.onResult)
	// Transport history and revision bookkeeping live outside the simulation.
	w.SetDerivedResource[*worldState](ws)
	return nil
}

// onResult records every applied batch, by any author: it advances the
// revision, stamps the written entities with it, and logs the changes.
func (ws *worldState) onResult(r *core.BatchResult) {
	if r.Err != nil {
		return
	}
	if r.Author.Kind == core.AuthorExternal {
		ws.replaced() // reload.go
		return
	}
	author, label := r.Author, r.Label
	structural := len(ws.pending) > 0
	if structural {
		author, label = ws.author, ws.label
	}
	ws.commit(author, label)
	for i := range r.Changes {
		fc := &r.Changes[i]
		if fc.Class.Revisioned() {
			_ = ws.ents.SetEntityRevision(fc.Field.Entity, ws.rev)
		}
		ch := agent.Change{Revision: ws.rev, Batch: ws.rev, Author: r.Author.String(), Op: agent.OpSet,
			Entity: fc.Field.Entity, Before: encodeValue(fc.Before), After: encodeValue(fc.After)}
		if structural && bytes.Equal(ch.Before, ch.After) {
			continue // a document marking the entities it rebuilt
		}
		if label != "" {
			ch.Label = untrusted(label, "batch.label")
		}
		ch.Component, ch.Field = ws.names(fc.Field.Component, fc.Field.Field)
		ws.append(ch)
	}
}

// commit advances the revision and logs the pending structural changes.
func (ws *worldState) commit(author core.Author, label string) {
	ws.rev++
	for _, ch := range ws.pending {
		ch.Revision, ch.Batch, ch.Author = ws.rev, ws.rev, author.String()
		if label != "" {
			ch.Label = untrusted(label, "batch.label")
		}
		if ch.Op != agent.OpDespawn {
			// The entity may be gone later in the same batch.
			_ = ws.ents.SetEntityRevision(ch.Entity, ws.rev)
		}
		ws.append(ch)
	}
	ws.pending = ws.pending[:0]
}

func (ws *worldState) append(ch agent.Change) {
	if len(ws.log) == cap(ws.log) && cap(ws.log) < cap(ws.logBuf) {
		// The window reached the end of logBuf, with room at its front.
		n := copy(ws.logBuf[:cap(ws.logBuf)], ws.log)
		clear(ws.logBuf[n:cap(ws.logBuf)])
		ws.log = ws.logBuf[:n]
	}
	before := cap(ws.log)
	ws.log = append(ws.log, ch)
	if cap(ws.log) != before { // a new array
		ws.logBuf = ws.log[:0]
	}
	if len(ws.log) <= maxLog {
		return
	}
	// Drop the oldest revisions whole.
	n := len(ws.log) - maxLog
	for n < len(ws.log) && ws.log[n].Revision == ws.log[n-1].Revision {
		n++
	}
	ws.floor = ws.log[n-1].Revision
	if cap(ws.logBuf) < maxLog+logSlack {
		buf := make([]agent.Change, len(ws.log)-n, maxLog+logSlack)
		copy(buf, ws.log[n:])
		ws.logBuf, ws.log = buf[:0], buf
		return
	}
	clear(ws.log[:n]) // let go of the dropped values
	ws.log = ws.log[n:]
}

// names returns the stable names of a component and field.
func (ws *worldState) names(c core.ComponentID, f core.FieldID) (string, string) {
	s, ok := ws.reg.Component(c)
	if !ok {
		return strconv.FormatUint(uint64(c), 10), strconv.FormatUint(uint64(f), 10)
	}
	if fs, ok := s.Field(f); ok {
		return s.Name, fs.Name
	}
	return s.Name, strconv.FormatUint(uint64(f), 10)
}

// world returns the named world and its state, on the App goroutine.
func (p *Plugin) world(name string) (*core.World, *worldState, error) {
	if _, _, ok := agent.ParseWorld(name); !ok {
		return nil, nil, errorf(core.CodeInvalid, "malformed world name %q: use edit:<doc>, ws:<id> or pie", name)
	}
	w, ok := p.app.World(name)
	if !ok {
		return nil, nil, errorf(core.CodeNotFound, "no world named %q; see world.list", name)
	}
	ws, ok := w.Resource[*worldState]()
	if !ok {
		return nil, nil, errorf(core.CodeInternal, "world %q has no agent API state", name)
	}
	return w, ws, nil
}

func (p *Plugin) info(w *core.World, ws *worldState) agent.WorldInfo {
	in := agent.WorldInfo{World: w.Name(), Mode: w.Mode().String(), Revision: ws.rev, Entities: ws.ents.Len(), Owner: ws.owner}
	if w.Mode() == core.WorldPlay {
		in.Tick = w.Tick()
	}
	return in
}

func (p *Plugin) worldList(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	if _, err := decode[struct{}](params); err != nil {
		return nil, err
	}
	res := &agent.WorldListResult{Worlds: []agent.WorldInfo{}}
	err := p.do(ctx, func() error {
		for _, w := range p.app.Worlds() {
			if ws, ok := w.Resource[*worldState](); ok {
				res.Worlds = append(res.Worlds, p.info(w, ws))
			}
		}
		return nil
	})
	return res, err
}

func (p *Plugin) worldCreate(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.CreateWorldParams](params)
	if err != nil {
		return nil, err
	}
	kind, _, _ := agent.ParseWorld(prm.World)
	s := c.sess
	switch kind {
	case agent.WorldEdit:
		if err := p.lease(s, prm.World); err != nil {
			return nil, err
		}
	case agent.WorldWorkspace:
		p.mu.Lock()
		n := len(s.workspaces)
		p.mu.Unlock()
		if n >= p.limits.MaxWorkspaces {
			return nil, errorf(core.CodeQuota, "the session holds %d workspaces; the limit is %d: destroy one first", n, p.limits.MaxWorkspaces)
		}
	}
	mode := core.WorldPlay
	if kind == agent.WorldEdit {
		mode = core.WorldEdit
	}
	res := &agent.WorldResult{}
	err = p.do(ctx, func() error {
		if err := p.writeCheck(s, prm.World); err != nil {
			return err
		}
		if _, ok := p.app.World(prm.World); ok {
			return errorf(core.CodeConflict, "a world named %q already exists", prm.World)
		}
		if mode == core.WorldPlay {
			n := 0
			for _, w := range p.app.Worlds() {
				if w.Mode() == core.WorldPlay {
					n++
				}
			}
			if n >= p.limits.MaxPlayWorlds {
				return errorf(core.CodeQuota, "%d play worlds exist; this server holds at most %d (Stage A: one per headless instance)", n, p.limits.MaxPlayWorlds)
			}
		}
		// A workspace ticks only when stepped: its tick, state hash and
		// random numbers do not depend on the App's clock, which runs
		// free in the editor (core.WorldConfig.StepOnly).
		w, err := p.app.CreateWorld(core.WorldConfig{Name: prm.World, Mode: mode, Seed: prm.Seed, StepOnly: kind == agent.WorldWorkspace})
		if err != nil {
			return &apiError{code: core.CodeInternal, msg: err.Error()}
		}
		ws := w.MustResource[*worldState]()
		ws.owner = s.id
		if kind == agent.WorldWorkspace {
			if err := p.trackWorkspace(s, prm.World); err != nil {
				return errors.Join(err, p.app.DestroyWorld(w))
			}
		}
		res.World = p.info(w, ws)
		res.Revision = ws.rev
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (p *Plugin) worldDestroy(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.WorldParams](params)
	if err != nil {
		return nil, err
	}
	s := c.sess
	res := &agent.WorldResult{}
	err = p.do(ctx, func() error {
		w, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		if ws.owner != s.id {
			return errorf(core.CodeDenied, "world %q was not created by this session", prm.World)
		}
		if err := p.writeCheck(s, prm.World); err != nil {
			return err
		}
		res.World = p.info(w, ws)
		if err := p.app.DestroyWorld(w); err != nil {
			return &apiError{code: core.CodeInternal, msg: err.Error()}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	s.forgetWorkspace(prm.World)
	if p.leases[prm.World] == s.id {
		delete(p.leases, prm.World)
		s.leases = slices.DeleteFunc(s.leases, func(n string) bool { return n == prm.World })
	}
	p.mu.Unlock()
	return res, nil
}

func (p *Plugin) worldRevision(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.WorldParams](params)
	if err != nil {
		return nil, err
	}
	res := &agent.WorldResult{}
	err = p.do(ctx, func() error {
		w, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		res.World = p.info(w, ws)
		res.Revision = ws.rev
		return nil
	})
	return res, err
}

// cursor is a world.tree pagination cursor: the revision it was made at
// and the last UUID returned.
func makeCursor(rev uint64, last uuid.UUID) string {
	return strconv.FormatUint(rev, 10) + "." + last.String()
}

func parseCursor(s string) (uint64, uuid.UUID, error) {
	r, id, ok := strings.Cut(s, ".")
	rev, err1 := strconv.ParseUint(r, 10, 64)
	u, err2 := uuid.Parse(id)
	if !ok || err1 != nil || err2 != nil {
		return 0, uuid.UUID{}, errorf(core.CodeInvalid, "malformed cursor")
	}
	return rev, u, nil
}

func (p *Plugin) worldTree(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.TreeParams](params)
	if err != nil {
		return nil, err
	}
	limit := p.limits.MaxTreePage
	if prm.Limit > 0 {
		limit = min(prm.Limit, limit)
	}
	var after uuid.UUID
	var cursorRev uint64
	hasCursor := prm.Cursor != ""
	if hasCursor {
		if cursorRev, after, err = parseCursor(prm.Cursor); err != nil {
			return nil, err
		}
	}
	// Leave room for the envelope under the response cap.
	budget := p.limits.MaxResponseBytes - 4096
	res := &agent.TreeResult{Entities: []agent.Entity{}}
	err = p.do(ctx, func() error {
		_, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		res.Revision = ws.rev
		if hasCursor && cursorRev != ws.rev {
			return &apiError{code: core.CodeConflict, rev: ws.rev,
				msg: fmt.Sprintf("the cursor is from revision %d; the world is at %d: start again", cursorRev, ws.rev)}
		}
		mask, err := ws.mask(prm.Components)
		if err != nil {
			return err
		}
		ids := prm.IDs
		if len(ids) > 0 {
			ids = slices.Clone(ids)
			slices.SortFunc(ids, uuid.UUID.Compare)
			ids = slices.Compact(ids)
			for _, id := range ids {
				if !ws.ents.Has(id) {
					return &apiError{code: core.CodeNotFound, rev: ws.rev, msg: fmt.Sprintf("entity %s does not exist", id)}
				}
			}
		}
		res.Total = ws.ents.Len()
		size := 0
		var last uuid.UUID
		visit := func(id uuid.UUID) bool {
			if len(res.Entities) >= limit || size >= budget {
				res.Truncated = true
				res.NextCursor = makeCursor(ws.rev, last)
				return false
			}
			e, n := ws.entity(id, mask)
			res.Entities = append(res.Entities, e)
			size += n
			last = id
			return true
		}
		if len(ids) > 0 {
			for _, id := range ids {
				if id.Compare(after) > 0 && !visit(id) {
					break
				}
			}
		} else {
			findFilter{}.candidates(ws.ents, after, visit)
		}
		return nil
	})
	return res, err
}

// entity returns one entity for world.tree and an estimate of its JSON
// size.
func (ws *worldState) entity(id uuid.UUID, mask []*core.ComponentSchema) (agent.Entity, int) {
	rev, _ := ws.ents.EntityRevision(id)
	e := agent.Entity{ID: id, Parent: ws.ents.Parent(id), Revision: rev}
	if name := ws.ents.Name(id); name != "" {
		e.Name = untrusted(name, "entity.name")
	}
	size := 160 + len(e.Name.Text)
	comps := ws.ents.Components(id)
	e.Components = make([]string, 0, len(comps))
	for _, cid := range comps {
		name, _ := ws.names(cid, 0)
		e.Components = append(e.Components, name)
		size += len(name) + 3
	}
	for _, s := range mask {
		if !slices.Contains(comps, s.ID) {
			continue
		}
		vals := make(map[string]json.RawMessage, len(s.Fields))
		for i := range s.Fields {
			f := &s.Fields[i]
			v, err := ws.ents.ReadField(core.FieldRef{Entity: id, Component: s.ID, Field: f.ID})
			if err != nil {
				continue
			}
			raw := encodeValue(v)
			vals[f.Name] = raw
			size += len(f.Name) + len(raw) + 4
		}
		if e.Values == nil {
			e.Values = make(map[string]map[string]json.RawMessage, len(mask))
		}
		e.Values[s.Name] = vals
	}
	return e, size
}

func (p *Plugin) worldDiff(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.DiffParams](params)
	if err != nil {
		return nil, err
	}
	limit := p.limits.MaxDiffChanges
	if prm.Limit > 0 {
		limit = min(prm.Limit, limit)
	}
	res := &agent.DiffResult{Changes: []agent.Change{}}
	err = p.do(ctx, func() error {
		_, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		res.Revision = ws.rev
		if prm.Since > ws.rev {
			return &apiError{code: core.CodeInvalid, rev: ws.rev, msg: fmt.Sprintf("since %d is ahead of the world's revision %d", prm.Since, ws.rev)}
		}
		if prm.Since < ws.floor {
			res.ResyncRequired = true
			return nil
		}
		i, _ := slices.BinarySearchFunc(ws.log, prm.Since+1, func(ch agent.Change, r uint64) int {
			return int(min(max(int64(ch.Revision)-int64(r), -1), 1))
		})
		for ; i < len(ws.log); i++ {
			ch := ws.log[i]
			// Stop at a revision boundary, so a continued diff (since =
			// the last revision returned) misses nothing.
			if len(res.Changes) >= limit && ch.Revision != res.Changes[len(res.Changes)-1].Revision {
				res.Truncated = true
				break
			}
			res.Changes = append(res.Changes, ch)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Leave room for the envelope under the response cap.
	budget, start := p.limits.MaxResponseBytes-4096, 0
	for i, ch := range res.Changes {
		if ch.Revision != res.Changes[start].Revision {
			start = i
		}
		raw, err := json.Marshal(ch)
		if err != nil {
			return nil, errorf(core.CodeInternal, "encoding a change failed: %v", err)
		}
		if budget -= len(raw) + 1; budget < 0 {
			// A first revision that never fits is as good as compacted.
			res.Changes, res.Truncated, res.ResyncRequired = res.Changes[:start], start > 0, start == 0
			break
		}
	}
	return res, nil
}
