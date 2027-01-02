package golift

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

func TestLift(t *testing.T) {
	reports, err := Scene().RunTests()
	for _, r := range reports {
		t.Logf("%s: %d passed, %d failed in %d ticks", r.Name, r.Passed, r.Failed, r.Ticks)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestDiagram(t *testing.T) {
	st, err := Scene().Build()
	if err != nil {
		t.Fatal(err)
	}
	graph, err := gameplay.Mermaid(st)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + graph)
}
