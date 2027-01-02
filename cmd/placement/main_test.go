package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/placement"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

func TestCLI(t *testing.T) {
	dir := t.TempDir()
	if _, err := placement.Create(dir, "row", placement.Example); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run([]string{"-project", dir, "-world", "edit:level", "row"}, &out); err != nil {
		t.Fatal(err)
	}
	var b agent.BatchParams
	if err := json.Unmarshal(out.Bytes(), &b); err != nil || !b.DryRun || b.World != "edit:level" || len(b.Commands) != 4 {
		t.Fatal(err, out.String())
	}
	out.Reset()
	if err := run([]string{"-project", dir, "-inputs", `{"count":2}`, "row"}, &out); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &b); err != nil || !b.DryRun || len(b.Commands) != 2 {
		t.Fatal(err, out.String())
	}
	out.Reset()
	if err := run([]string{"-project", dir, "-describe", "row"}, &out); err != nil {
		t.Fatal(err)
	}
	var fields []placement.Parameter
	if err := json.Unmarshal(out.Bytes(), &fields); err != nil || len(fields) != 4 || fields[0].Default != float64(4) {
		t.Fatal(err, out.String())
	}
}
