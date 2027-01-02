//go:build agentapi

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/landreview"
	"github.com/trogonengine/trogon/foundation/core"
)

func TestBridgeTerrain(t *testing.T) {
	var draft landreview.Draft
	if err := json.Unmarshal([]byte(`{"revision":"v3","layers":[{"mode":"sculpt","radius":3,"points":[{"x":0,"z":0,"height_cm":100}]}]}`), &draft); err != nil {
		t.Fatal(err)
	}
	s, err := landreview.Open(draft)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	g := core.NewTaskGroup(t.Context(), "terrain", nil)
	defer func() {
		if err := g.Shutdown(5 * time.Second); err != nil {
			t.Error(err)
		}
	}()
	if err := g.Go("share", s.Serve); err != nil {
		t.Fatal(err)
	}
	input := `{"jsonrpc":"2.0","id":0,"method":"tools/list"}
{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"terrain","arguments":{"op":"inspect"}}}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"terrain","arguments":{"op":"propose","revision":"stale","name":"Bad","layers":[]}}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"terrain","arguments":{"op":"propose","revision":"v3","name":"Bad index","edits":[{"action":"delete","index":2}]}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"terrain","arguments":{"op":"propose","revision":"v3","name":"Bridge road","edits":[{"action":"disable","index":1}],"layers":[{"mode":"road","radius":3,"points":[{"x":0,"z":4,"height_cm":80},{"x":4,"z":5,"height_cm":120}]}]}}}
`
	var out bytes.Buffer
	if err := run([]string{"-terrain", s.Dir}, strings.NewReader(input), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"edits", "v3", "current revision", "no layer 2", "queued for Studio review"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal(out.String())
		}
	}
	if p := <-s.Pending; p.Name != "Bridge road" || len(p.Layers) != 2 || !p.Layers[0].Disabled || len(p.Layers[1].Points) != 2 {
		t.Fatal(p)
	}
}
