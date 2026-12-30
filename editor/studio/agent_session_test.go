package studio

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/editor/project"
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
	_, err := s.Step(t.Context(), AgentStep{"right", 20, "moved"})
	logicCheck(t, err)
	r, err := s.Step(t.Context(), AgentStep{"idle", 2, "goal"})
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
	r, err := s.Step(ctx, AgentStep{"forward", 35, "moved"})
	logicCheck(t, err)
	if r.Failures != 0 || r.Ticks != 35 {
		t.Fatal(r)
	}
	for _, bad := range []AgentStep{{"forward", 1, "goal"}, {"invalid", 1, ""}, {"idle", 3601, ""}, {"idle", 0, ""}} {
		if _, err := s.Step(ctx, bad); err == nil {
			t.Fatal(bad)
		}
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, err := s.Step(canceled, AgentStep{"idle", 2, ""}); !errors.Is(err, context.Canceled) {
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
	r, err := s.Step(ctx, AgentStep{"idle", 2, "running"})
	logicCheck(t, err)
	if r.Failures != 0 {
		t.Fatal(r)
	}
	_, err = s.Reset(ctx)
	logicCheck(t, err)
	r, err = s.Step(ctx, AgentStep{"idle", 2, "running"})
	logicCheck(t, err)
	if r.Failures != 1 || r.Ticks != 1 || r.Findings[0].Source == nil {
		t.Fatal(r)
	}
}
