package main

import (
	"flag"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
)

func workload(t *testing.T, profile string, args ...string) report {
	t.Helper()
	var playerFlags launch.PlayerFlags
	fs := flag.NewFlagSet("workload", flag.ContinueOnError)
	playerFlags.Register(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	f, err := project.ReadProfile(".", profile)
	if err != nil {
		t.Fatal(err)
	}
	cfg, resolved, err := playerFlags.Resolve(f.Values, "linux")
	if err != nil {
		t.Fatal(err)
	}
	r, err := measure(cfg, resolved)
	if err != nil || r.budget != resolved.Budget {
		t.Fatalf("renderer=%+v expected budget=%d err=%v", r, resolved.Budget, err)
	}
	return r
}

func TestBudgetAffectsTextureResidency(t *testing.T) {
	full := workload(t, "")
	small := workload(t, "Compact")
	if full.source != "Project" || small.source != "Profile Compact" || full.budget != 128<<20 || small.budget != 16<<20 || full.dropped != 0 || small.dropped == 0 || small.resident == 0 || small.resident >= full.resident {
		t.Fatalf("full=%+v compact=%+v", full, small)
	}
}

func TestDeviceBudgetAffectsTextureResidency(t *testing.T) {
	full := workload(t, "", "-device-profiles", "devices.json", "-device-kind", "desktop", "-vram-mib", "4096")
	small := workload(t, "", "-device-profiles", "devices.json", "-device-kind", "desktop", "-vram-mib", "512")
	override := workload(t, "", "-device-profiles", "devices.json", "-set", "render.memory/ceiling_mib=128")
	if full.source != "Device desktop" || small.source != "Device safe" || override.source != "Launch" ||
		full.dropped != 0 || small.dropped == 0 || small.resident >= full.resident || override.resident != full.resident {
		t.Fatalf("full=%+v small=%+v override=%+v", full, small, override)
	}
}
