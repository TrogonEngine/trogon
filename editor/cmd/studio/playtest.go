package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/trogonengine/trogon/editor/studio"
)

type playtestFlags struct {
	mode, mcp   string
	regressions bool
	ticks       int
}

func (p *playtestFlags) register(fs *flag.FlagSet) {
	fs.BoolVar(&p.regressions, "regressions", false, "run tests/play for this scene and print JSON")
	fs.StringVar(&p.mode, "playtest", "", "play one saved scene in 2d or 3d and print a JSON report")
	fs.StringVar(&p.mcp, "mcp", "", "serve a saved 2d or 3d scene over MCP stdio")
	fs.IntVar(&p.ticks, "playtest-ticks", studio.AgentTicks, "playtest ticks per seed (1 to 36000)")
}

// An explicit empty -playtest or a stray -playtest-ticks must never launch
// the GUI on a build machine.
func (p playtestFlags) specified(fs *flag.FlagSet) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "regressions" || f.Name == "playtest" || f.Name == "playtest-ticks" || f.Name == "mcp" {
			found = true
		}
	})
	return found
}

func (p playtestFlags) run(ctx context.Context, out io.Writer, cfg studio.Config, fs *flag.FlagSet) error {
	var sceneGiven, incompatible, server, local bool
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "mcp":
			server = true
		case "playtest", "playtest-ticks":
			local = true
		case "regressions":
		case "project":
		case "scene":
			sceneGiven = true
		case "screen":
			incompatible = incompatible || cfg.Screen != ""
		default:
			incompatible = true
		}
	})
	if incompatible || fs.NArg() != 0 || cfg.Resume != nil || (p.regressions && (server || local)) || (!p.regressions && (server == local || (!server && p.mode == ""))) || (server && p.mcp != "2d" && p.mcp != "3d") {
		return errors.New("usage: studio -project DIR [-scene FILE] (-playtest 2d|3d [-playtest-ticks N] or -mcp 2d|3d or -regressions)")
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
		tests, err := studio.RunRegressions(ctx, cfg.Project, cfg.Scenes)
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
				return fmt.Errorf("regression failed: %s at tick %d", r.File, r.Tick)
			}
		}
		return nil
	}
	if server {
		return servePlaytestMCP(ctx, cfg.Project, cfg.Scenes, p.mcp)
	}
	rep, err := studio.PlaytestScene(ctx, cfg.Project, cfg.Scenes, p.mode, p.ticks)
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
