//go:build agentapi

package agentapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/testing/playtest"
)

const tokenW = "token-wwwwwwwwwwwwwwww"

type scenarioResult struct {
	Case   playtest.Case   `json:"case"`
	Fault  *playtest.Fault `json:"fault"`
	Passed bool            `json:"passed"`
}

// testSuite is a scenario game: a scenario is {"ticks": n, "mutation": m}.
// A negative tick count fails; the mutation is detected when it is "break".
func testSuite() playtest.Suite[map[string]any] {
	return playtest.Suite[map[string]any]{
		Parse: func(r io.Reader) (map[string]any, error) {
			var v map[string]any
			err := json.NewDecoder(r).Decode(&v)
			return v, err
		},
		Simulate: func(_ context.Context, v map[string]any, c *playtest.Case) error {
			n, _ := v["ticks"].(float64)
			c.Step, c.Tick = 1, uint64(max(n, 0))
			if n < 0 {
				return errors.New("negative ticks")
			}
			return nil
		},
		CheckFault: func(_ context.Context, v map[string]any) playtest.Fault {
			switch v["mutation"] {
			case "break":
				return playtest.Fault{Status: playtest.Detected, Hook: "break"}
			case nil:
				return playtest.Fault{Status: playtest.Skipped, Detail: "no mutation"}
			}
			return playtest.Fault{Status: playtest.Failed, Detail: "the route still passes"}
		},
	}
}

func scenarioHarness(t *testing.T) (*client, string) {
	t.Helper()
	dir := t.TempDir()
	suite := testSuite()
	run := func(ctx context.Context, name string, data []byte, fault bool) (playtest.Case, *playtest.Fault, error) {
		s := suite
		if !fault {
			s.CheckFault = nil
		}
		if strings.Contains(string(data), "host-error") {
			return playtest.Case{}, nil, errors.New("host refused")
		}
		return s.RunData(ctx, name, data)
	}
	tokens := append(testTokens(), agentapi.Token{AgentID: "w", Token: tokenW, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeFiles}})
	h := newHarness(t, agentapi.Config{Tokens: tokens, Scenarios: &agentapi.Scenarios{Dir: dir, Run: run}})
	return h.session("w", tokenW), dir
}

