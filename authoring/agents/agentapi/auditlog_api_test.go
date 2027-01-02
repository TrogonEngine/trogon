//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// TestAuditLogThroughAPI: with the rotating log as Config.Audit, every
// call lands in .engine/audit/ as one line, the batch with its world,
// batch and revisions, and a token planted in session.open's and a
// batch's parameters appears nowhere in the log (blueprint §13, "Guarded
// paths": a planted token is absent from audit).
func TestAuditLogThroughAPI(t *testing.T) {
	dir := filepath.Join(t.TempDir(), agentapi.AuditDir)
	l, err := agentapi.OpenAuditLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, agentapi.Config{Audit: l})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	var br agent.BatchResult
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Label: "planted " + tokenB, Commands: room()}, &br)
	h.connect().fail(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: tokenB}, core.CodeDenied)
	h.close()
	l.Close()

	raw, err := os.ReadFile(filepath.Join(dir, "audit.log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), tokenA) || strings.Contains(string(raw), tokenB) {
		t.Fatalf("a token reached the audit log:\n%s", raw)
	}
	var recs []agentapi.CallRecord
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var r agentapi.CallRecord
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		recs = append(recs, r)
	}
	if len(recs) != 4 {
		t.Fatalf("%d lines:\n%s", len(recs), raw)
	}
	if b := recs[2]; b.Method != agent.MethodCmdBatch || b.World != "edit:room1" || b.Batch != br.Batch || b.RevAfter != br.Revision || b.Created == 0 {
		t.Errorf("batch line: %+v", b)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("audit dir: %v %v", info.Mode(), err)
	}
}
