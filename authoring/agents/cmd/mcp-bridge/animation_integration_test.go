//go:build agentapi

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/clipreview"
	"github.com/trogonengine/trogon/foundation/core"
)

func TestBridgeAnimation(t *testing.T) {
	var draft clipreview.Draft
	if err := json.Unmarshal([]byte(`{"revision":"take42","target":"Light","clip":{"fps":30,"frames":10,"tracks":[{"component":"Lamp","field":"power","keys":[{"frame":0,"value":1}]}]}}`), &draft); err != nil {
		t.Fatal(err)
	}
	s, err := clipreview.Open(draft)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	g := core.NewTaskGroup(t.Context(), "review", nil)
	defer func() {
		if err := g.Shutdown(5 * time.Second); err != nil {
			t.Error(err)
		}
	}()
	if err = g.Go("share", s.Serve); err != nil {
		t.Fatal(err)
	}
	input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"animation","arguments":{"op":"inspect"}}}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"animation","arguments":{"op":"propose","revision":"take42","name":"Blink","keys":[{"track":0,"frame":1,"value":0}]}}}
`
	var out bytes.Buffer
	if err := run([]string{"-animation", s.Dir}, strings.NewReader(input), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "take42") || !strings.Contains(out.String(), "queued for Studio review") {
		t.Fatal(out.String())
	}
	if p := <-s.Pending; p.Name != "Blink" || len(p.Clip.Tracks[0].Keys) != 2 {
		t.Fatalf("proposal %+v", p)
	}
}
