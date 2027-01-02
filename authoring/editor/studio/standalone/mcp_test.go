package standalone

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/mcpstdio"
	"github.com/trogonengine/trogon/authoring/editor/studio"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile"
)

func TestAgentPlaytestMCP(t *testing.T) {
	t.Setenv("PATH", "")
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Test", "platformer"); err != nil {
		t.Fatal(err)
	}
	requests := `{"jsonrpc":"2.0","id":0,"method":"tools/list"}
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"trogon_report"}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"trogon_inspect","arguments":{"project":"other"}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"trogon_inspect"}}
{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"trogon_step","arguments":{"action":"forward","ticks":3}}}
{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"trogon_step","arguments":{"action":"right","ticks":20,"expect":"moved"}}}
{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"trogon_step","arguments":{"action":"idle","ticks":2,"expect":"goal"}}}
{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"trogon_report"}}
{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"trogon_reset"}}
{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"trogon_explore","arguments":{"ticks":200}}}
{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"wrong_tool"}}
{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"trogon_step","arguments":{"action":"right","ticks":3}}}
{"jsonrpc":"2.0","id":14,"method":"tools/call","params":{"name":"trogon_profile","arguments":{"limit":2,"sort":"ram","baseline_ram_bytes":1}}}
{"jsonrpc":"2.0","id":15,"method":"tools/call","params":{"name":"trogon_inspect"}}
{"jsonrpc":"2.0","id":16,"method":"tools/call","params":{"name":"trogon_profile","arguments":{"scene":"other.scene"}}}
{"jsonrpc":"2.0","id":17,"method":"tools/call","params":{"name":"trogon_profile","arguments":{"limit":1000}}}
{"jsonrpc":"2.0","id":18,"method":"tools/call","params":{"name":"trogon_profile","arguments":{"group_by":"asset","sort":"owners"}}}
{"jsonrpc":"2.0","id":19,"method":"tools/call","params":{"name":"trogon_profile","arguments":{"group_by":"asset","sort":"logic"}}}
{"jsonrpc":"2.0","id":20,"method":"tools/call","params":{"name":"trogon_scenario","arguments":{"steps":[{"action":"idle","ticks":1201,"expect":"safe"}],"repeat":3}}}
{"jsonrpc":"2.0","id":21,"method":"tools/call","params":{"name":"trogon_scenario","arguments":{"steps":[{"action":"idle","ticks":1,"unexpected":true}]}}}
{"jsonrpc":"2.0","id":22,"method":"tools/call","params":{"name":"trogon_report"}}
{"jsonrpc":"2.0","id":23,"method":"tools/call","params":{"name":"trogon_inspect"}}
{"jsonrpc":"2.0","id":24,"method":"tools/call","params":{"name":"trogon_profile","arguments":{"sort":"blocks","limit":2}}}
`
	var out bytes.Buffer
	if err := runPlaytestMCP(t.Context(), studio.NewPlaySession(root, project.FirstScene, "2d"), bytes.NewBufferString(requests), &out); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	for i := 0; i < 25; i++ {
		var msg struct {
			ID     int
			Error  *mcpstdio.Error
			Result struct {
				Tools           []mcpstdio.Tool
				ProtocolVersion string
				mcpstdio.ToolResult
			}
		}
		if err := dec.Decode(&msg); err != nil || msg.ID != i {
			t.Fatal(i, err, msg)
		}
		if (msg.Error != nil) != (i == 0 || i == 12) {
			t.Fatal(i, msg)
		}
		r := msg.Result
		if i == 1 && r.ProtocolVersion != "2025-11-25" || i == 2 && len(r.Tools) != 10 {
			t.Fatal(i, r)
		}
		if i == 2 {
			for _, tool := range r.Tools {
				if tool.Name == "trogon_profile" {
					schema, err := json.Marshal(tool.InputSchema)
					if err != nil || bytes.Contains(schema, []byte(`"blocks"`)) != sceneprofile.HeapBlocksEnabled {
						t.Fatalf("heap sort schema: %s (%v)", schema, err)
					}
				}
			}
		}
		if i < 3 || i == 12 {
			continue
		}
		if r.IsError != (i == 3 || i == 4 || i == 6 || i == 16 || i == 17 || i == 19 || i == 21 || (i == 24 && !sceneprofile.HeapBlocksEnabled)) || len(r.Content) != 1 {
			t.Fatal(i, r)
		}
		if r.IsError {
			continue
		}
		var v map[string]any
		if err := json.Unmarshal([]byte(r.Content[0].Text), &v); err != nil {
			t.Fatal(err)
		}
		switch i {
		case 24:
			heap := v["go_heap_blocks"].(map[string]any)
			rows := v["objects"].([]any)
			first := rows[0].(map[string]any)["go_heap_blocks"].(map[string]any)
			second := rows[1].(map[string]any)["go_heap_blocks"].(map[string]any)
			if heap["block_bytes"].(float64) <= 0 || first["block_bytes"].(float64) < second["block_bytes"].(float64) || heap["block_mb"] != heap["block_bytes"].(float64)/1e6 {
				t.Fatal("allocator block ranking", v)
			}
		case 18:
			if v["group_by"] != "asset" || v["assets"] == nil || v["objects"] != nil || v["tick"] != float64(3) || v["studio_process"] != nil {
				t.Fatal("saved asset profile", v)
			}
		case 14:
			if v["scene_ram_mb"] != v["scene_ram_bytes"].(float64)/1e6 || (v["go_heap_blocks"] != nil) != sceneprofile.HeapBlocksEnabled {
				t.Fatal("scene measurement units or support", v)
			}
			if v["scope"] != "saved_replay" || v["tick"] != float64(3) || v["timed_ticks"] != float64(3) || v["scene_ram_bytes"].(float64)-1 != v["ram_change_bytes"] || len(v["objects"].([]any)) != 2 {
				t.Fatal(v)
			}
		case 20, 22:
			if v["ticks"] != float64(3603) || v["failures"] != float64(0) || len(v["observations"].([]any)) != 3 {
				t.Fatal("scenario report", v)
			}
		case 15, 23:
			if v["tick"] != float64(3) || v["steps"] != float64(1) {
				t.Fatal("moved interactive session", v)
			}
		case 5, 10:
			if v["player"] != "Player" || v["tick"] != float64(0) {
				t.Fatal(v)
			}
		case 9:
			if v["ticks"] != float64(22) || v["failures"] != float64(1) {
				t.Fatal(v)
			}
		case 11:
			if v["ticks"] != float64(780) {
				t.Fatal(v)
			}
		}
	}
	if dec.More() {
		t.Fatal("unexpected extra response")
	}
}
