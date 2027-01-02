package studio

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

func TestAgentPlaytestMCPMenu(t *testing.T) {
	t.Setenv("PATH", "")
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LOCALAPPDATA", cache)
	t.Setenv("HOME", cache)
	root := filepath.Join(t.TempDir(), "game")
	logicCheck(t, project.CreateFrom(root, "Test", "platformer"))
	e, app := openViews(t, root, project.FirstScene)
	defer func() { logicCheck(t, e.tester.close()); logicCheck(t, e.scene.Document.Close()) }()
	if !e.flat {
		e.execute(keyFlat, false)
	}
	e.frameMap(testSize)
	e.openAgentPlaytest()
	e.paint(testSize)
	saveLayer(t, e, "mcp-menu.png")
	for _, provider := range []string{"codex", "claude"} {
		clickField(t, e, "sheet/agent-playtest/"+provider)
		if e.sheet.name != "agent-mcp" || e.tester.cancel != nil {
			t.Fatal(e.sheet)
		}
		e.paint(testSize)
		if got := sheetText(e); !strings.Contains(got, provider+" mcp add") || !strings.Contains(got, "-mcp") {
			t.Fatal(got)
		}
		e.sheet.back()
	}
	s := NewPlaySession(root, project.FirstScene, "2d")
	if s.Publish() == nil {
		t.Fatal("published without playing")
	}
	_, err := s.Step(t.Context(), AgentStep{Action: "right", Ticks: 20, Expect: "moved"})
	logicCheck(t, err)
	r, err := s.Step(t.Context(), AgentStep{Action: "idle", Ticks: 2, Expect: "goal"})
	logicCheck(t, err)
	if r.Failures != 1 || r.Ticks != 22 || r.Findings[0].Unstable {
		t.Fatal(r)
	}
	logicCheck(t, s.Publish())
	e.openAgentPlaytest()
	clickField(t, e, "sheet/agent-playtest/mcp-report")
	if e.tester.last.Ticks != 22 || e.sheet.name != "agent-report" {
		t.Fatal(e.sheet)
	}
	clickField(t, e, "sheet/agent-report/test")
	if len(e.sheet.rows("")) != 2 {
		t.Fatal("missing steps")
	}
	clickField(t, e, "sheet/agent-steps/step-2")
	if e.sheet.name != "agent-finding" || !strings.Contains(e.sheet.title, "22") {
		t.Fatal(e.sheet.name, e.sheet.title)
	}
	e.sheet.back()
	if e.sheet.name != "agent-steps" {
		t.Fatal(e.sheet.name)
	}
	e.sheet.back()
	clickField(t, e, "sheet/foot/Run again")
	until(t, e, app, "replayed MCP trace", func() bool { return e.tester.cancel == nil })
	if e.tester.last.Failures != 1 || e.tester.last.Ticks != 22 || e.scene.Document.Dirty() {
		t.Fatal(e.tester.last)
	}
}

func TestAgentPlaytestMCPConfig(t *testing.T) {
	root := "/tmp/Game's Project"
	cmd, cfg := mcpSetup("codex", "/tmp/studio", root, "test.scene", "2d")
	if !strings.Contains(cfg, "[mcp_servers.trogon]\ncommand =") || !strings.Contains(cfg, "\nargs = [") {
		t.Fatal(cfg)
	}
	if runtime.GOOS != "windows" && !strings.Contains(cmd, "Game'\\''s Project") {
		t.Fatal(cmd)
	}
	_, cfg = mcpSetup("claude", "/tmp/studio", root, "test.scene", "3d")
	if !json.Valid([]byte(cfg)) || !strings.Contains(cfg, root) || !strings.Contains(cfg, "-mcp") {
		t.Fatal(cfg)
	}
}

