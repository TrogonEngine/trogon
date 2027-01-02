package studio

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/trogonengine/trogon/authoring/agents/attach"
)

func mcpSetup(client, exe, root, scene, mode string) (string, string) {
	return mcpRegistration(client, "trogon", exe, []string{"-project", root, "-scene", scene, "-mcp", mode})
}

func mcpRegistration(client, server, exe string, args []string) (string, string) {
	quote := func(word string) string {
		if runtime.GOOS == "windows" {
			return "'" + strings.ReplaceAll(word, "'", "''") + "'"
		}
		return "'" + strings.ReplaceAll(word, "'", "'\\''") + "'"
	}
	cmd := quote(exe)
	for _, arg := range args {
		cmd += " " + quote(arg)
	}
	if client == "codex" {
		program, _ := json.Marshal(exe)
		options, _ := json.Marshal(args)
		return "codex mcp add " + server + " -- " + cmd, fmt.Sprintf("[mcp_servers.%s]\ncommand = %s\nargs = %s\n", server, program, options)
	}
	cfg, _ := json.MarshalIndent(map[string]any{"mcpServers": map[string]any{server: map[string]any{"command": exe, "args": args}}}, "", "  ")
	return "claude mcp add --transport stdio " + server + " -- " + cmd, string(cfg)
}

func (e *studio) agentMCPRows() []sheetRow {
	mode, title := "3d", "External MCP access    /    3D"
	if e.flat {
		mode, title = "2d", "External MCP access    /    2D"
	}
	rows := []sheetRow{{heading: true, label: title}}
	if e.game.dir == "" {
		rows = append(rows, sheetRow{icon: "play", id: "runtime", label: "Live runtime", note: "Share Studio Play", do: e.openRuntimeMCP})
	}
	for _, client := range []string{"codex", "claude"} {
		label := "OpenAI Codex"
		if client == "claude" {
			label = "Claude Code"
		}
		rows = append(rows, sheetRow{icon: "text", id: client, label: label, note: "Saved scene", do: func() { e.showMCPSetup(client, label, mode) }})
	}
	path, err := agentReportPath(e.root, e.scene.Path, mode)
	if err == nil {
		if _, err := os.Stat(path); err == nil {
			rows = append(rows, sheetRow{icon: "eye", id: "mcp-report", label: "Open MCP report", note: strings.ToUpper(mode), do: func() {
				r, err := readMCPReport(path, e.scene.Path, mode)
				if err != nil {
					e.sheet.problem = sentence(err)
					return
				}
				e.tester.last = r
				e.recordAgentReport(r)
				e.showAgentReport(r)
			}})
		}
	}
	return rows
}

func readMCPReport(path, scene, mode string) (*AgentReport, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxAgentReport+1))
	if err != nil {
		return nil, err
	}
	var r AgentReport
	if len(data) > maxAgentReport || json.Unmarshal(data, &r) != nil || r.Live != nil || r.Scene != scene || r.Mode != mode || r.Failures < 0 || r.Failures > len(r.Findings) {
		return nil, errors.New("invalid MCP report for this scene")
	}
	return &r, nil
}

func (e *studio) openRuntimeMCP() {
	s := &sheet{name: "agent-live", title: "Live runtime", note: e.scene.Path}
	if e.play == nil {
		s.back = e.openAgentPlaytest
	}
	s.rows = func(string) []sheetRow {
		if !attach.Enabled {
			return textRows(e.say("Live sharing needs a development build. Build Studio with -tags agentapi and install mcp-bridge beside it."))
		}
		label, note := "Start paused and share", "Waiting for agent input"
		if e.play != nil {
			label, note = "Share this Play session", "Keep the current state"
		}
		if e.runtimeMCP != nil {
			label, note = "Stop sharing", "Disconnect clients"
		}
		rows := []sheetRow{{id: "share", icon: "play", label: label, note: note, do: e.toggleRuntimeMCP}}
		rows = append(rows, e.historyRow(e.openRuntimeMCP))
		if l := e.runtimeMCP; l != nil {
			rows = append(rows, e.liveReportRow(l.report), e.activityRow(false, e.openRuntimeMCP), sheetRow{id: "checkpoint", label: "Keep checkpoint", icon: "save", do: func() {
				if err := e.keepCheckpoint("Studio"); err != nil {
					s.problem = sentence(err)
					return
				}
				e.closeSheet()
				e.status = e.say("Checkpoint saved")
			}})
		}
		rows = append(rows, textRows(e.say("Local MCP clients can inspect and control this session. Stopping Play disconnects them. Only share with clients you trust."))...)
		rows = append(rows, sheetRow{id: "access", label: "Client permissions", icon: "settings", do: e.openAccess})
		rows = append(rows, sheetRow{heading: true, label: "Connect a client"})
		for _, client := range []string{"codex", "claude"} {
			name := "OpenAI Codex"
			if client == "claude" {
				name = "Claude Code"
			}
			rows = append(rows, sheetRow{icon: "text", id: client, label: name, note: "trogon-live", do: func() { e.showMCPSetup(client, name, "live") }})
		}
		return rows
	}
	e.showSheet(s)
}

