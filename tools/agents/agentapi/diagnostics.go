//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// maxDiagnostics caps one world.diagnostics answer.
const maxDiagnostics = 1000

// worldDiagnostics serves world.diagnostics (blueprint §10, §15.7): what
// the world kept or repaired instead of failing.
//
//   - The prefab diagnostics of the scene the world was last built from
//     (world.PrefabDiagnosticsOf, set by the world plugin from the baked
//     scene): orphaned overrides and removals, kept in the scene and not
//     applied, and children re-homed to the instance root. They describe
//     the scene as it was loaded; batches since then do not change them.
//   - The shear_residual of the last keep_world reparent of each entity
//     that still exists, whose world placement a translate-rotate-scale
//     could not hold exactly. A later reparent of the entity replaces it.
func (p *Plugin) worldDiagnostics(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.DiagnosticsParams](params)
	if err != nil {
		return nil, err
	}
	if prm.Limit < 0 {
		return nil, errorf(core.CodeInvalid, "limit must not be negative")
	}
	limit := maxDiagnostics
	if prm.Limit > 0 {
		limit = min(limit, prm.Limit)
	}
	res := &agent.DiagnosticsResult{Diagnostics: []agent.Diagnostic{}}
	err = p.do(ctx, func() error {
		w, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		res.Revision = ws.rev
		var all []agent.Diagnostic
		if pd, ok := world.PrefabDiagnosticsOf(w); ok {
			for _, d := range pd.List {
				all = append(all, agent.Diagnostic{Kind: d.Kind, Entity: d.Entity, Instance: d.Instance, Scene: pd.Scene,
					Detail: untrusted(d.Detail, "scene")})
			}
		}
		ids := make([]uuid.UUID, 0, len(ws.shear))
		for id := range ws.shear {
			ids = append(ids, id)
		}
		slices.SortFunc(ids, uuid.UUID.Compare)
		for _, id := range ids {
			if ws.ents.Has(id) {
				all = append(all, ws.shear[id])
			}
		}
		if len(all) > limit {
			all, res.Truncated = all[:limit], true
		}
		res.Diagnostics = append(res.Diagnostics, all...)
		return nil
	})
	return res, err
}

// noteShear records the shear residuals of an applied batch: every
// reparent clears its entity's old one, and every shear_residual warning
// is kept, under the batch that made it.
func (ws *worldState) noteShear(ops []structOp, warns []agent.Warning, batch uint64) {
	for _, op := range ops {
		if op.op == agent.OpReparent || op.op == agent.OpDespawn {
			delete(ws.shear, op.entity)
		}
	}
	for _, x := range warns {
		if x.Code != agent.DiagShearResidual {
			continue
		}
		if ws.shear == nil {
			ws.shear = map[uuid.UUID]agent.Diagnostic{}
		}
		ws.shear[x.Entity] = agent.Diagnostic{Kind: x.Code, Entity: x.Entity, Size: x.Size, Batch: batch,
			Detail: agent.Text{Text: x.Detail, Source: "engine"}}
	}
}
