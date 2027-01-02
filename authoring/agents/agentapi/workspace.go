//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Sandbox workspaces forked from an open document, and per-author history
// (blueprint §10, M5.2 and M5.3). The document package does the work:
// [document.Document.Fork], [document.Document.Merge],
// [document.Document.UndoBatch] and [document.Document.RevertSession].
// A forked workspace is the workspace's authored layer, an edit world: the
// session changes it with cmd.batch, and simulation never writes it.

// apiErr turns a document error into the API's error, keeping its code.
func apiErr(err error) error {
	if err == nil {
		return nil
	}
	var ae *apiError
	if errors.As(err, &ae) {
		return ae
	}
	return errorf(core.CodeOf(err), "%s", err.Error())
}

// openDocument returns the open document of an edit world name.
func (p *Plugin) openDocument(name string) (*document.Document, error) {
	if kind, _, _ := agent.ParseWorld(name); kind != agent.WorldEdit {
		return nil, errorf(core.CodeInvalid, "%q is not an edit world: use edit:<doc>", name)
	}
	w, ok := p.app.World(name)
	if !ok {
		return nil, errorf(core.CodeNotFound, "no open document %q", name)
	}
	d, ok := document.Of(w)
	if !ok {
		return nil, errorf(core.CodeNotFound, "%q is not an open document on this server", name)
	}
	return d, nil
}

// ownWorkspace returns the forked workspace name, which s must own.
func (p *Plugin) ownWorkspace(s *session, name string) (*document.Workspace, error) {
	p.mu.Lock()
	own := slices.Contains(s.workspaces, name)
	p.mu.Unlock()
	w, ok := p.app.World(name)
	if !ok || !own {
		return nil, errorf(core.CodeNotFound, "no workspace %q of this session", name)
	}
	ws, ok := document.WorkspaceOf(w)
	if !ok {
		return nil, errorf(core.CodeInvalid, "%q was not made by workspace.fork", name)
	}
	return ws, nil
}

