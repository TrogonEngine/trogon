//go:build agentapi

package agentapi

// The audit record (blueprint §10, "an append-only audit log of every
// call"): every call, answered or refused, makes one CallRecord. It is
// written as one JSON line to Config.Audit (the rotating .engine/audit/
// log, auditlog.go) and handed to Config.OnCall, on the calling
// connection's goroutine. A mutating call's record names its world,
// batch, the revision before and after, and the counts it created,
// changed and deleted. Records hold no parameters, so no token reaches
// them; a malformed request or an unknown method is recorded as method
// "unknown".

import (
	"encoding/json"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// CallRecord is one answered call.
type CallRecord struct {
	Time     time.Time      `json:"time"`
	Session  uint32         `json:"session,omitempty"`
	AgentID  string         `json:"agent,omitempty"`
	Method   string         `json:"method"`
	World    string         `json:"world,omitempty"`
	Code     core.ErrorCode `json:"code,omitempty"` // "" for a success
	Duration time.Duration  `json:"duration_ns"`
	Mutates  bool           `json:"mutates,omitempty"`

	// For an applied change: the batch (cmd.batch's batch, 0 otherwise),
	// the world revision before and after, and the entities created and
	// deleted and the fields changed.
	Batch     uint64 `json:"batch,omitempty"`
	RevBefore uint64 `json:"rev_before,omitempty"`
	RevAfter  uint64 `json:"rev_after,omitempty"`
	Created   int    `json:"created,omitempty"`
	Changed   int    `json:"changed,omitempty"`
	Deleted   int    `json:"deleted,omitempty"`
}

// logCall writes r to the audit log and hands it to Config.OnCall. A log
// that fails is reported once, until it takes a record again.
func (c *conn) logCall(r CallRecord) {
	if w := c.p.cfg.Audit; w != nil {
		b, _ := json.Marshal(r)
		c.p.auditMu.Lock()
		_, err := w.Write(append(b, '\n'))
		first := err != nil && !c.p.auditFail
		c.p.auditFail = err != nil
		c.p.auditMu.Unlock()
		if first {
			c.p.log.Error("agentapi: writing the audit log", "err", err)
		}
	}
	if fn := c.p.cfg.OnCall; fn != nil {
		fn(r)
	}
}

// unknownRecord is the record of a request that names no known method.
func (c *conn) unknownRecord(start time.Time, err error) CallRecord {
	r := CallRecord{Time: start, Method: "unknown", Code: core.CodeOf(err), Duration: c.p.now().Sub(start)}
	if c.sess != nil {
		r.Session, r.AgentID = c.sess.id, c.sess.agentID
	}
	return r
}

// callRecord builds an answered call's record.
func (c *conn) callRecord(start time.Time, m agent.MethodInfo, params json.RawMessage, result any, err error) CallRecord {
	r := CallRecord{Time: start, Method: m.Name, Code: core.CodeOf(err), Duration: c.p.now().Sub(start), Mutates: m.Mutates}
	if c.sess != nil {
		r.Session, r.AgentID = c.sess.id, c.sess.agentID
	}
	// The world is named only once the call has succeeded on it: a
	// refused call's world may be any text, a token included.
	var w agent.WorldParams
	if err == nil && json.Unmarshal(params, &w) == nil {
		r.World = w.World
	}
	if err == nil {
		if t, ok := result.(*agent.SelectionTransformResult); ok {
			result = &t.BatchResult
		}
		switch res := result.(type) {
		case *agent.BatchResult:
			if res.Applied && !res.DryRun && !res.Replayed {
				r.Batch, r.RevAfter, r.RevBefore = res.Batch, res.Revision, res.Revision-min(res.Revision, 1)
				r.Created, r.Deleted, r.Changed = res.Spawned, res.Despawned, res.Fields
			}
		case *agent.MergeResult:
			if res.Applied && !res.Replayed {
				r.RevAfter, r.RevBefore, r.Changed = res.Revision, res.Revision-min(res.Revision, 1), res.Fields
			}
		case *agent.SceneReloadResult:
			if res.Reloaded {
				r.RevAfter, r.RevBefore = res.Revision, res.Revision-min(res.Revision, 1)
			}
		}
	}
	return r
}
