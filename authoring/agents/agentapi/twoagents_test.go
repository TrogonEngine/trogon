//go:build agentapi

package agentapi_test

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// TestTwoAgentsTwoSubScenes (§13 M5 exit gate): two agents, each scoped to
// a sub-scene of its own, work at the same time. Each forks its
// sub-scene, edits the copy and merges it, five rounds over, with neither
// ever getting busy, and both sub-scenes end with every round's work.
// Neither can write the other's sub-scene.
func TestTwoAgentsTwoSubScenes(t *testing.T) {
	tokens := []agentapi.Token{
		{AgentID: "a", Token: tokenA, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeSim, agent.EditScope("room7.scene")}},
		{AgentID: "b", Token: tokenB, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeSim, agent.EditScope("room8.scene")}},
	}
	h := newHarness(t, agentapi.Config{Tokens: tokens}, store.NewPlugin())
	root := t.TempDir()
	docs := map[string]*document.Document{}
	for _, name := range []string{"room7.scene", "room8.scene"} {
		scene := `{"schema_version":1,"entities":[{"id":"` + wsDoor + `","components":{"world.transform":{"position":[1,0,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}}]}`
		if err := os.WriteFile(filepath.Join(root, name), []byte(scene), 0o600); err != nil {
			t.Fatal(err)
		}
		onApp(t, h, func() {
			d, err := document.Open(h.app, root, name, false)
			if err != nil {
				t.Error(err)
			}
			docs[name] = d
		})
	}
	if t.Failed() {
		t.FailNow()
	}
	a, b := h.session("a", tokenA), h.session("b", tokenB)
	a.fail(agent.MethodWorkspaceFork, agent.ForkParams{World: "edit:room8.scene", Workspace: "ws:x"}, core.CodeDenied)
	b.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room7.scene", Commands: []agent.BatchCommand{setDoor(9)}}, core.CodeDenied)

	const rounds = 5
	var wg sync.WaitGroup
	work := func(c *client, doc string, base float32) {
		defer wg.Done()
		for i := range rounds {
			ws := fmt.Sprintf("ws:%s-%d", doc[:5], i)
			c.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: "edit:" + doc, Workspace: ws}, nil)
			c.ok(agent.MethodCmdBatch, agent.BatchParams{World: ws, Commands: []agent.BatchCommand{setDoor(base + float32(i))}}, nil)
			var m agent.MergeResult
			c.ok(agent.MethodWorkspaceMerge, agent.MergeParams{World: ws, IdempotencyKey: ws, Discard: true}, &m)
			if !m.Applied || len(m.Conflicts) != 0 {
				t.Errorf("%s round %d: merge %+v", doc, i, m)
			}
		}
	}
	wg.Add(2)
	go work(a, "room7.scene", 70)
	go work(b, "room8.scene", 80)
	wg.Wait()
	if x := doorX(t, h, docs["room7.scene"]); x != 70+rounds-1 {
		t.Errorf("room 7 door at %v, want %v", x, 70+rounds-1)
	}
	if x := doorX(t, h, docs["room8.scene"]); x != 80+rounds-1 {
		t.Errorf("room 8 door at %v, want %v", x, 80+rounds-1)
	}
}