func (e *studio) toggleRuntimeMCP() {
	if e.runtimeMCP != nil {
		if err := e.stopRuntimeMCP(); err != nil {
			e.fail(err)
			return
		}
		e.status = "Live sharing stopped"
		e.closeSheet()
		return
	}
	if e.play == nil {
		e.closeSheet()
		e.execute(keyPlay, false)
		if e.play == nil {
			return
		}
		e.hold(true)
	}
	if err := e.shareRuntime(); err != nil {
		e.fail(err)
		if e.sheet != nil {
			e.sheet.problem = sentence(err)
		}
		return
	}
	e.openRuntimeMCP()
}

func (e *studio) showMCPSetup(client, name, mode string) {
	exe, err := os.Executable()
	if err != nil {
		e.fail(err)
		return
	}
	root, err := filepath.Abs(e.root)
	if err != nil {
		e.fail(err)
		return
	}
	cmd, config := mcpSetup(client, exe, root, e.scene.Path, mode)
	back := e.openAgentPlaytest
	intro := "Run the setup command in a terminal, then reopen your external client. It starts a private simulation of the saved scene over standard input and output."
	next := "Ask the agent to call trogon_inspect, try inputs and use trogon_publish. Reopen Agent playtest to see the report."
	if mode == "live" {
		dir, err := e.runtimeDir()
		if err != nil {
			e.fail(err)
			return
		}
		bridge := mcpBridgePath(exe)
		cmd, config = mcpRegistration(client, "trogon-live", bridge, []string{"-attach", dir, "-client", client})
		back = e.openRuntimeMCP
		intro = "Run this command in a terminal and reopen your client. Enable sharing on the Play session you want to use."
		next = "Ask the agent to inspect with look and move with do. Use mark and back to retry, or try to compare plans. Finish with release."
	}
	format := ".codex/config.toml"
	if client == "claude" {
		format = ".mcp.json"
	}
	s := &sheet{name: "agent-mcp", title: name + "    /    MCP", note: e.scene.Path + "    /    " + strings.ToUpper(mode), back: back}
	rows := textRows(e.say(intro))
	rows = append(rows, textRows(cmd)...)
	rows = append(rows, textRows(e.say(next))...)
	rows = append(rows, sheetRow{label: "Configuration file", note: format, dim: true})
	s.rows = func(string) []sheetRow { return rows }
	copyValue := func(value string) func() {
		return func() {
			if err := e.win.ClipboardWrite(value); err != nil {
				s.problem = sentence(err)
				return
			}
			e.status = "Copied MCP setup"
		}
	}
	s.foot = []popupItem{{action{label: "Copy command", icon: "copy", primary: true, off: e.win == nil}, copyValue(cmd)}, {action{label: "Copy config", off: e.win == nil}, copyValue(config)}, {action{label: "Back", key: "Esc"}, back}}
	e.showSheet(s)
}

func (e *studio) showTestSteps(r *AgentReport) {
	back := func() { e.showAgentReport(r) }
	s := &sheet{name: "agent-steps", title: "MCP playtest", note: r.Scene, back: back, foot: []popupItem{popupItem{action{label: "Back", key: "Esc"}, back}, e.copyAgentReport(r)}}
	var rows []sheetRow
	for i, step := range r.Test.Steps {
		label := fmt.Sprintf("%d. %s    /    %d ticks", i+1, step.Action, step.Ticks)
		if step.Expect != "" {
			label += "    /    " + step.Expect
		}
		row := sheetRow{label: label, note: "Incomplete", dim: true}
		if i < len(r.Observations) {
			o := r.Observations[i]
			row.note = fmt.Sprintf(e.say("Tick %d"), o.Tick)
			if o.Expect != "" {
				row.icon = "check"
			}
		}
		rows = append(rows, row)
	}
	for _, f := range r.Findings {
		if f.Step < 1 || f.Step > len(rows) {
			continue
		}
		row := &rows[f.Step-1]
		// A failed check or crash takes precedence over a fall to review.
		if row.icon == "warning" && f.Severity != "failure" {
			continue
		}
		row.icon, row.note, row.dim = "eye", e.agentTitle(f), false
		if f.Severity == "failure" {
			row.icon = "warning"
		}
		row.id = fmt.Sprintf("step-%d", f.Step)
		row.do = func() { e.showAgentFinding(r, f, func() { e.showTestSteps(r) }) }
	}
	s.rows = func(string) []sheetRow { return rows }
	e.showSheet(s)
}

func mcpBridgePath(exe string) string {
	bridge := "mcp-bridge"
	if runtime.GOOS == "windows" {
		bridge += ".exe"
	}
	path := filepath.Join(filepath.Dir(exe), bridge)
	if fi, err := os.Stat(path); err == nil && fi.Mode().IsRegular() {
		bridge = path
	}

	return bridge
}
