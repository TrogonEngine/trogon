//go:build agentapi

package headless

import (
	"context"
	"testing"

	"github.com/trogonengine/trogon/testing/playtest"
)

func TestFarmOption(t *testing.T) {
	if farm(Options{ScenarioDir: "d"}) != nil {
		t.Fatal("a farm without a runner")
	}
	run := func(context.Context, string, []byte, []uint64, int) (playtest.FarmReport, error) {
		return playtest.FarmReport{}, nil
	}
	if f := farm(Options{ScenarioDir: "d", RunFarm: run}); f == nil || f.Dir != "d" || f.Run == nil {
		t.Fatalf("farm %+v", f)
	}
	if f := farm(Options{RunFarm: run}); f == nil || f.Dir != "" {
		t.Fatalf("inline-only farm %+v", f)
	}
}
