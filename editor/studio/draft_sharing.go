//go:build agentapi

package studio

import "os"

func (e *studio) draftSharingRows(s *sheet, kind, dir, intro string) []sheetRow {
	rows := textRows(intro)
	exe, _ := os.Executable()
	bridge := mcpBridgePath(exe)
	copyConfig := func(client string) func() {
		return func() {
			_, config := mcpRegistration(client, "trogon-"+kind, bridge, []string{"-" + kind, dir})
			if e.win == nil {
				s.problem = "Clipboard unavailable"
				return
			}
			if err := e.win.ClipboardWrite(config); err != nil {
				s.problem = sentence(err)
				return
			}
			e.status = "Copied MCP setup"
		}
	}
	rows = append(rows, sheetRow{label: "Copy Codex config", note: ".codex/config.toml", do: copyConfig("codex")},
		sheetRow{label: "Copy Claude config", note: ".mcp.json", do: copyConfig("claude")},
		sheetRow{heading: true, label: "MCP command"}, sheetRow{heading: true, raw: true, label: bridge + " -" + kind + " " + dir},
		sheetRow{label: "Stop sharing", key: "Esc", do: s.back})

	return rows
}