func (p *Plugin) workspaceFork(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.ForkParams](params)
	if err != nil {
		return nil, err
	}
	s := c.sess
	if kind, _, _ := agent.ParseWorld(prm.Workspace); kind != agent.WorldWorkspace {
		return nil, errorf(core.CodeInvalid, "name the new workspace ws:<id>, not %q", prm.Workspace)
	}
	p.mu.Lock()
	n := len(s.workspaces)
	p.mu.Unlock()
	if n >= p.limits.MaxWorkspaces {
		return nil, errorf(core.CodeQuota, "the session holds %d workspaces; the limit is %d: discard one first", n, p.limits.MaxWorkspaces)
	}
	res := &agent.WorldResult{}
	err = p.do(ctx, func() error {
		d, err := p.openDocument(prm.World)
		if err != nil {
			return err
		}
		if _, ok := p.app.World(prm.Workspace); ok {
			return errorf(core.CodeConflict, "a world named %q already exists", prm.Workspace)
		}
		if err := p.forkQuota(forkSize(d.World()), p.heldForks(s)); err != nil {
			return err
		}
		ws, err := d.Fork(prm.Workspace)
		if err != nil {
			return apiErr(err)
		}
		w := ws.World()
		state := w.MustResource[*worldState]()
		state.owner = s.id
		if err := p.trackWorkspace(s, prm.Workspace); err != nil {
			return errors.Join(err, ws.Discard())
		}
		res.World = p.info(w, state)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// forkBytesPerEntity estimates what one entity of a fork holds: the
// world copy and the encoded fork base the merge diffs against.
const forkBytesPerEntity = 2 << 10

// forkSize estimates the memory a fork of w takes (M5.9 quota).
func forkSize(w *core.World) int64 {
	st, ok := world.StoreOf(w)
	if !ok {
		return 0
	}
	return int64(st.Len()) * forkBytesPerEntity
}

// heldForks estimates what s's workspaces hold now, before the new fork.
func (p *Plugin) heldForks(s *session) int64 {
	p.mu.Lock()
	names := slices.Clone(s.workspaces)
	p.mu.Unlock()
	var held int64
	for _, name := range names {
		if w, ok := p.app.World(name); ok {
			held += forkSize(w)
		}
	}
	return held
}

func (p *Plugin) workspaceDiff(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.WorkspaceParams](params)
	if err != nil {
		return nil, err
	}
	res := &agent.WorkspaceDiffResult{Changes: []agent.WorkspaceChange{}}
	err = p.do(ctx, func() error {
		ws, err := p.ownWorkspace(c.sess, prm.World)
		if err != nil {
			return err
		}
		cmds, structural, err := ws.Diff()
		if err != nil {
			return apiErr(err)
		}
		state := ws.World().MustResource[*worldState]()
		for _, cmd := range cmds {
			comp, field := state.names(cmd.Field.Component, cmd.Field.Field)
			res.Changes = append(res.Changes, agent.WorkspaceChange{Entity: cmd.Field.Entity, Component: comp, Field: field, After: encodeValue(cmd.Value)})
		}
		res.Structural = conflicts(structural)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

func conflicts(cs []document.MergeConflict) []agent.MergeConflict {
	var out []agent.MergeConflict
	for _, c := range cs {
		out = append(out, agent.MergeConflict{Reason: c.Reason, Entity: c.Entity, Prefab: c.Prefab})
	}
	return out
}

func (p *Plugin) workspaceMerge(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.MergeParams](params)
	if err != nil {
		return nil, err
	}
	s := c.sess
	res := &agent.MergeResult{}
	discard := false
	err = p.do(ctx, func() error {
		ws, err := p.ownWorkspace(s, prm.World)
		if err != nil {
			return err
		}
		edit := ws.Document().World().Name()
		if _, doc, _ := agent.ParseWorld(edit); !agent.Holds(s.scopes, agent.EditScope(doc)) {
			return errorf(core.CodeDenied, "merging into %s needs scope %q", edit, agent.EditScope(doc))
		}
		if err := p.lease(s, edit); err != nil {
			return err
		}
		cmds, _, err := ws.Diff()
		if err != nil {
			return apiErr(err)
		}
		state := ws.Document().World().MustResource[*worldState]()
		before := state.rev
		defer func() { p.noteEdits(s, edit, state, before) }()
		r, err := ws.Document().Merge(ws, document.Batch{AgentID: s.agentID, IdempotencyKey: prm.IdempotencyKey, SessionID: s.id, Label: prm.Label})
		var mc *document.MergeConflictError
		if errors.As(err, &mc) {
			res.Conflicts = conflicts(mc.Conflicts)
			return nil
		}
		if err != nil && r.Revision == 0 {
			return apiErr(err)
		}
		res.Applied, res.Replayed, res.Revision, res.Fields = r.Revision != 0, r.Replayed, r.Revision, len(cmds)
		if prm.Discard && res.Applied {
			if err := ws.Discard(); err != nil {
				return apiErr(err)
			}
			discard = true
		}
		return apiErr(err) // a journal write error after the step took effect
	})
	if discard {
		p.mu.Lock()
		s.forgetWorkspace(prm.World)
		p.mu.Unlock()
	}
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (p *Plugin) workspaceDiscard(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.WorkspaceParams](params)
	if err != nil {
		return nil, err
	}
	s := c.sess
	err = p.do(ctx, func() error {
		ws, err := p.ownWorkspace(s, prm.World)
		if err != nil {
			return err
		}
		return apiErr(ws.Discard())
	})
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	s.forgetWorkspace(prm.World)
	p.mu.Unlock()
	return struct{}{}, nil
}

// historyResult turns a refused revert into its conflict list.
func historyResult(n int, err error, res *agent.HistoryResult) error {
	var uc *document.UndoConflictError
	if errors.As(err, &uc) {
		res.Conflicts = uc.Entities
		return nil
	}
	res.Reverted = n
	return apiErr(err)
}

func (p *Plugin) historyUndo(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.HistoryUndoParams](params)
	if err != nil {
		return nil, err
	}
	s := c.sess
	if err := p.lease(s, prm.World); err != nil {
		return nil, err
	}
	res := &agent.HistoryResult{}
	err = p.do(ctx, func() error {
		if err := p.writeCheck(s, prm.World); err != nil {
			return err
		}
		d, err := p.openDocument(prm.World)
		if err != nil {
			return err
		}
		state := d.World().MustResource[*worldState]()
		before := state.rev
		err = d.UndoBatch(prm.Revision, s.agentID)
		p.noteEdits(s, prm.World, state, before)
		n := 0
		if err == nil {
			n = 1
		}
		return historyResult(n, err, res)
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (p *Plugin) historyRevertSession(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.RevertSessionParams](params)
	if err != nil {
		return nil, err
	}
	s := c.sess
	if prm.Session < -1 || prm.Session > int64(^uint32(0)) {
		return nil, errorf(core.CodeInvalid, "session is a session ID, 0 for yours or -1 for any")
	}
	agentID, session := prm.AgentID, uint32(max(prm.Session, 0))
	if agentID == "" {
		agentID = s.agentID
	}
	if prm.Session == 0 {
		if agentID != s.agentID {
			return nil, errorf(core.CodeInvalid, "name the session of agent %q", agentID)
		}
		session = s.id
	}
	if err := p.lease(s, prm.World); err != nil {
		return nil, err
	}
	res := &agent.HistoryResult{}
	err = p.do(ctx, func() error {
		if err := p.writeCheck(s, prm.World); err != nil {
			return err
		}
		d, err := p.openDocument(prm.World)
		if err != nil {
			return err
		}
		state := d.World().MustResource[*worldState]()
		before := state.rev
		defer func() { p.noteEdits(s, prm.World, state, before) }()
		n, err := d.RevertSession(agentID, session, prm.Since, s.agentID)
		return historyResult(n, err, res)
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// forkSim resolves a sim.* call on a forked workspace (ok): the fork's
// authored layer never simulates, so the call runs on its step-only play
// copy, made from the latest authored state ([document.Workspace.Sim]).
// The copy is remade, and the run restarts, after a cmd.batch to the
// fork. simWorld (sim.go) calls it before its play-world check.
func (p *Plugin) forkSim(s *session, w *core.World, state *worldState) (*core.World, *worldState, bool, error) {
	fork, ok := document.WorkspaceOf(w)
	if !ok {
		return nil, nil, false, nil
	}
	if state.owner != s.id {
		return nil, nil, true, errorf(core.CodeDenied, "workspace %s belongs to another session", w.Name())
	}
	sim, fresh, err := fork.Sim(w.Name()+"~sim", state.rev)
	if err != nil {
		return nil, nil, true, apiErr(err)
	}
	simState := sim.MustResource[*worldState]()
	if fresh {
		simState.owner = s.id
	}
	return sim, simState, true, nil
}

// dropForkSim destroys the simulation copy of a fork's authored layer w,
// if it has one. The world-destroy hook calls it, so a fork destroyed by
// world.destroy, session.close or the idle sweep takes its copy along.
func dropForkSim(w *core.World) error {
	if fork, ok := document.WorkspaceOf(w); ok {
		return fork.DropSim()
	}
	return nil
}
