package standalone

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/studio"
	"github.com/trogonengine/trogon/testing/playtest/scenario"
)

type playtestFlags struct {
	mode, mcp                string
	scenario                 string
	regressions              bool
	saveFailure, recordTrace bool
	ticks                    int
}

func (p *playtestFlags) register(fs *flag.FlagSet) {
	fs.BoolVar(&p.saveFailure, "playtest-save-failure", false, "save a failing scenario under tests/play")
	fs.BoolVar(&p.recordTrace, "playtest-record", false, "save a passing scenario and its per-tick state hashes under tests/play")
	fs.BoolVar(&p.regressions, "regressions", false, "run tests/play for this scene and print JSON")
	fs.StringVar(&p.mode, "playtest", "", "play one saved scene in 2d or 3d and print a JSON report")
	fs.StringVar(&p.mcp, "mcp", "", "serve a saved 2d or 3d scene over MCP stdio")
	fs.IntVar(&p.ticks, "playtest-ticks", studio.AgentTicks, "playtest ticks per seed (1 to 36000)")
	fs.StringVar(&p.scenario, "playtest-scenario", "", "run a JSON input sequence from spawn instead of exploring")
}

// An explicit empty -playtest or a stray -playtest-ticks must never launch
// the GUI on a build machine.
func (p playtestFlags) specified(fs *flag.FlagSet) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "regressions" || strings.HasPrefix(f.Name, "playtest") || f.Name == "mcp" {
			found = true
		}
	})
	return found
}

func (p playtestFlags) run(ctx context.Context, out io.Writer, cfg studio.Config, fs *flag.FlagSet) error {
	var sceneGiven, incompatible, server, local, ticksGiven, scenarioGiven bool
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "mcp":
			server = true
		case "playtest":
			local = true
		case "playtest-ticks":
			ticksGiven = true
		case "playtest-scenario":
			scenarioGiven = true
		case "regressions", "project", "playtest-save-failure", "playtest-record":
		case "scene":
			sceneGiven = true
		case "screen":
			incompatible = incompatible || cfg.Screen != ""
		default:
			incompatible = true
		}
	})
	switch {
	case p.regressions:
		incompatible = incompatible || server || scenarioGiven || ticksGiven || local && (p.mode != "2d" && p.mode != "3d")
	case server:
		incompatible = incompatible || local || (p.mcp != "2d" && p.mcp != "3d")
	default:
		incompatible = incompatible || !local || (p.mode != "2d" && p.mode != "3d")
	}
	if incompatible || (p.saveFailure || p.recordTrace) && !scenarioGiven || fs.NArg() != 0 || cfg.Resume != nil ||
		(ticksGiven && !local) || (scenarioGiven && (!local || ticksGiven || p.scenario == "")) {
		return errors.New("usage: studio -project DIR [-scene FILE] (-playtest 2d|3d [-playtest-ticks N | -playtest-scenario FILE [-playtest-save-failure] [-playtest-record]] or -mcp 2d|3d or -regressions [-playtest 2d|3d])")
	}
	if !sceneGiven {
		if err := errors.Join(configureProject(&cfg, fs)...); err != nil {
			return err
		}
	}
	if cfg.Scenes == "" || strings.Contains(cfg.Scenes, ",") {
		return errors.New("choose one scene with -scene FILE")
	}
	if p.regressions {
		mode := p.mode
		if mode == "" {
			mode = "3d"
		}
		tests, err := studio.NewPlaySession(cfg.Project, cfg.Scenes, mode).Regressions(ctx)
		if err != nil {
			return err
		}
		if err = json.NewEncoder(out).Encode(tests); err != nil {
			return err
		}
		if len(tests) == 0 {
			return errors.New("no regression tests for this scene")
		}
		for _, r := range tests {
			if !r.Passed {
				return fmt.Errorf("regression failed: %s at tick %d: %s", r.File, r.Tick, r.Reason)
			}
		}
		return nil
	}
	if server {
		return servePlaytestMCP(ctx, cfg.Project, cfg.Scenes, p.mcp)
	}
	var rep studio.AgentReport
	var err error
	if p.scenario != "" {
		plan, readErr := readScenario(p.scenario)
		if readErr != nil {
			return readErr
		}
		rep, err = studio.NewPlaySession(cfg.Project, cfg.Scenes, p.mode).RunPlan(ctx, plan, p.recordTrace)
		if err == nil && (p.saveFailure && rep.Failures > 0 || p.recordTrace && rep.Failures == 0) {
			rep.SavedTest, err = rep.SaveScenario(cfg.Project)
		}
	} else {
		rep, err = studio.PlaytestScene(ctx, cfg.Project, cfg.Scenes, p.mode, p.ticks)
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if writeErr := enc.Encode(rep); writeErr != nil {
		return writeErr
	}
	if err != nil {
		return err
	}
	if rep.Failures > 0 {
		return fmt.Errorf("playtest failures: %d", rep.Failures)
	}
	return nil
}

func readScenario(path string) (scenario.Plan, error) {
	plan := scenario.Plan{Repeat: 1}
	f, err := os.Open(path)
	if err != nil {
		return plan, err
	}
	defer f.Close()
	const limit = scenario.MaxBytes
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return plan, err
	}
	if len(b) > limit {
		return plan, errors.New("playtest scenario exceeds 1 MiB")
	}
	if err := jsonv2.Unmarshal(b, &plan, jsonv2.RejectUnknownMembers(true)); err != nil {
		return plan, fmt.Errorf("invalid playtest scenario %s: %w", path, err)
	}
	return plan, nil
}
