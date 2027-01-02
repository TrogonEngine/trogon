package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

func TestSDKOnlyCatalog(t *testing.T) {
	// Deliberately leave an unusable path in the environment.
	t.Setenv("GOD3_AGENT_TOKEN_FILE", "/no-token")
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"help","arguments":{"op":"features","query":"how do I add god rays?"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"cmd","arguments":{"op":"batch"}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"help","arguments":{"op":"guide"}}}
{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"help","arguments":{"op":"features","limit":0}}}
{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"help","arguments":{"op":"features","kind":"sdk","offset":1,"limit":2}}}
`
	var out, logs bytes.Buffer
	if err := run([]string{"-sdk-only"}, strings.NewReader(input), &out, &logs); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	for i := 1; i <= 7; i++ {
		var result struct {
			ID     int
			Result struct {
				Instructions string
				Tools        []tool
				Content      []content
			}
			Error *rpcError
		}
		if err := dec.Decode(&result); err != nil || result.ID != i {
			t.Fatal(i, err)
		}
		if i == 4 || i == 6 {
			if result.Error == nil || result.Error.Code != agent.CodeInvalidParams {
				t.Fatalf("request %d wrongly accepted", i)
			}
			continue
		}
		if result.Error != nil {
			t.Fatal(result.Error)
		}
		r := result.Result
		switch i {
		case 1:
			if !strings.Contains(r.Instructions, "features") {
				t.Fatal("missing startup discovery")
			}
			for _, rcp := range sdk {
				if !strings.Contains(r.Instructions, rcp.Feature) {
					t.Fatal("missing SDK topic at startup", rcp.Feature)
				}
			}
		case 2:
			if len(r.Tools) != 1 || r.Tools[0].Name != "help" || !strings.Contains(r.Tools[0].Description, "features:") {
				t.Fatal(r.Tools)
			}
		case 3, 7:
			var d discovery
			if err := json.Unmarshal([]byte(r.Content[0].Text), &d); err != nil {
				t.Fatal(err)
			}
			if d.Status != "sdk_only" || len(d.Results) == 0 || d.Results[0].Kind != "sdk" {
				t.Fatal(d)
			}
			if i == 3 && (!strings.Contains(d.Results[0].Summary, "SunShafts") || !strings.Contains(d.Results[0].Lookup, "VolumetricFog")) {
				t.Fatal(d)
			}
			if i == 7 && (d.Next != 3 || len(d.Results) != 2 || d.Total != len(sdk)) {
				t.Fatal("incorrect pagination", d)
			}
		case 5:
			if !strings.Contains(r.Content[0].Text, "help.features") {
				t.Fatal("missing guide entry")
			}
		}
	}
}

func TestFeatureCatalogScopes(t *testing.T) {
	host := []agent.MethodInfo{{Name: agent.MethodHelpGuide}, {Name: "help.features", Doc: "native operation"}}
	if localDiscovery(nil) || localDiscovery(host) || localDiscovery(host[1:]) {
		t.Fatal("bridge granted an unavailable or duplicate operation")
	}
	if info := tools(host); len(info) != 1 || strings.Count(info[0].Description, "features:") != 1 || !strings.Contains(info[0].Description, "native operation") {
		t.Fatal(info)
	}
	var rows []feature
	for _, m := range agent.Methods() {
		if bridged(m.Name) {
			rows = append(rows, toolFeature(m))
		}
	}
	for q, op := range map[string]string{"spawn": "cmd.batch", "screenshot": "viewport.capture", "entity.find": "entity.find"} {
		found := searchFeatures(rows, q)
		if len(found) == 0 || found[0].Name != op || found[0].Example == nil {
			t.Fatal(q, found)
		}
	}
	for name, raw := range examples {
		if _, ok := agent.Method(name); !ok || !json.Valid([]byte(raw)) {
			t.Fatal(name)
		}
	}
}
