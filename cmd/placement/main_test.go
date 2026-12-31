package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/editor/placement"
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
}
