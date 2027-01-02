//go:build agentapi

package headless

import (
	"context"
	"testing"

	"github.com/trogonengine/trogon/testing/playtest"
)

func TestScenariosOption(t *testing.T) {
	run := func(context.Context, string, []byte, bool) (playtest.Case, *playtest.Fault, error) {
		return playtest.Case{}, nil, nil
	}
	if scenarios(Options{}) != nil || scenarios(Options{ScenarioDir: "d"}) != nil || scenarios(Options{RunScenario: run}) != nil {
		t.Fatal("a partial option enabled scenarios")
	}
	if s := scenarios(Options{ScenarioDir: "d", RunScenario: run}); s == nil || s.Dir != "d" || s.Run == nil {
		t.Fatalf("scenarios %+v", s)
	}
}
