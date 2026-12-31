//go:build agentapi

package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/editor/landreview"
)

func TestBridgeTerrain(t *testing.T) {
	s, err := landreview.Open(landreview.Draft{Revision: "v3"})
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
	input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"terrain","arguments":{"op":"inspect"}}}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"terrain","arguments":{"op":"propose","revision":"stale","name":"Bad","layers":[]}}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"terrain","arguments":{"op":"propose","revision":"v3","name":"Bridge road","layers":[{"mode":"road","radius":3,"points":[{"x":0,"z":4,"height_cm":80},{"x":4,"z":5,"height_cm":120}]}]}}}
`
	var out bytes.Buffer
	if err := run([]string{"-terrain", s.Dir}, strings.NewReader(input), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"v3", "current revision", "queued for Studio review"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal(out.String())
		}
	}
	if p := <-s.Pending; p.Name != "Bridge road" || len(p.Additions) != 1 || len(p.Additions[0].Points) != 2 {
		t.Fatal(p)
	}
}
