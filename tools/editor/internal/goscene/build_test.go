package goscene

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

func TestBuildExample(t *testing.T) {
	p, err := Build(t.Context(), "../../examples/golift")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Lift controls" || len(p.Tests) != 2 || len(p.Locations) != 3 || p.Store.Len() != 6 {
		t.Fatal(p.Name, p.Tests, p.Locations)
	}
	if _, err := gameplay.Mermaid(p.Store); err != nil {
		t.Fatal(err)
	}
	run, err := p.Tests[0].Start(p.Store)
	if err != nil {
		t.Fatal(err)
	}
	for !run.Done() {
		if err := run.Step(p.Store); err != nil {
			t.Fatal(err)
		}
	}
	if run.Report.Passed != 11 || run.Report.Failed != 0 {
		t.Fatal(run.Report)
	}
}
