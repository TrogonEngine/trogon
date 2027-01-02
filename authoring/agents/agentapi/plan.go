//go:build agentapi

package agentapi

import (
	"crypto/sha256"
	"encoding/json"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// Plan tokens for large deletes (blueprint §10, M5.3). A cmd.batch that
// deletes more than [document.PlanDeleteLimit] entities applies only with
// the plan_token a dry run of the same batch returned; see
// [document.Plans] for what invalidates one.

// plans returns the server's outstanding tokens, on the App goroutine.
func (p *Plugin) plans() *document.Plans {
	if p.planTokens.Now == nil {
		p.planTokens.Now = p.now
	}
	return &p.planTokens
}

// planGate runs before a batch changes anything. A dry run of a batch that
// needs a plan gets a token; the batch itself must redeem one.
func (p *Plugin) planGate(ws *worldState, comp *compiled, prm *agent.BatchParams, res *agent.BatchResult) error {
	deleted, reads := planReads(ws, comp)
	if !document.NeedsPlan(deleted, 0) {
		return nil
	}
	plan := *prm
	plan.DryRun, plan.PlanToken, plan.IdempotencyKey = false, "", ""
	b, err := json.Marshal(plan)
	if err != nil {
		return errorf(core.CodeInternal, "plan digest: %v", err)
	}
	digest := sha256.Sum256(b)
	if prm.DryRun {
		tok, err := p.plans().Mint(digest, reads, ws.ents)
		if err != nil {
			return errorf(core.CodeInternal, "plan token: %v", err)
		}
		res.PlanToken = tok
		return nil
	}
	if prm.PlanToken == "" {
		return errorf(core.CodeInvalid, "the batch deletes %d entities, more than %d: send it with dry_run first, then again with the plan_token it returns", deleted, document.PlanDeleteLimit)
	}
	return apiErr(p.plans().Redeem(prm.PlanToken, digest, reads, ws.ents))
}

// planReads counts the entities the batch deletes and returns its read set:
// those entities and the existing ones it writes. It follows the parents
// through the batch's own commands, because a despawn takes what an earlier
// reparent put below it.
func planReads(ws *worldState, comp *compiled) (int, []uuid.UUID) {
	seen := make(map[uuid.UUID]bool)
	var out []uuid.UUID
	add := func(id uuid.UUID) {
		if seen[id] {
			return
		}
		seen[id] = true
		if _, err := ws.ents.EntityRevision(id); err == nil {
			out = append(out, id)
		}
	}
	if comp.despawned > 0 {
		parents := make(map[uuid.UUID]uuid.UUID)
		children := make(map[uuid.UUID]map[uuid.UUID]bool)
		hang := func(id, parent uuid.UUID) {
			delete(children[parents[id]], id)
			parents[id] = parent
			if children[parent] == nil {
				children[parent] = make(map[uuid.UUID]bool)
			}
			children[parent][id] = true
		}
		ws.ents.Each(func(id uuid.UUID) bool {
			hang(id, parentLink(ws.ents, id))
			return true
		})
		for _, op := range comp.structural {
			switch op.op {
			case agent.OpSpawn, agent.OpReparent:
				hang(op.entity, op.parent)
			case agent.OpDespawn:
				gone := []uuid.UUID{op.entity}
				for i := 0; i < len(gone); i++ {
					below := children[gone[i]]
					delete(children, gone[i]) // ends a parent cycle too
					for id := range below {
						gone = append(gone, id)
					}
				}
				for _, id := range gone {
					delete(children[parents[id]], id)
					delete(parents, id)
					add(id)
				}
			}
		}
	}
	deleted := len(out)
	for _, c := range comp.sets {
		add(c.Field.Entity)
	}
	return deleted, out
}
