//go:build agentapi

package agentapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// TestOnCallRecordsEveryCall: the call hook sees every call, a failure
// with its code, and a batch with its world, batch, revisions and counts,
// and never the token.
func TestOnCallRecordsEveryCall(t *testing.T) {
	var mu sync.Mutex
	var recs []agentapi.CallRecord
	h := newHarness(t, agentapi.Config{OnCall: func(r agentapi.CallRecord) { mu.Lock(); recs = append(recs, r); mu.Unlock() }})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	var br agent.BatchResult
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: room()}, &br)
	c.fail(agent.MethodWorldTree, agent.TreeParams{World: "edit:none"}, core.CodeNotFound)
	h.connect().fail(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: tokenB}, core.CodeDenied)
	if r := c.call("no.such_"+tokenA, struct{}{}); r.Error == nil {
		t.Fatal("an unknown method succeeded")
	}
	if r := c.raw([]byte("{not json\n")); r.Error == nil {
		t.Fatal("malformed JSON succeeded")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(recs) != 7 || recs[5].Method != "unknown" || recs[6].Method != "unknown" || recs[5].Code != core.CodeInvalid {
		t.Fatalf("%d records: %+v", len(recs), recs)
	}
	b := recs[2]
	if b.Method != agent.MethodCmdBatch || b.World != "edit:room1" || !b.Mutates || b.Batch != br.Batch || b.RevAfter != br.Revision ||
		b.RevBefore != br.Revision-1 || b.Created != len(room()) || b.Session == 0 || b.AgentID != "a" {
		t.Errorf("batch record: %+v (result %+v)", b, br)
	}
	if recs[3].Code != core.CodeNotFound || recs[4].Code != core.CodeDenied || recs[4].Method != agent.MethodSessionOpen {
		t.Errorf("failures: %+v %+v", recs[3], recs[4])
	}
	raw, _ := json.Marshal(recs)
	if strings.Contains(string(raw), tokenA) || strings.Contains(string(raw), tokenB) {
		t.Error("a record holds a token")
	}
}

// failingLog refuses the audit records while broken.
type failingLog struct{ broken bool }

func (l *failingLog) Write(b []byte) (int, error) {
	if l.broken {
		return 0, errors.New("no space left")
	}
	return len(b), nil
}

// TestFailingAuditLogIsReported: calls that leave no audit record are not
// silent, and one failure is one line.
func TestFailingAuditLogIsReported(t *testing.T) {
	audit, logs := &failingLog{}, &bytes.Buffer{}
	h := newHarness(t, agentapi.Config{Audit: audit, Logger: slog.New(slog.NewTextHandler(logs, nil))})
	c := h.session("a", tokenA)
	for i, broken := range []bool{false, true, true, false, true, true} {
		audit.broken = broken
		c.ok(agent.MethodWorldList, struct{}{}, nil)
		if want, got := []int{0, 1, 1, 1, 2, 2}[i], strings.Count(logs.String(), "no space left"); got != want {
			t.Fatalf("step %d: %d lines, want %d:\n%s", i, got, want, logs)
		}
	}
}
