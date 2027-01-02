package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

func TestLiveCatalog(t *testing.T) {
	client, host := net.Pipe()
	defer host.Close()
	e := &engine{conn: client, r: bufio.NewReader(client), timeout: 3 * time.Second}
	defer e.close()
	var out bytes.Buffer
	b := &bridge{eng: e, out: bufio.NewWriter(&out), log: newLogger(&out, "test-token")}
	go func() {
		defer host.Close()
		in := json.NewDecoder(host)
		for _, step := range []struct{ method, result string }{
			{"help.guide", `{"methods":[{"name":"session.open"},{"name":"session.close"},{"name":"probe.inspect","doc":"Live documentation"}]}`},
			{"probe.inspect", `{"answer":42}`},
			{"help.guide", `{"methods":[{"name":"probe.measure"}]}`},
			{"probe.measure", `{"length":12}`},
			{"help.guide", `{"methods":[{"name":"probe.measure"}]}`},
			{"help.guide", `{"methods":[{"name":"probe.measure"}]}`},
		} {
			var req agent.Request
			if err := in.Decode(&req); err != nil || req.Method != step.method {
				return
			}
			if err := json.NewEncoder(host).Encode(agent.Response{ID: req.ID, Result: json.RawMessage(step.result)}); err != nil {
				return
			}
		}
	}()
	list := func(op string) {
		t.Helper()
		out.Reset()
		if err := b.handle([]byte(`{"id":1,"method":"tools/list"}`)); err != nil {
			t.Fatal(err)
		}
		var reply struct{ Result struct{ Tools []tool } }
		if err := json.Unmarshal(out.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
		got := reply.Result.Tools
		if len(got) != 1 || got[0].Name != "probe" || !strings.Contains(out.String(), `"enum":["`+op+`"]`) {
			t.Fatalf("unexpected catalog: %s", out.String())
		}
	}
	if err := b.handle([]byte(`{"id":0,"method":"initialize"}`)); err != nil || !strings.Contains(out.String(), `"listChanged":true`) {
		t.Fatalf("notification capability: %s (%v)", out.String(), err)
	}
	if err := b.handle([]byte(`{"method":"notifications/initialized"}`)); err != nil {
		t.Fatal(err)
	}
	list("inspect")
	if !strings.Contains(out.String(), "Live documentation") {
		t.Fatal(out.String())
	}
	call := json.RawMessage(`{"name":"probe","arguments":{"op":"inspect"}}`)
	res, rpcErr := b.callTool(call)
	if rpcErr != nil || res.IsError || res.Content[0].Text != `{"answer":42}` {
		t.Fatalf("live call: %+v, %+v", res, rpcErr)
	}
	// A client with a cached catalog can use a new op before relisting.
	out.Reset()
	if err := b.handle([]byte(`{"id":2,"method":"tools/call","params":{"name":"probe","arguments":{"op":"measure"}}}`)); err != nil {
		t.Fatal(err)
	}
	messages := bytes.Split(bytes.TrimSpace(out.Bytes()), []byte{'\n'})
	if len(messages) != 2 || !bytes.Contains(messages[0], []byte("length")) ||
		string(messages[1]) != `{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}` {
		t.Fatalf("expected a reply and one notification: %s", out.String())
	}
	list("measure")
	if _, rpcErr := b.callTool(call); rpcErr == nil || e.methods == nil {
		t.Fatal("expected a live rejection of the removed operation")
	}
	e.close()
	if e.methods != nil {
		t.Fatal("catalog survived disconnect")
	}
}

func TestAttachBeforeGameStarts(t *testing.T) {
	dir := t.TempDir()
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"play","arguments":{"op":"look"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"play","arguments":{"op":"save"}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"world","arguments":{"op":"list"}}}
`
	var out, log bytes.Buffer
	if err := run([]string{"-attach", dir}, strings.NewReader(input), &out, &log); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 || !strings.Contains(lines[0], "2025-11-25") || !strings.Contains(lines[0], "op release") {
		t.Fatal(out.String())
	}
	var listing struct{ Result struct{ Tools []tool } }
	if err := json.Unmarshal([]byte(lines[1]), &listing); err != nil || len(listing.Result.Tools) != 1 || listing.Result.Tools[0].Name != "play" || !strings.Contains(lines[1], `"enum":["look","do","mark","back","try","release","history","edit","profile","visual","scenario"]`) {
		t.Fatal(lines[1], err)
	}
	if !strings.Contains(lines[2], "enable sharing") || !strings.Contains(lines[2], `"isError":true`) {
		t.Fatal(lines[2])
	}
	for _, line := range lines[3:] {
		if !strings.Contains(line, "live play supports") {
			t.Fatal(line)
		}
	}
	if err := run([]string{"-attach", dir, "-sdk-only"}, strings.NewReader(""), &out, &log); err == nil {
		t.Fatal("conflicting modes accepted")
	}
}

func TestOfflineCatalog(t *testing.T) {
	e := &engine{socket: t.TempDir() + "/missing.sock"}
	if got := e.refreshCatalog(); len(got) != len(agent.Methods()) || e.methods != nil {
		t.Fatal("expected uncached local catalog")
	}
}

func TestToolInputs(t *testing.T) {
	for _, m := range agent.Methods() {
		_, ok := inputs[m.Name]
		if ok != bridged(m.Name) {
			t.Errorf("check input mapping for %s", m.Name)
		}
	}
	props := func(name string) map[string]any {
		t.Helper()
		for _, tl := range tools(agent.Methods()) {
			if tl.Name == name {
				return tl.InputSchema["properties"].(map[string]any)
			}
		}
		t.Fatalf("no tool %s", name)
		return nil
	}
	for _, tc := range []struct{ group, field, kind string }{
		{"world", "since", "integer"}, {"cmd", "commands", "array"}, {"cmd", "dry_run", "boolean"},
		{"job", "job", "string"}, {"sim", "job", "boolean"}, {"test", "scenario", "object"},
		{"entity", "entity", "string"}, {"viewport", "screen", "string"},
		{"play", "group_by", "string"}, {"play", "sample_ticks", "integer"},
	} {
		p, ok := props(tc.group)[tc.field].(map[string]any)
		if !ok || p["type"] != tc.kind {
			t.Errorf("%s.%s: %v", tc.group, tc.field, p)
		}
	}
	if props("help")["world"] != nil || props("job")["world"] != nil {
		t.Error("global tool advertises world")
	}
	rotate := props("selection")["rotate"].(map[string]any)
	if rotate["minItems"] != 4 || rotate["maxItems"] != 4 {
		t.Errorf("rotation: %+v", rotate)
	}
}

func TestCatalogRejectsInvalidRows(t *testing.T) {
	for _, name := range []string{"", ".op", "world.", "bad", "world.list"} {
		if catalog([]agent.MethodLine{{Name: "world.list"}, {Name: name}}) != nil {
			t.Errorf("accepted invalid or duplicate %q", name)
		}
	}
}