func TestTestRun(t *testing.T) {
	c, dir := scenarioHarness(t)
	for name, body := range map[string]string{"ok": `{"ticks":5,"mutation":"break"}`, "bad": `{"ticks":-1}`} {
		if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("ok.json", filepath.Join(dir, "link.json")); err != nil {
		t.Fatal(err)
	}

	var out struct{ Results []scenarioResult }
	c.ok(agent.MethodTestRun, map[string]any{"names": []string{"ok", "bad", "missing", "link"}, "check_fault": true}, &out)
	if len(out.Results) != 4 {
		t.Fatalf("results %+v", out.Results)
	}
	ok, bad, missing, link := out.Results[0], out.Results[1], out.Results[2], out.Results[3]
	if !ok.Passed || ok.Case.Tick != 5 || ok.Case.ScenarioHash == "" || ok.Fault == nil || ok.Fault.Status != playtest.Detected {
		t.Errorf("ok %+v", ok)
	}
	if bad.Passed || bad.Case.Failure != "negative ticks" || bad.Fault == nil || bad.Fault.Status != playtest.Skipped {
		t.Errorf("bad %+v", bad)
	}
	if missing.Passed || missing.Case.Failure == "" || link.Passed || link.Case.Failure == "" {
		t.Errorf("missing %+v link %+v", missing, link)
	}

	// The same scenario inline gives the same case as the saved file.
	out.Results = nil
	c.ok(agent.MethodTestRun, map[string]any{"scenario": json.RawMessage(`{"ticks":5,"mutation":"break"}`), "name": "ok"}, &out)
	if len(out.Results) != 1 || out.Results[0].Case != ok.Case || out.Results[0].Fault != nil || !out.Results[0].Passed {
		t.Errorf("inline %+v, saved %+v", out.Results, ok)
	}
	out.Results = nil
	c.ok(agent.MethodTestRun, map[string]any{"scenario": json.RawMessage(`{"ticks":2}`)}, &out)
	if len(out.Results) != 1 || out.Results[0].Case.Name != "inline" {
		t.Errorf("unnamed inline %+v", out.Results)
	}

	c.fail(agent.MethodTestRun, map[string]any{}, core.CodeInvalid)
	c.fail(agent.MethodTestRun, map[string]any{"names": []string{"ok"}, "scenario": json.RawMessage(`{}`)}, core.CodeInvalid)
	c.fail(agent.MethodTestRun, map[string]any{"names": []string{"../ok"}}, core.CodeInvalid)
	c.fail(agent.MethodTestRun, map[string]any{"names": make([]string, 65)}, core.CodeQuota)
	c.fail(agent.MethodTestRun, map[string]any{"scenario": json.RawMessage(`"host-error"`)}, core.CodeInvalid)
	c.fail(agent.MethodTestRun, map[string]any{"bogus": 1}, core.CodeInvalid)
}

func TestTestSave(t *testing.T) {
	c, dir := scenarioHarness(t)
	good := json.RawMessage(`{"ticks":7,"mutation":"break"}`)
	var saved struct {
		Saved  string
		Result scenarioResult
	}
	c.ok(agent.MethodTestSave, map[string]any{"name": "new", "scenario": good}, &saved)
	b, err := os.ReadFile(filepath.Join(dir, "new.json"))
	if err != nil || string(b) != string(good) || saved.Saved != "new.json" || !saved.Result.Passed {
		t.Fatalf("saved %q %v, %+v", b, err, saved)
	}
	// Run by name, the saved file reports the hash the save reported.
	var out struct{ Results []scenarioResult }
	c.ok(agent.MethodTestRun, map[string]any{"names": []string{"new"}}, &out)
	if out.Results[0].Case.ScenarioHash != saved.Result.Case.ScenarioHash {
		t.Errorf("hash %s, saved %s", out.Results[0].Case.ScenarioHash, saved.Result.Case.ScenarioHash)
	}

	c.fail(agent.MethodTestSave, map[string]any{"name": "new", "scenario": good}, core.CodeConflict)
	c.ok(agent.MethodTestSave, map[string]any{"name": "new", "scenario": json.RawMessage(`{"ticks":8,"mutation":"break"}`), "replace": true}, nil)

	for _, tc := range []struct {
		scenario string
		want     string
	}{
		{`{"ticks":-1,"mutation":"break"}`, "fails at step 1"},
		{`{"ticks":3}`, "skipped"},
		{`{"ticks":3,"mutation":"weak"}`, "failed: the route still passes"},
	} {
		e := c.fail(agent.MethodTestSave, map[string]any{"name": "weak", "scenario": json.RawMessage(tc.scenario)}, core.CodeInvalid)
		if !strings.Contains(e.Message, tc.want) {
			t.Errorf("%s: %q, want %q", tc.scenario, e.Message, tc.want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "weak.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused scenario was written: %v", err)
	}
	c.fail(agent.MethodTestSave, map[string]any{"name": "x/y", "scenario": good}, core.CodeInvalid)
	c.fail(agent.MethodTestSave, map[string]any{"name": "x"}, core.CodeInvalid)
	c.fail(agent.MethodTestSave, map[string]any{"name": "x", "scenario": json.RawMessage(`"host-error"`)}, core.CodeInvalid)
	c.fail(agent.MethodTestSave, map[string]any{"name": 1}, core.CodeInvalid)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temporary file left: %s", e.Name())
		}
	}

	// A file in the way of the temporary name fails the save cleanly.
	if err := os.WriteFile(filepath.Join(dir, ".blocked.json.tmp"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c.fail(agent.MethodTestSave, map[string]any{"name": "blocked", "scenario": good}, core.CodeInternal)
	// The corpus directory gone: the save cannot open it.
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	c.fail(agent.MethodTestSave, map[string]any{"name": "gone", "scenario": good}, core.CodeInternal)
}

func TestTestScenarioAccess(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	a := h.session("a", tokenA)
	a.fail(agent.MethodTestRun, map[string]any{"scenario": json.RawMessage(`{}`)}, core.CodeNotFound)
	// test.save needs the files scope.
	a.fail(agent.MethodTestSave, map[string]any{"name": "x", "scenario": json.RawMessage(`{}`)}, core.CodeDenied)

	tokens := append(testTokens(), agentapi.Token{AgentID: "w", Token: tokenW, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeFiles}})
	h = newHarness(t, agentapi.Config{Tokens: tokens})
	h.session("w", tokenW).fail(agent.MethodTestSave, map[string]any{"name": "x", "scenario": json.RawMessage(`{}`)}, core.CodeNotFound)
}

// TestTestRunInWorkspace: with world, test.run and test.save run the
// scenario against the workspace's authored content (blueprint §16.8),
// which the host writes out with Scenarios.Snapshot; edits there reach the
// run before any merge, and another session's workspace is refused.
func TestTestRunInWorkspace(t *testing.T) {
	dir := t.TempDir()
	suite := testSuite()
	project := map[string][]byte{"room.scene": []byte("project")}
	var seen [][]byte
	scenarios := &agentapi.Scenarios{
		Dir: dir,
		Run: func(ctx context.Context, name string, data []byte, fault bool) (playtest.Case, *playtest.Fault, error) {
			seen = append(seen, project["room.scene"])
			return suite.RunData(ctx, name, data)
		},
		Snapshot: func(w *core.World) (map[string][]byte, error) {
			st, _ := world.StoreOf(w)
			e, ok := st.Lookup(uuid.MustParse(wsDoor))
			if !ok {
				return nil, errors.New("no door")
			}
			x := st.Get(e, world.TransformComponentID).(*world.Transform).Position[0]
			return map[string][]byte{"room.scene": fmt.Appendf(nil, "%s door x %g", w.Name(), x)}, nil
		},
		RunFiles: func(ctx context.Context, name string, data []byte, fault bool, files map[string][]byte) (playtest.Case, *playtest.Fault, error) {
			seen = append(seen, files["room.scene"])
			s := suite
			if !fault {
				s.CheckFault = nil
			}
			return s.RunData(ctx, name, data)
		},
	}
	files := append(allScopes(), agent.ScopeFiles)
	tokens := []agentapi.Token{{AgentID: "a", Token: tokenA, Scopes: files}, {AgentID: "b", Token: tokenB, Scopes: files}}
	h := newHarness(t, agentapi.Config{Tokens: tokens, Scenarios: scenarios}, store.NewPlugin())
	openDoc(t, h)
	a, b := h.session("a", tokenA), h.session("b", tokenB)
	a.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: "edit:room.scene", Workspace: "ws:a"}, nil)
	a.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:a", Commands: []agent.BatchCommand{setDoor(4)}}, nil)

	scenario := json.RawMessage(`{"ticks":5,"mutation":"break"}`)
	var out struct {
		World   string
		Results []scenarioResult
	}
	a.ok(agent.MethodTestRun, map[string]any{"scenario": scenario, "name": "walk", "world": "ws:a", "check_fault": true}, &out)
	if out.World != "ws:a" || len(out.Results) != 1 || !out.Results[0].Passed {
		t.Fatalf("test.run in ws:a: %+v", out)
	}
	// Without world the project's files run; with it, the workspace's.
	a.ok(agent.MethodTestRun, map[string]any{"scenario": scenario, "name": "walk"}, nil)
	if len(seen) != 2 || string(seen[0]) != "ws:a door x 4" || string(seen[1]) != "project" {
		t.Fatalf("files the runs saw: %q", seen)
	}

	var saved struct{ Saved string }
	a.ok(agent.MethodTestSave, map[string]any{"name": "walk", "scenario": scenario, "world": "ws:a"}, &saved)
	if got, err := os.ReadFile(filepath.Join(dir, "walk.json")); err != nil || saved.Saved != "walk.json" || string(got) != string(scenario) {
		t.Fatalf("test.save in ws:a: %+v %q %v", saved, got, err)
	}
	if string(seen[len(seen)-1]) != "ws:a door x 4" {
		t.Fatalf("test.save ran against %q", seen[len(seen)-1])
	}

	// Only the owner runs in its workspace; edit worlds and unknown
	// workspaces are refused.
	b.fail(agent.MethodTestRun, map[string]any{"scenario": scenario, "world": "ws:a"}, core.CodeDenied)
	b.fail(agent.MethodTestSave, map[string]any{"name": "x", "scenario": scenario, "world": "ws:a"}, core.CodeDenied)
	a.fail(agent.MethodTestRun, map[string]any{"scenario": scenario, "world": "edit:room.scene"}, core.CodeInvalid)
	a.fail(agent.MethodTestRun, map[string]any{"scenario": scenario, "world": "ws:none"}, core.CodeNotFound)
}

// TestTestRunInWorkspaceUnsupported: a host without Snapshot runs
// scenarios against its project files only.
func TestTestRunInWorkspaceUnsupported(t *testing.T) {
	c, _ := scenarioHarness(t)
	c.fail(agent.MethodTestRun, map[string]any{"scenario": json.RawMessage(`{"ticks":1}`), "world": "ws:a"}, core.CodeNotFound)
}
