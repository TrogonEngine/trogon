package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestAnimationOnly(t *testing.T) { checkReviewMode(t, "animation") }
func TestTerrainOnly(t *testing.T)   { checkReviewMode(t, "terrain") }

func checkReviewMode(t *testing.T, kind string) {
	t.Helper()
	input := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"cmd","arguments":{"op":"batch"}}}
`
	var out bytes.Buffer
	args := []string{"-" + kind, t.TempDir()}
	if err := run(args, strings.NewReader(input), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	var list struct{ Result struct{ Tools []tool } }
	if err := dec.Decode(&list); err != nil || len(list.Result.Tools) != 1 || list.Result.Tools[0].Name != kind {
		t.Fatalf("tool list %+v %v", list, err)
	}
	var call struct{ Error *rpcError }
	if err := dec.Decode(&call); err != nil || call.Error == nil {
		t.Fatal("accepted engine call", err)
	}
	for _, extra := range [][]string{{"-sdk-only"}, {"-placements", "."}, {"-attach", "auto"}, {"-" + map[string]string{"animation": "terrain", "terrain": "animation"}[kind], "dir"}} {
		if err := run(append(args, extra...), strings.NewReader(""), io.Discard, io.Discard); err == nil {
			t.Errorf("accepted flags %v", extra)
		}
	}
}