func TestAgentPlaytestMCPSession(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	logicCheck(t, project.CreateFrom(root, "Test", "first-person"))
	s := NewPlaySession(root, project.FirstScene, "3d")
	ctx := t.Context()
	r, err := s.Step(ctx, AgentStep{Action: "forward", Ticks: 35, Expect: "moved"})
	logicCheck(t, err)
	if r.Failures != 0 || r.Ticks != 35 {
		t.Fatal(r)
	}
	for _, bad := range []AgentStep{{Action: "forward", Ticks: 1, Expect: "goal"}, {Action: "invalid", Ticks: 1, Expect: ""}, {Action: "idle", Ticks: 3601, Expect: ""}, {Action: "idle", Ticks: 0, Expect: ""}} {
		if _, err := s.Step(ctx, bad); err == nil {
			t.Fatal(bad)
		}
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, err := s.Step(canceled, AgentStep{Action: "idle", Ticks: 2, Expect: ""}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := s.Explore(ctx, 150); err != nil {
		t.Fatal(err)
	}
	state, err := s.Inspect(ctx)
	logicCheck(t, err)
	if state.Tick != 35 || state.Steps != 1 {
		t.Fatal(state)
	}
	state, err = s.Reset(ctx)
	logicCheck(t, err)
	if state.Tick != 0 || state.Ended {
		t.Fatal(state)
	}
	if _, err = s.Report(); err == nil {
		t.Fatal("retained stale report")
	}
}

func TestAgentPlaytestScenario(t *testing.T) {
	cache := t.TempDir()
	for _, name := range []string{"XDG_CACHE_HOME", "LOCALAPPDATA", "HOME"} {
		t.Setenv(name, cache)
	}
	root := filepath.Join(t.TempDir(), "game")
	logicCheck(t, project.CreateFrom(root, "Test", "platformer"))
	ctx := t.Context()
	s := NewPlaySession(root, project.FirstScene, "2d")
	_, err := s.Step(ctx, AgentStep{Action: "right", Ticks: 12, Expect: "moved"})
	logicCheck(t, err)
	before, err := s.Inspect(ctx)
	logicCheck(t, err)

	steps := []AgentStep{{Action: "idle", Ticks: 40, Expect: "safe"}, {Action: "idle", Ticks: 20, Expect: "grounded"}}
	r, err := s.Scenario(ctx, steps, 64)
	logicCheck(t, err)
	steps[0].Action = "left"
	if r.Failures != 0 || r.Ticks != 3840 || len(r.Observations) != 128 || r.Observations[127].Tick != 3840 || r.Test.Steps[0].Action != "idle" {
		t.Fatal(r.Ticks, r.Findings)
	}
	logicCheck(t, s.Publish())
	path, err := agentReportPath(root, s.scene, s.mode)
	logicCheck(t, err)
	published, err := readMCPReport(path, s.scene, s.mode)
	logicCheck(t, err)
	again, err := playtestScene(ctx, root, s.scene, s.mode, AgentTicks, published.Test)
	logicCheck(t, err)
	if !reflect.DeepEqual(r, again) {
		t.Fatal("published scenario changed on replay")
	}

	for _, bad := range []struct {
		steps  []AgentStep
		repeat int
	}{
		{nil, 1}, {steps, -1}, {steps, 0}, {steps, math.MaxInt}, {steps, MaxScenarioSteps/2 + 1},
		{[]AgentStep{{Action: "idle", Ticks: MaxScenarioTicks/2 + 1, Expect: ""}}, 2},
		{[]AgentStep{{Action: "idle", Ticks: 3, Expect: ""}, {Action: "bad", Ticks: 1, Expect: ""}}, 1},
		{[]AgentStep{{Action: "idle", Ticks: 3, Expect: ""}, {Action: "idle", Ticks: 1, Expect: "bad"}}, 1},
	} {
		if got, err := s.Scenario(ctx, bad.steps, bad.repeat); err == nil || got.Ticks != 0 {
			t.Fatal(bad, got.Ticks, err)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Scenario(cancelled, steps, 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	after, err := s.Inspect(ctx)
	logicCheck(t, err)
	last, err := s.Report()
	logicCheck(t, err)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(*last, r) {
		t.Fatal("scenario changed interactive state or lost the last report")
	}
	next, err := s.Step(ctx, AgentStep{Action: "idle", Ticks: 2, Expect: "safe"})
	logicCheck(t, err)
	if next.Ticks != 14 || len(next.Observations) != 2 || next.Failures != 0 {
		t.Fatal(next)
	}
}

func TestAgentPlaytestMCPPinnedScript(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	logicCheck(t, project.CreateFrom(root, "Test", "lift"))
	s := NewPlaySession(root, project.FirstScene, "3d")
	ctx := t.Context()
	state, err := s.Inspect(ctx)
	logicCheck(t, err)
	if len(state.Controls.Actions) != 1 {
		t.Fatal(state)
	}
	logicCheck(t, os.WriteFile(filepath.Join(root, "scripts/lift.tmod"), []byte("func update(){y=1/0}"), 0600))
	r, err := s.Step(ctx, AgentStep{Action: "idle", Ticks: 2, Expect: "running"})
	logicCheck(t, err)
	if r.Failures != 0 {
		t.Fatal(r)
	}
	_, err = s.Reset(ctx)
	logicCheck(t, err)
	r, err = s.Step(ctx, AgentStep{Action: "idle", Ticks: 2, Expect: "running"})
	logicCheck(t, err)
	if r.Failures != 1 || r.Ticks != 1 || r.Findings[0].Source == nil {
		t.Fatal(r)
	}
}
